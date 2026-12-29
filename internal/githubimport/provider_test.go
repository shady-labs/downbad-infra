package githubimport

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Route every request through a synthetic GitHub, including redirect handling.
type fakeTransport http.HandlerFunc

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f(w, r)
	return w.Result(), nil
}

const (
	testRepoPath  = "/repos/octo/site"
	testBranch    = "pninefive/health-1234567890abcdef12345678"
	testBase      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testHead      = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testHandler   = "cccccccccccccccccccccccccccccccccccccccc"
	testRouteTest = "dddddddddddddddddddddddddddddddddddddddd"
)

func sampleRepo() Repo {
	return Repo{Name: "octo/site", ID: 17, Installation: 4, Branch: "main", Write: true}
}

func fakeGitHub(t *testing.T, h http.HandlerFunc) *github {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	p, err := NewProvider("9", "id", "secret", string(pemKey), "https://pninefive.xyz/app")
	if err != nil {
		t.Fatal(err)
	}
	g := p.(*github)
	g.client.Transport = fakeTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" && r.URL.Host != "github.com" {
			t.Fatal("unexpected destination")
		}
		if r.URL.Path == "/app/installations/4/access_tokens" {
			parts := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
			if len(parts) != 3 || r.Method != "POST" {
				t.Fatal("missing app JWT")
			}
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig) != nil {
				t.Fatal("invalid signature")
			}
			raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claims struct {
				Iss      string
				Iat, Exp int64
			}
			now := time.Now().Unix()
			if json.Unmarshal(raw, &claims) != nil || claims.Iss != "id" || claims.Iat > now || claims.Exp <= now || claims.Exp > now+600 {
				t.Fatal("invalid JWT claims")
			}
			var body struct {
				IDs         []int `json:"repository_ids"`
				Permissions map[string]string
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || !slices.Equal(body.IDs, []int{17}) {
				t.Fatal("token was not restricted to repo")
			}
			allowed := false
			for _, perms := range []map[string]string{{"contents": "read"}, {"contents": "write", "pull_requests": "write"}, {"contents": "read", "pull_requests": "read"}, {"deployments": "read"}} {
				if maps.Equal(body.Permissions, perms) {
					allowed = true
				}
			}
			if !allowed {
				t.Fatal("overbroad permissions")
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"token":"scoped"}`)
			return
		}
		h(w, r)
	})
	return g
}

func TestProviderOAuthAndPicker(t *testing.T) {
	ctx, count := CountRequests(t.Context())
	verifier := strings.Repeat("a", 43)
	currentID := 17
	suspended, push := false, true
	g := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/oauth/access_token" {
			if r.Method != "POST" || r.URL.RawQuery != "" || r.URL.Host != "github.com" || r.ParseForm() != nil || r.Form.Get("client_secret") != "secret" {
				t.Fatal("exchange must use form body")
			}
			if r.Form.Get("grant_type") == "refresh_token" {
				if r.Form.Get("refresh_token") != "refresh" {
					t.Fatal("missing refresh token")
				}
			} else if r.Form.Get("code_verifier") != verifier || r.Form.Get("code") != "code" {
				t.Fatal("missing PKCE")
			}
			fmt.Fprint(w, `{"access_token":"user","refresh_token":"refresh","expires_in":28800}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer user" {
			t.Fatal("not a user token")
		}
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":5}`)
		case "/user/installations":
			marker := "null"
			if suspended {
				marker = `"2026-01-01T00:00:00Z"`
			}
			fmt.Fprintf(w, `{"total_count":2,"installations":[{"id":4,"app_id":9,"account":{"login":"octo"},"suspended_at":%s,"permissions":{"contents":"write","pull_requests":"write"}},{"id":6,"app_id":11,"account":{"login":"hidden"}}]}`, marker)
		case "/user/installations/4/repositories":
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"total_count":101,"repositories":[{"id":8,"full_name":"octo/one"}]}`)
			} else {
				fmt.Fprint(w, `{"total_count":101,"repositories":[{"id":8,"full_name":"octo/one"},{"id":17,"full_name":"octo/site"},{"id":88,"full_name":"other/transfer"}]}`)
			}
		case testRepoPath:
			fmt.Fprintf(w, `{"id":%d,"full_name":"octo/site","homepage":"https://site.example.org","permissions":{"push":%t},"default_branch":"main"}`, currentID, push)
		default:
			t.Fatal("unexpected picker path")
		}
	})
	u, _ := url.Parse(g.AuthURL("opaque", "challenge"))
	if u.Query().Get("state") != "opaque" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") != "challenge" || u.Query().Has("client_secret") {
		t.Fatal("invalid authorization")
	}
	c, err := g.Exchange(ctx, "code", verifier)
	if err != nil || c.UserID != 5 || count() != 2 {
		t.Fatal("exchange", err)
	}
	if _, err = g.Refresh(ctx, c); err != nil {
		t.Fatal(err)
	}
	wrong := c
	wrong.UserID++
	if _, err = g.Refresh(ctx, wrong); err != ErrAccess {
		t.Fatal("refresh changed identity")
	}
	a, err := g.Accounts(ctx, c)
	if err != nil || len(a) != 1 || a[0].Login != "octo" {
		t.Fatal("accounts", err)
	}
	rows, err := g.Repos(ctx, c, 4)
	if err != nil || len(rows) != 2 || rows[1].Name != "octo/site" {
		t.Fatal("picker", err)
	}
	want := sampleRepo()
	want.homepage = "https://site.example.org"
	if raw, err := json.Marshal(want); err != nil || strings.Contains(string(raw), "site.example.org") {
		t.Fatal("exposed repository metadata")
	}
	if r, err := g.Repository(ctx, c, 4, 17); err != nil || r != want {
		t.Fatal("selected", err)
	}
	push = false
	if r, err := g.Repository(ctx, c, 4, 17); err != nil || r.Write {
		t.Fatal("stale push rights")
	}
	currentID++
	if _, err := g.Repository(ctx, c, 4, 17); err != ErrChanged {
		t.Fatal("reused repo name")
	}
	suspended = true
	if _, err := g.Repository(ctx, c, 4, 17); err != ErrAccess {
		t.Fatal("suspended installation")
	}
}

func TestProviderBoundedSourceAndErrors(t *testing.T) {
	ctx := t.Context()
	code := 200
	g := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer scoped" {
			t.Fatal("unscoped")
		}
		if code != 200 {
			w.Header().Set("Location", "https://outside.invalid/")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(code)
			fmt.Fprint(w, "private errors")
			return
		}
		switch r.URL.Path {
		case testRepoPath + "/git/ref/heads/main":
			fmt.Fprintf(w, `{"ref":"refs/heads/main","object":{"type":"commit","sha":"%s"}}`, testBase)
		case testRepoPath + "/git/trees/" + testHead:
			fmt.Fprint(w, `{"truncated":true}`)
		case testRepoPath + "/git/trees/" + testBase:
			fmt.Fprintf(w, `{"tree":[{"path":"app","type":"tree"},{"path":"link","type":"blob","mode":"120000"},{"path":"large","type":"blob","mode":"100644","size":200000},{"path":"package.json","type":"blob","mode":"100644","sha":"%s","size":2}]}`, testHandler)
		case testRepoPath + "/git/blobs/" + testHandler:
			fmt.Fprintf(w, `{"encoding":"base64","size":2,"sha":"%s","content":"e30="}`, testHandler)
		default:
			t.Fatal("unexpected source path")
		}
	})
	r := sampleRepo()
	if sha, err := g.Head(ctx, r); err != nil || sha != testBase {
		t.Fatal("head", err)
	}
	src := g.Source(r, testBase)
	if names, err := src.Paths(ctx); err != nil || len(names) != 4 || names[0] != "app/" {
		t.Fatal("tree", err)
	}
	if body, err := src.Read(ctx, "package.json"); err != nil || body != "{}" {
		t.Fatal("manifest", err)
	}
	for file, want := range map[string]error{"link": ErrChanged, "large": ErrLarge, "unknown": ErrMissing} {
		if _, err := src.Read(ctx, file); err != want {
			t.Fatal(file, err)
		}
	}
	if _, err := g.Source(r, testHead).Paths(ctx); err != ErrLarge {
		t.Fatal("truncated")
	}
	for n, want := range map[int]error{302: ErrChanged, 403: ErrRate, 401: ErrAccess, 429: ErrRate, 500: ErrUnavailable} {
		code = n
		if _, err := g.Head(ctx, r); err != want {
			t.Fatal(n, err)
		}
	}
}

func TestProviderPullRetryAndTamper(t *testing.T) {
	files, _, err := proposal(sampleRepo().ID, testBase, Service{Framework: "Next.js (src/app)", Root: "web", Route: healthPath, Kind: "pr"})
	if err != nil {
		t.Fatal(err)
	}
	current := testBase
	p := pullInfo{Number: 12, Head: pullRef{Ref: testBranch, SHA: testHead}, Base: pullRef{Ref: "main", SHA: testBase}, State: "open"}
	p.Head.Repo.ID = 17
	p.Base.Repo.ID = 17
	refs, pulls := 0, 0
	extra := false
	g := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, testRepoPath+"/") || r.Header.Get("Authorization") != "Bearer scoped" {
			t.Fatal("unexpected repo")
		}
		path := strings.TrimPrefix(r.URL.Path, testRepoPath)
		switch r.Method + " " + path {
		case "GET /pulls":
			if r.URL.Query().Get("state") != "all" || r.URL.Query().Get("head") != "octo:"+testBranch {
				t.Fatal("unbounded pull lookup")
			}
			if pulls == 0 {
				fmt.Fprint(w, "[]")
			} else {
				fmt.Fprint(w, `[{"number":12}]`)
			}
		case "GET /git/ref/heads/main":
			fmt.Fprintf(w, `{"ref":"refs/heads/main","object":{"type":"commit","sha":"%s"}}`, current)
		case "GET /git/ref/heads/" + testBranch:
			if refs == 0 {
				w.WriteHeader(404)
				return
			}
			fmt.Fprintf(w, `{"ref":"refs/heads/%s","object":{"type":"commit","sha":"%s"}}`, testBranch, testHead)
		case "GET /git/commits/" + testBase:
			fmt.Fprintf(w, `{"sha":"%s","tree":{"sha":"%s"}}`, testBase, testBase)
		case "POST /git/trees":
			var body struct {
				Base string `json:"base_tree"`
				Tree []struct{ Path, Type, Mode, Content string }
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Base != testBase || len(body.Tree) != 2 {
				t.Fatal("expected two files")
			}
			for i, f := range body.Tree {
				if f.Path != files[i].Path || f.Content != files[i].Content || f.Mode != "100644" || f.Type != "blob" {
					t.Fatal("file altered")
				}
			}
			fmt.Fprintf(w, `{"sha":"%s"}`, testRouteTest)
		case "POST /git/commits":
			var body struct {
				Parents []string
				Tree    string
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Tree != testRouteTest || !slices.Equal(body.Parents, []string{testBase}) {
				t.Fatal("unreviewed parent")
			}
			fmt.Fprintf(w, `{"sha":"%s"}`, testHead)
		case "POST /git/refs":
			var body struct{ Ref, SHA string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Ref != "refs/heads/"+testBranch || body.SHA != testHead {
				t.Fatal("wrong ref")
			}
			refs++
			// Lost response after GitHub published the branch.
			w.WriteHeader(503)
		case "GET /git/commits/" + testHead:
			fmt.Fprintf(w, `{"sha":"%s","parents":[{"sha":"%s"}]}`, testHead, testBase)
		case "GET /git/trees/" + testBase:
			fmt.Fprint(w, `{"tree":[]}`)
		case "GET /git/trees/" + testHead:
			entries := []gitEntry{{Path: files[0].Path, SHA: testHandler, Type: "blob", Mode: "100644", Size: len(files[0].Content)}, {Path: files[1].Path, SHA: testRouteTest, Type: "blob", Mode: "100644", Size: len(files[1].Content)}}
			if extra {
				entries = append(entries, gitEntry{Path: "unexpected", SHA: testRouteTest, Type: "blob", Mode: "100644"})
			}
			json.NewEncoder(w).Encode(map[string]any{"tree": entries})
		case "GET /git/blobs/" + testHandler, "GET /git/blobs/" + testRouteTest:
			sha := strings.TrimPrefix(path, "/git/blobs/")
			content := files[0].Content
			if sha == testRouteTest {
				content = files[1].Content
			}
			fmt.Fprintf(w, `{"sha":"%s","encoding":"base64","size":%d,"content":"%s"}`, sha, len(content), base64.StdEncoding.EncodeToString([]byte(content)))
		case "POST /pulls":
			var body struct{ Head, Base, Body string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Head != testBranch || body.Base != "main" || !strings.Contains(body.Body, "Rollback") {
				t.Fatal("malformed PR")
			}
			pulls++
			// Simulate another in-flight job winning the PR create race.
			w.WriteHeader(422)
		case "GET /pulls/12":
			json.NewEncoder(w).Encode(p)
		default:
			t.Fatalf("unexpected operation %s %s", r.Method, path)
		}
	})
	ctx := t.Context()
	r := sampleRepo()
	open := func() (Pull, error) { return g.OpenPull(ctx, r, testBase, testBranch, files) }
	read := func() (Pull, error) { return g.Pull(ctx, r, 12, testBranch, testBase, files) }
	r.Write = false
	if _, err := open(); err != ErrAccess {
		t.Fatal("read-only repo")
	}
	r.Write = true
	current = testHead
	if _, err := open(); err != ErrChanged {
		t.Fatal("stale base")
	}
	current = testBase
	if _, err := open(); err != ErrUnavailable {
		t.Fatal("expected lost response", err)
	}
	for range 2 {
		if pr, err := open(); err != nil || pr.State != "open" || pr.Number != 12 {
			t.Fatal("recovery", err)
		}
	}
	if refs != 1 || pulls != 1 {
		t.Fatal("duplicate writes")
	}
	p.Head.Repo.ID++
	if _, err := read(); err != ErrChanged {
		t.Fatal("accepted fork")
	}
	p.Head.Repo.ID--
	p.Base.Ref = "other"
	if _, err := read(); err != ErrChanged {
		t.Fatal("accepted different base")
	}
	p.Base.Ref = "main"
	extra = true
	if _, err := read(); err != ErrChanged {
		t.Fatal("accepted extra files")
	}
	extra = false
	p.State = "closed"
	if pr, err := open(); err != nil || pr.State != "closed" || pulls != 1 {
		t.Fatal("reopened PR")
	}
	p.Merged = true
	p.MergeSHA = testHandler
	if pr, err := read(); err != nil || pr.State != "merged" || pr.MergeSHA != testHandler {
		t.Fatal("squash revision", err)
	}
	files[0].Content += "extra"
	if _, err := open(); err != ErrChanged {
		t.Fatal("mutated plan")
	}
}

func TestProviderProductionOnly(t *testing.T) {
	state, env, target := "success", "Production", "https://example.com"
	g := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testRepoPath + "/deployments":
			if r.URL.Query().Get("sha") != testHead {
				t.Fatal("missing revision")
			}
			fmt.Fprintf(w, `[{"id":1,"environment":"Production","sha":"%s"},{"id":2,"environment":"Preview","sha":"%s"},{"id":3,"environment":"Production","sha":"%s"},{"id":4,"environment":"Production","sha":"%s"}]`, testBase, testHead, testHead, testHead)
		case testRepoPath + "/deployments/3/statuses":
			fmt.Fprintf(w, `[{"environment":"%s","state":"%s","environment_url":"%s"}]`, env, state, target)
		default:
			t.Fatal("unrelated deployment")
		}
	})
	check := func(want string) {
		t.Helper()
		d, err := g.Deployment(t.Context(), sampleRepo(), testHead)
		if err != nil || d.State != want || want == "success" && (d.ID != 3 || d.URL != target) || want != "success" && d.URL != "" {
			t.Fatal("deployment", d, err)
		}
	}
	check("success")
	state = "failure"
	check("failure")
	state = "in_progress"
	check("pending")
	state = "success"
	env = "Preview"
	check("pending")
	env = "Production"
	target = "https://example.com/?token=private"
	check("pending")
}

func TestInstallationExpiryPreservesUserGrant(t *testing.T) {
	g := fakeGitHub(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	if _, err := g.Accounts(t.Context(), Credentials{Access: "user"}); err != ErrExpired {
		t.Fatalf("user authorization lost: %v", err)
	}
	if _, err := g.Head(t.Context(), sampleRepo()); err != ErrAccess {
		t.Fatalf("scope lost: %v", err)
	}
}
