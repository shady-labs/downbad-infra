package githubimport

import (
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/features"
)

const importLifetime = 7 * 24 * time.Hour

func (s *session) resume(in input) (any, error) {
	var j job
	if _, e := uuid.Parse(in.ID); e != nil {
		return nil, invalid
	}
	err := s.tx.QueryRow(s.ctx, "SELECT plan FROM overline.github_imports WHERE workspace=$1 AND actor=$2 AND id=$3 FOR UPDATE", s.workspace, s.actor, in.ID).Scan(&j)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAccess
	}
	if err != nil {
		return nil, err
	}
	if in.Action == "cancel" {
		if j.Monitor != "" && j.State != "planned" {
			return nil, conflict
		}
		j.State = "cancelled"
		return object{"state": j.State, "id": j.ID, "target": j.Target, "root": j.Service.Root, "repo": j.Repo, "updated": time.Now().UnixMilli()}, s.save(&j)
	}
	if j.State == "planned" && (in.Action != "commit" || time.Now().UnixMilli()-j.Started > 900000) {
		return nil, ErrChanged
	}
	if in.Action == "retry" && j.State != "failed" {
		return nil, conflict
	}
	if in.Action == "verify" && j.State != "manual" {
		return nil, conflict
	}
	repo, err := s.Repository(s.ctx, s.cred, j.Installation, j.Repo)
	if err != nil && !errors.Is(err, ErrAccess) && !errors.Is(err, ErrMissing) {
		return nil, err
	}
	if err == nil && (identity(repo) != j.Identity || j.Version != 1) {
		err = ErrChanged
	}
	if err == nil {
		switch j.State {
		case "planned":
			err = s.prepare(&j, repo)
		case "review", "deployment", "manual", "failed", "opening":
			if in.Action == "commit" {
				s.outcome = "duplicate"
				return j.view(repo), nil
			}
			if j.State == "failed" && in.Action != "retry" {
				return j.view(repo), nil
			}
			err = s.advance(&j, repo, in.Action == "verify")
		case "checking", "ready":
			if in.Action == "commit" {
				s.outcome = "duplicate"
			}
			err = s.reading(&j)
		default:
			return j.view(repo), nil
		}
	}
	if errors.Is(err, ErrChanged) || errors.Is(err, ErrAccess) || errors.Is(err, ErrMissing) {
		j.State = "changed"
		if e := s.save(&j); e != nil {
			return nil, e
		}
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if s.outcome == "ok" {
		s.outcome = j.State
	}
	if err = s.save(&j); err != nil {
		return nil, err
	}
	return j.view(repo), nil
}

func (s *session) save(j *job) error {
	j.Updated = time.Now().UnixMilli()
	var due any
	switch j.State {
	case "review", "deployment", "manual", "opening", "checking":
		if j.Updated-j.Started < importLifetime.Milliseconds() {
			delay := int64(300000)
			if j.State == "checking" || j.State == "opening" {
				delay = 60000
			}
			due = j.Updated + delay
		}
	}
	_, e := s.tx.Exec(s.ctx, "UPDATE overline.github_imports SET state=$4,plan=$5,updated=$6,due=$7 WHERE workspace=$1 AND actor=$2 AND id=$3", s.workspace, s.actor, j.ID, j.State, j.encoded(), j.Updated, due)
	return e
}

func (s *session) requireHead(r Repo, expected string) error {
	head, err := s.Head(s.ctx, r)
	if err != nil {
		return err
	}
	if head != expected {
		return ErrChanged
	}
	return nil
}

func (s *session) prepare(j *job, r Repo) error {
	if err := s.requireHead(r, j.Base); err != nil {
		return err
	}
	services, e := Discover(s.ctx, s.Source(r, j.Base))
	if e != nil {
		return e
	}
	if !slices.Contains(services, j.Service) {
		return ErrChanged
	}
	// Serialize approvals across teammates. A second review of the same service
	// resolves to the original job only for its owner, never another user's PR.
	if _, e = s.tx.Exec(s.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,123))", s.workspace); e != nil {
		return e
	}
	var previous job
	if j.Kind == "pr" {
		e = s.tx.QueryRow(s.ctx, `SELECT plan FROM overline.github_imports WHERE workspace=$1 AND actor=$2 AND repo=$3 AND installation=$4 AND plan->>'Branch'=$5
 AND state IN ('review','opening','deployment','manual','failed') ORDER BY updated DESC LIMIT 1`, s.workspace, s.actor, j.Repo, j.Installation, j.Branch).Scan(&previous)
		if e == nil {
			if previous.Target != j.Target || previous.Identity != j.Identity {
				return conflict
			}
			*j = previous
			s.outcome = "duplicate"
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if !r.Write {
			return ErrAccess
		}
	}
	if j.Kind != "pr" {
		return s.activate(j)
	}
	if e = s.coverage(j, false); e != nil {
		return e
	}
	// Commit the permission and deterministic branch before any external write.
	// If the caller goes away the worker can resume without a second approval.
	j.State = "opening"
	return nil
}

func (s *session) coverage(j *job, create bool) error {
	id, region, interval, alerts, e := features.GitHubCoverage(s.ctx, s.tx, s.workspace, j.Target, create)
	if e != nil {
		return conflict
	}
	if !create && (id != j.Monitor || region != j.Region || interval != j.Interval || alerts != j.Alerts) {
		return ErrChanged
	}
	if create {
		j.Monitor = id
	}
	return nil
}

func (s *session) activate(j *job) error {
	if err := s.coverage(j, false); err != nil {
		return err
	}
	j.Activated = time.Now().UnixMilli()
	if err := s.coverage(j, true); err != nil {
		return err
	}
	j.State = "checking"
	return nil
}

func (s *session) reading(j *job) error {
	if e := s.checkMonitor(*j); e != nil {
		return e
	}
	if j.Result != nil {
		return nil
	}
	var result reading
	err := s.tx.QueryRow(s.ctx, `SELECT time,coalesce(probe_region,''),state,coalesce(http_status,0) FROM overline.checks
 WHERE workspace=$1 AND monitor=$2 AND state!='pending' AND time>=$3 ORDER BY time LIMIT 1`, s.workspace, j.Monitor, j.Activated).Scan(&result.Time, &result.Region, &result.Status, &result.Code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if result.Status == "down" && result.Code == 0 {
		result.Error = "No HTTP response"
	}
	elapsed := result.Time - j.Started
	s.first = &elapsed
	j.Result = &result
	j.State = "ready"
	return nil
}
