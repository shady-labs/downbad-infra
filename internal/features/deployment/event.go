// Package deployment verifies signed deployment events without touching the workspace store.
package deployment

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha1" // Vercel's webhook signature protocol
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The provider signs both identifiers. Only operator configuration selects the tenant.
type Binding struct{ Provider, Account, Project, Workspace, Secret string }
type Release struct {
	Source, Environment, Revision string
	Created                       int64
}

var providerID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,100}$")

// VerifyGitHubSignature checks only the signature over the exact request
// bytes. Each webhook must select its own secret and authorize its own scope.
func VerifyGitHubSignature(h http.Header, data []byte, secret string) bool {
	return len(secret) >= 16 && verifyProviderMAC(h, data, secret, "X-Hub-Signature-256", "sha256=", sha256.New)
}

func verifyProviderMAC(h http.Header, data []byte, secret, name, prefix string, digest func() hash.Hash) bool {
	raw, ok := strings.CutPrefix(h.Get(name), prefix)
	sig, err := hex.DecodeString(raw)
	mac := hmac.New(digest, []byte(secret))
	mac.Write(data)
	return ok && err == nil && len(h.Values(name)) == 1 && hmac.Equal(mac.Sum(nil), sig)
}

// Verify authenticates the provider and binds its event to one workspace.
// Callers apply workspace validation to the environment and revision before storage.
func Verify(provider string, h http.Header, data []byte, bindings []Binding, now time.Time) (string, Release, int) {
	var account, project string
	var d Release
	bad := func(code int) (string, Release, int) { return "", Release{}, code }
	switch provider {
	case "github":
		var e struct {
			Installation, Repository struct{ ID int64 }
			Deployment               struct {
				ID               int64
				SHA, Environment string
			}
			Status struct {
				State   string
				Created time.Time `json:"created_at"`
			} `json:"deployment_status"`
		}
		if json.Unmarshal(data, &e) != nil || e.Installation.ID <= 0 || e.Repository.ID <= 0 || e.Deployment.ID <= 0 || h.Get("X-GitHub-Event") != "deployment_status" {
			return bad(400)
		}
		account = strconv.FormatInt(e.Installation.ID, 10)
		project = strconv.FormatInt(e.Repository.ID, 10)
		if e.Status.State == "success" {
			d = Release{strconv.FormatInt(e.Deployment.ID, 10), e.Deployment.Environment, e.Deployment.SHA, e.Status.Created.UnixMilli()}
		}
	case "vercel":
		var e struct {
			Type      string
			CreatedAt int64
			Payload   struct {
				Team, Project struct{ ID string }
				Target        string
				Deployment    struct {
					ID   string
					Meta struct{ GithubCommitSha, GitlabCommitSha, BitbucketCommitSha string }
				}
			}
		}
		if json.Unmarshal(data, &e) != nil {
			return bad(400)
		}
		p := e.Payload
		account = p.Team.ID
		project = p.Project.ID
		if e.Type == "deployment.succeeded" {
			if p.Target == "" {
				p.Target = "preview"
			}
			m := p.Deployment.Meta
			d = Release{p.Deployment.ID, p.Target, cmp.Or(m.GithubCommitSha, m.GitlabCommitSha, m.BitbucketCommitSha), e.CreatedAt}
		}
	default:
		return bad(404)
	}
	if !providerID.MatchString(account) || !providerID.MatchString(project) {
		return bad(400)
	}
	var slug string
	for _, b := range bindings {
		if b.Provider != provider || b.Account != account || b.Project != project {
			continue
		}
		if slug != "" || b.Workspace == "" || len(b.Secret) < 16 {
			return bad(403)
		}
		if provider == "github" && !VerifyGitHubSignature(h, data, b.Secret) ||
			provider == "vercel" && !verifyProviderMAC(h, data, b.Secret, "X-Vercel-Signature", "", sha1.New) {
			return bad(403)
		}
		slug = b.Workspace
	}
	if slug == "" {
		return bad(403)
	}
	if d == (Release{}) {
		return bad(204)
	}
	if !providerID.MatchString(d.Source) || d.Created <= 0 || d.Created > now.Add(5*time.Minute).UnixMilli() {
		return bad(400)
	}
	d.Source = provider + ":" + project + ":" + d.Source
	return slug, d, 200
}
