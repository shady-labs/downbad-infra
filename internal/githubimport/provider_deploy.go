package githubimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// Vercel reports Production with production_environment=false and a
// build-specific URL. Only the pinned GitHub App bot can use this path.
type deploymentActor struct {
	ID          int64
	Login, Type string
}

func (a deploymentActor) vercel() bool {
	return a.ID == 35613825 && a.Login == "vercel[bot]" && a.Type == "Bot"
}

// Deployment is evidence only. Do not follow environment URLs or fall back to
// a provider dashboard. The caller must compare against the approved origin.
func (g *github) Deployment(ctx context.Context, r Repo, sha string) (Deployment, error) {
	if !revisionPattern.MatchString(sha) {
		return Deployment{}, ErrChanged
	}
	s, err := g.scope(ctx, r, map[string]string{"deployments": "read"})
	if err != nil {
		return Deployment{}, err
	}
	var rows []struct {
		ID               int64
		Environment, SHA string
		Creator          deploymentActor
		Original         string `json:"original_environment"`
		Production       *bool  `json:"production_environment"`
		Transient        bool   `json:"transient_environment"`
	}
	if err := s.call(ctx, "/deployments?sha="+sha+"&per_page=100", nil, &rows); err != nil {
		return Deployment{}, err
	}
	for _, d := range rows {
		vercel := d.Creator.vercel()
		if d.SHA != sha || d.ID <= 0 || !strings.EqualFold(d.Environment, "production") || d.Transient || (!vercel && d.Production != nil && !*d.Production) {
			continue
		}
		if vercel && d.Original != "Production" {
			return Deployment{ID: d.ID, State: "pending"}, nil
		}
		// Read only the newest matching deployment and newest status. Never
		// resurrect an older success after a failed rollout or deactivation.
		var statuses []struct {
			State, Environment string
			Creator            deploymentActor
			URL                string `json:"environment_url"`
		}
		if err := s.call(ctx, fmt.Sprintf("/deployments/%d/statuses?per_page=1", d.ID), nil, &statuses); err != nil {
			return Deployment{}, err
		}
		result := Deployment{ID: d.ID, State: "pending"}
		if len(statuses) == 0 {
			return result, nil
		}
		latest := statuses[0]
		if vercel && (!latest.Creator.vercel() || latest.Environment != "Production") {
			return result, nil
		}
		if latest.Environment != "" && !strings.EqualFold(latest.Environment, "production") {
			return Deployment{}, nil
		}
		switch latest.State {
		case "success":
			u, err := url.Parse(latest.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				if vercel {
					return result, nil
				}
				return Deployment{}, nil
			}
			if vercel {
				host := u.Hostname()
				label, ok := strings.CutSuffix(host, ".vercel.app")
				if !ok || label == "" || strings.Contains(label, ".") || (latest.URL != "https://"+host && latest.URL != "https://"+host+"/") {
					return result, nil
				}
				result.Build = hash("pninefive:" + host + ":" + sha)
				result.State = "success"
				return result, nil
			}
			result.State = "success"
			result.URL = latest.URL
		case "failure", "error", "inactive":
			result.State = "failure"
		case "queued", "pending", "in_progress":
		default:
			if vercel {
				return result, nil
			}
			return Deployment{}, nil
		}
		return result, nil
	}
	return Deployment{}, nil
}
