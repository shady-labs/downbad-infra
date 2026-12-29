package githubimport

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	api           = "https://api.github.com"
	oauth         = "https://github.com/login/oauth/"
	pageLimit     = 100
	responseLimit = 4 << 20
)

type github struct {
	client                     *http.Client
	appID                      int64
	clientID, secret, redirect string
	key                        *rsa.PrivateKey
}

func NewProvider(appID, clientID, secret, privatePEM, redirect string) (Provider, error) {
	id, err := strconv.ParseInt(appID, 10, 64)
	block, _ := pem.Decode([]byte(strings.ReplaceAll(privatePEM, `\n`, "\n")))
	if err != nil || id <= 0 || block == nil || clientID == "" || secret == "" || redirect != "https://pninefive.xyz/app" {
		return nil, ErrUnavailable
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		parsed, e := x509.ParsePKCS8PrivateKey(block.Bytes)
		if e != nil {
			return nil, ErrUnavailable
		}
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < 2048 || key.Validate() != nil {
		return nil, ErrUnavailable
	}
	return &github{appID: id, clientID: clientID, secret: secret, key: key, redirect: redirect,
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// API and OAuth URLs are built locally. Never follow provider links or redirects,
// forward response bodies as errors, or put authorization codes into query strings.
func (g *github) request(ctx context.Context, target, token string, body, out any) error {
	method := http.MethodGet
	var data []byte
	contentType := "application/json"
	if body != nil {
		method = http.MethodPost
		if form, ok := body.(url.Values); ok {
			contentType = "application/x-www-form-urlencoded"
			data = []byte(form.Encode())
		} else {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				return ErrUnavailable
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "pninefive-github-import")
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	} else if target != oauth+"access_token" {
		return ErrAccess
	}
	if n, _ := ctx.Value(countKey{}).(*atomic.Int64); n != nil {
		n.Add(1)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200, 201:
	case 401:
		return ErrExpired
	case 403:
		if resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return ErrRate
		}
		return ErrAccess
	case 429:
		return ErrRate
	case 404:
		return ErrMissing
	case 301, 302, 307, 308, 409, 422:
		return ErrChanged
	default:
		return ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return ErrUnavailable
	}
	if len(raw) > responseLimit {
		return ErrLarge
	}
	if json.Unmarshal(raw, out) != nil {
		return ErrUnavailable
	}
	return nil
}

func (g *github) AuthURL(state, challenge string) string {
	q := url.Values{"client_id": {g.clientID}, "redirect_uri": {g.redirect}, "state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	return oauth + "authorize?" + q.Encode()
}

func (g *github) Exchange(ctx context.Context, code, verifier string) (Credentials, error) {
	if code == "" || len(verifier) < 43 || len(verifier) > 128 {
		return Credentials{}, ErrAccess
	}
	return g.exchange(ctx, url.Values{"code": {code}, "code_verifier": {verifier}, "redirect_uri": {g.redirect}}, 0)
}

func (g *github) Refresh(ctx context.Context, prev Credentials) (Credentials, error) {
	if prev.Refresh == "" || prev.UserID <= 0 {
		return Credentials{}, ErrExpired
	}
	return g.exchange(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {prev.Refresh}}, prev.UserID)
}

func (g *github) exchange(ctx context.Context, form url.Values, user int64) (Credentials, error) {
	form.Set("client_id", g.clientID)
	form.Set("client_secret", g.secret)
	var result struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		TTL     int    `json:"expires_in"`
		Error   string
	}
	if err := g.request(ctx, oauth+"access_token", "", form, &result); err != nil {
		return Credentials{}, err
	}
	if result.Error != "" || result.Access == "" || result.Refresh == "" || result.TTL <= 0 || result.TTL > 28800 {
		return Credentials{}, ErrExpired
	}
	var identity struct{ ID int64 }
	if err := g.request(ctx, api+"/user", result.Access, nil, &identity); err != nil {
		return Credentials{}, err
	}
	if identity.ID <= 0 || user != 0 && user != identity.ID {
		return Credentials{}, ErrAccess
	}
	return Credentials{Access: result.Access, Refresh: result.Refresh, Expires: time.Now().UTC().Add(time.Duration(result.TTL) * time.Second), UserID: identity.ID}, nil
}

type installation struct {
	ID          int64
	AppID       int64 `json:"app_id"`
	Account     struct{ Login string }
	Suspended   *time.Time `json:"suspended_at"`
	Permissions map[string]string
}
type repository struct {
	Homepage                    string
	ID                          int64
	Name                        string `json:"full_name"`
	Private, Archived, Disabled bool
	Language                    string
	Branch                      string `json:"default_branch"`
	Permissions                 struct{ Push bool }
}

var slugPart = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,100}$`)

func validPart(s string) bool { return slugPart.MatchString(s) && s != "." && s != ".." }

func (g *github) installations(ctx context.Context, c Credentials) ([]installation, error) {
	if c.UserID <= 0 || c.Access == "" || !c.Expires.After(time.Now()) {
		return nil, ErrExpired
	}
	var all []installation
	seen := map[int64]bool{}
	for page := 1; page <= pageLimit; page++ {
		var batch struct {
			Count         int `json:"total_count"`
			Installations []installation
		}
		if err := g.request(ctx, fmt.Sprintf("%s/user/installations?per_page=100&page=%d", api, page), c.Access, nil, &batch); err != nil {
			return nil, err
		}
		for _, in := range batch.Installations {
			if in.ID > 0 && in.AppID == g.appID && in.Suspended == nil && validPart(in.Account.Login) && !seen[in.ID] {
				seen[in.ID] = true
				all = append(all, in)
			}
		}
		if page*100 >= batch.Count {
			return all, nil
		}
	}
	return nil, ErrLarge
}

func (g *github) Accounts(ctx context.Context, c Credentials) ([]Account, error) {
	all, err := g.installations(ctx, c)
	if err != nil {
		return nil, err
	}
	result := make([]Account, 0, len(all))
	for _, in := range all {
		result = append(result, Account{Installation: in.ID, Login: in.Account.Login})
	}
	return result, nil
}

func (in installation) repo(r repository) (Repo, bool) {
	owner, name, ok := strings.Cut(r.Name, "/")
	if !ok || !strings.EqualFold(in.Account.Login, owner) || !validPart(name) || r.ID <= 0 || r.Disabled {
		return Repo{}, false
	}
	return Repo{ID: r.ID, Name: r.Name, Branch: r.Branch, Language: r.Language, Private: r.Private, Installation: in.ID,
		Write: !r.Archived && r.Permissions.Push && in.Permissions["contents"] == "write" && in.Permissions["pull_requests"] == "write"}, true
}

func (g *github) Repos(ctx context.Context, c Credentials, installationID int64) ([]Repo, error) {
	return g.list(ctx, c, installationID, 0)
}

func (g *github) Repository(ctx context.Context, c Credentials, installationID, id int64) (Repo, error) {
	if id <= 0 {
		return Repo{}, ErrAccess
	}
	rows, err := g.list(ctx, c, installationID, id)
	if err != nil {
		return Repo{}, err
	}
	if len(rows) != 1 {
		return Repo{}, ErrAccess
	}
	return rows[0], nil
}

func (g *github) list(ctx context.Context, c Credentials, installationID, id int64) ([]Repo, error) {
	all, err := g.installations(ctx, c)
	if err != nil {
		return nil, err
	}
	var in installation
	for _, candidate := range all {
		if candidate.ID == installationID {
			in = candidate
			break
		}
	}
	if in.ID <= 0 || in.Permissions["contents"] != "read" && in.Permissions["contents"] != "write" {
		return nil, ErrAccess
	}
	rows := []Repo{}
	seen := map[int64]bool{}
	for page := 1; page <= pageLimit; page++ {
		var batch struct {
			Count        int `json:"total_count"`
			Repositories []repository
		}
		target := fmt.Sprintf("%s/user/installations/%d/repositories?per_page=100&page=%d", api, in.ID, page)
		if err := g.request(ctx, target, c.Access, nil, &batch); err != nil {
			if err == ErrMissing {
				return nil, ErrAccess
			}
			return nil, err
		}
		for _, r := range batch.Repositories {
			if seen[r.ID] || id != 0 && id != r.ID {
				continue
			}
			seen[r.ID] = true
			repo, ok := in.repo(r)
			if !ok {
				continue
			}
			if id != 0 {
				// The picker may lack permission hints. Recheck access and push rights
				// as the individual user immediately before each selected-repo operation.
				var current repository
				if err := g.request(ctx, api+"/repos/"+repo.Name, c.Access, nil, &current); err != nil {
					if err == ErrMissing {
						return nil, ErrAccess
					}
					return nil, err
				}
				if current.ID != id || current.Name != repo.Name {
					return nil, ErrChanged
				}
				repo, ok = in.repo(current)
				if !ok {
					return nil, ErrAccess
				}
				repo.homepage = current.Homepage
				return []Repo{repo}, nil
			}
			rows = append(rows, repo)
		}
		if page*100 >= batch.Count {
			return rows, nil
		}
	}
	return nil, ErrLarge
}

func (g *github) appJWT() (string, error) {
	now := time.Now().Unix()
	encode := base64.RawURLEncoding.EncodeToString
	claims, _ := json.Marshal(map[string]any{"iss": g.clientID, "iat": now - 60, "exp": now + 540})
	unsigned := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, g.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", ErrUnavailable
	}
	return unsigned + "." + encode(sig), nil
}

type scopedRepo struct {
	*github
	repo     Repo
	token    string
	verified string
}

func (g *github) scope(ctx context.Context, r Repo, permissions map[string]string) (*scopedRepo, error) {
	owner, name, _ := strings.Cut(r.Name, "/")
	if r.ID <= 0 || r.Installation <= 0 || !validPart(owner) || !validPart(name) {
		return nil, ErrAccess
	}
	jwt, err := g.appJWT()
	if err != nil {
		return nil, err
	}
	var result struct{ Token string }
	payload := map[string]any{"repository_ids": []int64{r.ID}, "permissions": permissions}
	if err = g.request(ctx, fmt.Sprintf("%s/app/installations/%d/access_tokens", api, r.Installation), jwt, payload, &result); err != nil {
		if err == ErrMissing || err == ErrChanged || err == ErrExpired {
			return nil, ErrAccess
		}
		return nil, err
	}
	if result.Token == "" {
		return nil, ErrAccess
	}
	return &scopedRepo{github: g, repo: r, token: result.Token}, nil
}

func (s *scopedRepo) call(ctx context.Context, path string, body, out any) error {
	err := s.request(ctx, api+"/repos/"+s.repo.Name+path, s.token, body, out)
	// This short-lived installation token is unrelated to the OAuth grant.
	if err == ErrExpired {
		return ErrAccess
	}
	return err
}

type countKey struct{}

func CountRequests(ctx context.Context) (context.Context, func() int64) {
	n := new(atomic.Int64)
	return context.WithValue(ctx, countKey{}, n), n.Load
}
