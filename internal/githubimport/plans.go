package githubimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/features"
	"github.com/shady-labs/cockblock-api/internal/features/endpoint"
)

type plan struct {
	ID, Target, Kind, Monitor, Region string
	Interval, Alerts                  int
}
type reading struct {
	Time   int64  `json:"time"`
	Region string `json:"region"`
	Status string `json:"status"`
	Code   int    `json:"code,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Only export fields from view(). Credentials, source, file contents, diffs,
// private project names and provider responses never belong in the job log.
type job struct {
	plan
	Service                                         Service
	Installation, Repo, Started, Activated, Updated int64
	State, Base, Identity, Patch, Branch, Merge     string
	Manual                                          bool
	Version                                         int
	Number                                          int
	Deployment, MergedAt                            int64
	Result                                          *reading
}

func hash(parts ...string) string {
	d := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(d[:])
}
func identity(r Repo) string { return hash(r.Name, r.Branch) }
func (j job) view(repo Repo) object {
	out := object{"id": j.ID, "root": j.Service.Root, "repo": j.Repo, "state": j.State, "target": j.Target, "updated": j.Updated}
	if j.Number > 0 {
		out["pr"] = fmt.Sprintf("https://github.com/%s/pull/%d", repo.Name, j.Number)
	}
	if j.State == "ready" || j.State == "checking" {
		out["monitor"] = j.Monitor
	}
	if j.Result != nil {
		out["result"] = j.Result
	}
	return out
}
func (s *session) dispatch(in input) (any, error) {
	ctx := s.ctx
	switch in.Action {
	case "accounts":
		a, err := s.Accounts(ctx, s.cred)
		if a == nil {
			a = []Account{}
		}
		if len(a) == 0 {
			s.outcome = "empty"
		}
		return object{"accounts": a, "installation": s.installation}, err
	case "repos":
		if in.Installation <= 0 {
			return nil, invalid
		}
		repos, err := s.Repos(ctx, s.cred, in.Installation)
		if err != nil {
			return nil, err
		}
		if len(repos) == 0 {
			s.outcome = "empty"
		}
		results, err := s.decorate(repos, in.Installation)
		if err != nil {
			return nil, err
		}
		_, err = s.tx.Exec(ctx, "UPDATE overline.github_connections SET installation=$3 WHERE workspace=$1 AND actor=$2", s.workspace, s.actor, in.Installation)
		return object{"repos": results}, err
	case "discover", "plan":
		if in.Installation <= 0 || in.Repo <= 0 {
			return nil, invalid
		}
		repo, err := s.Repository(ctx, s.cred, in.Installation, in.Repo)
		if err != nil {
			return nil, err
		}
		sha, err := s.Head(ctx, repo)
		if err != nil {
			return nil, err
		}
		if in.Action == "plan" && (sha != in.SHA || repo.Name != in.Name || repo.Branch != in.Branch) {
			return nil, ErrChanged
		}
		var manifests map[string]packageHints
		if in.Action == "discover" {
			manifests = make(map[string]packageHints)
		}
		services, err := discover(ctx, s.Source(repo, sha), manifests)
		if err != nil {
			return nil, err
		}
		if in.Action == "plan" {
			for _, service := range services {
				if service.Root == in.Root {
					return s.review(in, repo, service)
				}
			}
			return nil, ErrChanged
		}
		result, err := s.decorate([]Repo{repo}, in.Installation)
		if err != nil {
			return nil, err
		}
		out := object{"repo": result[0], "sha": sha, "services": services}
		var deployment Deployment
		if len(services) == 1 && services[0].Kind != "worker" {
			if d, e := s.Deployment(ctx, repo, sha); e == nil {
				deployment = d
			}
		}
		hints := productionSuggestions(services, repo.homepage, deployment, manifests)
		if len(hints) > 0 {
			out["suggestions"] = hints
		}
		// Older dashboards only understand one deployment-derived origin.
		if len(services) == 1 {
			if choices := hints[services[0].Root]; len(choices) == 1 && choices[0].Source == "deployment" {
				out["production"] = choices[0].Origin
			}
		}
		return out, nil
	default:
		return s.resume(in)
	}
}

// Vercel branch and per-build aliases must never become a production target.
var temporaryVercel = regexp.MustCompile(`(?i)(-git-|-[a-z0-9]{9}-)[a-z0-9-]+[.]vercel[.]app[.]?$`)

func origin(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || temporaryVercel.MatchString(u.Hostname()) || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !endpoint.Valid("https://"+u.Host+"/") {
		return ""
	}
	return "https://" + u.Host
}

type decorated struct {
	Repo
	Jobs []object `json:"jobs,omitempty"`
}

func (s *session) decorate(repos []Repo, installation int64) ([]decorated, error) {
	results := make([]decorated, len(repos))
	byID := map[int64]*decorated{}
	for i, r := range repos {
		results[i].Repo = r
		byID[r.ID] = &results[i]
	}
	rows, err := s.tx.Query(s.ctx, `SELECT plan FROM overline.github_imports WHERE workspace=$1 AND actor=$2 AND installation=$3
 AND state NOT IN ('planned','cancelled','closed','changed') ORDER BY updated DESC LIMIT 200`, s.workspace, s.actor, installation)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[job])
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		r := byID[j.Repo]
		if r == nil || identity(r.Repo) != j.Identity {
			continue
		}
		if j.State == "ready" || j.State == "checking" {
			if e := s.checkMonitor(j); e != nil {
				if errors.Is(e, ErrChanged) {
					continue
				}
				return nil, e
			}
		}
		r.Jobs = append(r.Jobs, j.view(r.Repo))
	}
	return results, nil
}
func (s *session) review(in input, repo Repo, service Service) (any, error) {
	u, e := url.Parse(in.Target)
	if e != nil || origin(in.Target) == "" || !endpoint.Valid(in.Target) || service.Kind == "worker" {
		return nil, invalid
	}
	if !in.Manual && service.Route != "" && service.Route != u.Path {
		return nil, invalid
	}
	p := plan{ID: uuid.NewString(), Target: in.Target, Kind: "existing"}
	var diff string
	if !in.Manual && service.Kind == "pr" {
		if !repo.Write {
			return nil, ErrAccess
		}
		_, diff, e = proposal(repo.ID, in.SHA, service)
		if e != nil {
			return nil, e
		}
		p.Kind = "pr"
	}
	if !in.Manual && service.Kind == "manual" {
		return nil, invalid
	}
	p.Monitor, p.Region, p.Interval, p.Alerts, e = features.GitHubCoverage(s.ctx, s.tx, s.workspace, p.Target, false)
	if e != nil {
		return nil, conflict
	}
	if p.Monitor != "" {
		p.Kind = "reuse"
		diff = ""
	}
	now := time.Now()
	j := job{plan: p, Service: service, Installation: repo.Installation, Repo: repo.ID, Base: in.SHA, Started: now.UnixMilli(), Updated: now.UnixMilli(), Identity: identity(repo), State: "planned", Manual: in.Manual, Version: 1, Patch: hash(diff)}
	j.Branch = "pninefive/health-" + hash(fmt.Sprint(repo.ID), service.Root, in.SHA, j.Patch)[:24]
	if _, e = s.tx.Exec(s.ctx, `DELETE FROM overline.github_imports WHERE workspace=$1 AND actor=$2 AND state='planned' AND updated<$3`, s.workspace, s.actor, now.Add(-15*time.Minute).UnixMilli()); e != nil {
		return nil, e
	}
	_, e = s.tx.Exec(s.ctx, `INSERT INTO overline.github_imports(workspace,actor,id,installation,repo,state,plan,updated) VALUES($1,$2,$3,$4,$5,'planned',$6,$7)`, s.workspace, s.actor, j.ID, j.Installation, j.Repo, j.encoded(), j.Updated)
	return object{"id": p.ID, "target": p.Target, "kind": p.Kind, "monitor": p.Monitor, "region": p.Region, "alerts": p.Alerts, "interval": p.Interval, "diff": diff}, e
}
func (s *session) checkMonitor(j job) error {
	id, err := features.ApproveCoverage(s.ctx, s.tx, s.workspace, j.Target)
	if err != nil || id != j.Monitor || id == "" {
		return ErrChanged
	}
	return nil
}

func (j *job) encoded() string { raw, _ := json.Marshal(j); return string(raw) }
