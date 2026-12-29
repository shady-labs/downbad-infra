package githubimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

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
		Production       *bool `json:"production_environment"`
		Transient        bool  `json:"transient_environment"`
	}
	if err := s.call(ctx, "/deployments?sha="+sha+"&per_page=100", nil, &rows); err != nil {
		return Deployment{}, err
	}
	for _, d := range rows {
		if d.SHA != sha || d.ID <= 0 || !strings.EqualFold(d.Environment, "production") || d.Transient || d.Production != nil && !*d.Production {
			continue
		}
		// Read only the newest matching deployment and newest status. Never
		// resurrect an older success after a failed rollout or deactivation.
		var statuses []struct {
			State, Environment string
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
		if latest.Environment != "" && !strings.EqualFold(latest.Environment, "production") {
			return Deployment{}, nil
		}
		switch latest.State {
		case "success":
			u, err := url.Parse(latest.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return Deployment{}, nil
			}
			result.State = "success"
			result.URL = latest.URL
		case "failure", "error", "inactive":
			result.State = "failure"
		case "queued", "pending", "in_progress":
		default:
			return Deployment{}, nil
		}
		return result, nil
	}
	return Deployment{}, nil
}
