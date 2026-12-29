package githubimport

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/features"
)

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
	if err != nil {
		if errors.Is(err, ErrAccess) || errors.Is(err, ErrMissing) {
			j.State = "changed"
			if e := s.save(&j); e != nil {
				return nil, e
			}
		}
		return nil, err
	}
	if identity(repo) != j.Identity || j.Version != 1 {
		err = ErrChanged
	} else {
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
		if j.Updated-j.Started < 7*24*3600000 {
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
func (s *session) prepare(j *job, r Repo) error {
	sha, e := s.Head(s.ctx, r)
	if e != nil {
		return e
	}
	if sha != j.Base {
		return ErrChanged
	}
	services, e := Discover(s.ctx, s.Source(r, sha))
	if e != nil {
		return e
	}
	found := false
	for _, service := range services {
		if service == j.Service {
			found = true
		}
	}
	if !found {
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
	if e = s.coverage(j, false); e != nil {
		return e
	}
	if j.Kind != "pr" {
		return s.activate(j)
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
func (s *session) advance(j *job, r Repo, manual bool) error {
	if !r.Write || j.Kind != "pr" {
		return ErrAccess
	}
	if time.Now().UnixMilli()-j.Started > 7*24*3600000 {
		return ErrChanged
	}
	files, diff, err := proposal(r.ID, j.Base, j.Service)
	marked := err == nil && hash(diff) == j.Patch
	if !marked {
		files, diff, err = Template(j.Service)
	}
	legacy := err == nil && hash(diff) != j.Patch
	if legacy {
		files, diff, err = renderTemplate(j.Service, originalHandler, originalTest)
	}
	if err != nil || hash(diff) != j.Patch {
		return ErrChanged
	}
	var p Pull
	if j.State == "opening" {
		head, err := s.Head(s.ctx, r)
		if err != nil {
			return err
		}
		if head != j.Base {
			return ErrChanged
		}
		p, err = s.OpenPull(s.ctx, r, j.Base, j.Branch, files)
		if err != nil {
			return err
		}
		j.Number = p.Number
	} else {
		p, err = s.Pull(s.ctx, r, j.Number, j.Branch, j.Base, files)
		if err != nil {
			return err
		}
	}
	switch p.State {
	case "closed":
		j.State = "closed"
		return nil
	case "open":
		j.State = "review"
		return nil
	case "merged":
		if p.MergeSHA == "" || j.Merge != "" && p.MergeSHA != j.Merge {
			return ErrChanged
		}
		j.Merge = p.MergeSHA
		if j.MergedAt == 0 {
			j.MergedAt = time.Now().UnixMilli()
		}
	default:
		return ErrChanged
	}
	head, err := s.Head(s.ctx, r)
	if err != nil {
		return err
	}
	if head != j.Merge {
		return ErrChanged
	}
	src := s.Source(r, j.Merge)
	for _, f := range files {
		content, e := src.Read(s.ctx, f.Path)
		if e != nil {
			return e
		}
		if content != f.Content {
			return ErrChanged
		}
	}
	d, e := s.Deployment(s.ctx, r, j.Merge)
	if e != nil {
		return e
	}
	j.Deployment = d.ID
	switch d.State {
	case "pending":
		j.State = "deployment"
		return nil
	case "failure":
		j.State = "failed"
		return nil
	case "success":
		if d.Build == "" && origin(d.URL) != origin(j.Target) {
			return ErrChanged
		}
	}
	// Check only the stable, member-approved URL. Events are optional. A
	// deployment failure or a pending rollout above always takes precedence.
	ok, build, marker := s.check(s.ctx, j.Target)
	expected := setupMarker(r.ID, j.Base, j.Service)
	match := marked && ok && (marker == expected || marker == hash(expected+":"+j.Merge))
	if marked && marker != "" && !match {
		j.State = "deployment"
		return nil
	}
	if d.Build != "" && build != d.Build {
		// With system variables off only the per-proposal marker is available.
		markerOnly := match && marker == expected && build == ""
		oldReview := legacy && manual && ok && build == ""
		if !markerOnly && !oldReview {
			j.State = "deployment"
			if legacy {
				j.State = "manual"
			}
			return nil
		}
	}
	if !ok || d.State == "" && !match && !manual {
		j.State = "manual"
		if time.Since(time.UnixMilli(j.MergedAt)) < 2*time.Minute {
			j.State = "deployment"
		}
		return nil
	}
	// The merge can be superseded while the public request is in flight.
	head, e = s.Head(s.ctx, r)
	if e != nil {
		return e
	}
	if head != j.Merge {
		return ErrChanged
	}
	fresh, e := s.Repository(s.ctx, s.cred, j.Installation, j.Repo)
	if e != nil {
		return e
	}
	if !fresh.Write || identity(fresh) != j.Identity {
		return ErrChanged
	}
	return s.activate(j)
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
