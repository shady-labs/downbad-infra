package githubimport

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

type fakeApp struct {
	Provider
	repo        Repo
	head, state string
	pulls       int
	files       map[string]string
	deployment  Deployment
	revoked     error
}

func (f *fakeApp) AuthURL(state, _ string) string { return state }
func (f *fakeApp) Exchange(context.Context, string, string) (Credentials, error) {
	return Credentials{"private-user-token", "secret-refresh", time.Now().Add(time.Hour), 100}, nil
}
func (f *fakeApp) Repository(_ context.Context, _ Credentials, installation, repo int64) (Repo, error) {
	if installation != 4 || repo != 8 {
		return Repo{}, ErrAccess
	}
	return f.repo, f.revoked
}
func (f *fakeApp) Repos(context.Context, Credentials, int64) ([]Repo, error) {
	return []Repo{f.repo}, nil
}
func (f *fakeApp) Head(context.Context, Repo) (string, error) { return f.head, nil }
func (f *fakeApp) Source(Repo, string) Source                 { return &discoveryFixture{files: f.files} }
func (f *fakeApp) OpenPull(_ context.Context, _ Repo, _, _ string, files []File) (Pull, error) {
	f.pulls++
	for _, file := range files {
		f.files[file.Path] = file.Content
	}
	return Pull{Number: 5, State: "open"}, nil
}
func (f *fakeApp) Pull(context.Context, Repo, int, string, string, []File) (Pull, error) {
	return Pull{Number: 5, State: f.state, MergeSHA: testHead}, nil
}
func (f *fakeApp) Deployment(context.Context, Repo, string) (Deployment, error) {
	return f.deployment, nil
}

func TestGitHubImport(t *testing.T) {
	dsn := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("local TLS PostgreSQL required")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/cockblock_go_test" {
		t.Fatal("local disposable fixture required")
	}
	ctx := t.Context()
	store, err := postgres.Open(ctx, dsn, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.Pool()
	for _, path := range []string{"existing", "merged", "denied", "closed", "changed", "manual", "conflict", "disconnect", "revoked", "retry", "vercel", "default", "vars-off", "public"} {
		t.Run(path, func(t *testing.T) {
			slug := "gh-" + uuid.NewString()[:12]
			sql := func(q string, args ...any) {
				t.Helper()
				if _, e := pool.Exec(ctx, q, append([]any{slug}, args...)...); e != nil {
					t.Fatal(e)
				}
			}
			sql("INSERT INTO overline.workspaces(slug,name,token_hash,created,self_serve) VALUES($1,$1,$1,0,true)")
			defer sql("DELETE FROM overline.workspaces WHERE slug=$1")
			sql("INSERT INTO overline.app_users(id,name,handle,created) VALUES($1,$1,$1,0)")
			defer sql("DELETE FROM overline.app_users WHERE id=$1")
			sql("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,0)")
			f := &fakeApp{repo: Repo{ID: 8, Installation: 4, Name: "org/private", Branch: "main", Write: true}, head: testBase, state: "open", files: map[string]string{
				"apps/store/package.json": nextFixture, "apps/store/app/page.tsx": "", "apps/web/package.json": nextFixture, "apps/web/app/health/route.ts": "export async function GET() {}",
			}}
			block, _ := aes.NewCipher(make([]byte, 32))
			seal, _ := cipher.NewGCMWithRandomNonce(block)
			const target = "https://store.example.com/api/health"
			build, marker := "", ""
			c := config{Provider: f, cipher: seal, slug: "pninefive-test", allowed: []string{slug}, webhook: strings.Repeat("k", 48), check: func(_ context.Context, v string) (bool, string, string) { return v == target, build, marker }}
			if path == "public" {
				c.allowed = []string{"*"}
				delete(f.files, "apps/web/package.json")
				delete(f.files, "apps/web/app/health/route.ts")
				f.repo.homepage = "https://store.example.com/"
			}
			call := func(in input, want error) any {
				t.Helper()
				v, e := c.run(ctx, pool, slug, slug, "browser", in)
				if !errors.Is(e, want) {
					t.Fatalf("%s: %v want %v", in.Action, e, want)
				}
				return v
			}
			state := call(input{Action: "connect"}, nil).(object)["url"].(string)
			callback := input{Action: "callback", Code: "test", State: state}
			if _, e := c.run(ctx, pool, slug, slug, "other", callback); e != ErrExpired {
				t.Fatal("accepted other browser")
			}
			if _, e := c.run(ctx, pool, slug, "other", "browser", callback); e == nil {
				t.Fatal("accepted other user")
			}
			// Public availability still requires real workspace membership.
			wrongWorkspace := disabled
			if path == "public" {
				wrongWorkspace = conflict
			}
			if _, e := c.run(ctx, pool, "other", slug, "browser", callback); e != wrongWorkspace {
				t.Fatalf("wrong workspace: got %v, want %v", e, wrongWorkspace)
			}
			call(callback, nil)
			call(callback, ErrExpired)
			if path == "public" {
				other := slug + "-two"
				sql("INSERT INTO overline.workspaces(slug,name,token_hash,created,self_serve) VALUES($2,$2,$1||'-two',0,true)", other)
				defer sql("DELETE FROM overline.workspaces WHERE slug=$2 AND name=$2 AND token_hash=$1||'-two'", other)
				sql("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,0)", other)
				result, e := c.run(ctx, pool, other, slug, "browser", input{Action: "status"})
				if e != nil || result.(object)["connected"] != false || result.(object)["enabled"] != true {
					t.Fatal("inherited other workspace connection", e)
				}
				if _, e = c.run(ctx, pool, other, slug, "browser", callback); e != ErrExpired {
					t.Fatal("cross-workspace callback", e)
				}
			}
			var encrypted []byte
			if e := pool.QueryRow(ctx, "SELECT credentials FROM overline.github_connections WHERE workspace=$1", slug).Scan(&encrypted); e != nil || strings.Contains(string(encrypted), "private-user") {
				t.Fatal("credential storage")
			}
			in := input{Action: "discover", Installation: 4, Repo: 8, SHA: testBase, Name: f.repo.Name, Branch: f.repo.Branch, Root: "apps/store", Target: target}
			discovered := call(in, nil).(object)
			services := discovered["services"].([]Service)
			if path == "public" {
				choices := discovered["suggestions"].(map[string][]suggestion)[in.Root]
				if len(services) != 1 || len(choices) != 1 || choices[0].Source != "homepage" {
					t.Fatal("homepage discovery")
				}
				in.Target = choices[0].Origin + services[0].Route
				if in.Target != target {
					t.Fatal("wrong suggested endpoint")
				}
			} else if len(services) != 2 {
				t.Fatal("monorepo")
			}
			in.Action = "plan"
			in.Branch = "old"
			call(in, ErrChanged)
			in.Branch = "main"
			reviewed := in.Target
			in.Target = "https://127.0.0.1/api/health"
			call(in, invalid)
			in.Target = reviewed
			if path == "existing" {
				in.Root = "apps/web"
				in.Target = "https://web.example.com/health"
			}
			plan := call(in, nil).(object)
			id := plan["id"].(string)
			step := func(action string) object { t.Helper(); return call(input{Action: action, ID: id}, nil).(object) }
			expect := func(action, state string) object {
				t.Helper()
				v := step(action)
				if v["state"] != state {
					t.Fatalf("%s %v want %s", action, v["state"], state)
				}
				return v
			}
			if path == "denied" || path == "changed" {
				want := ErrChanged
				if path == "denied" {
					f.repo.Write = false
					want = ErrAccess
				} else {
					f.head = testHead
				}
				call(input{Action: "commit", ID: id}, want)
				if f.pulls != 0 {
					t.Fatal("unexpected write")
				}
				return
			}
			if path != "existing" {
				expect("commit", "opening")
				expect("commit", "opening")
				if path == "disconnect" {
					call(input{Action: "disconnect"}, nil)
					call(input{Action: "refresh", ID: id}, ErrExpired)
					if f.pulls != 0 {
						t.Fatal("wrote after disconnect")
					}
					return
				}
				if path == "revoked" {
					f.revoked = ErrExpired
					call(input{Action: "refresh", ID: id}, ErrExpired)
					f.revoked = nil
					if call(input{Action: "status"}, nil).(object)["connected"] != false {
						t.Fatal("expired connection")
					}
					return
				}
				sql("UPDATE overline.github_imports SET due=0 WHERE workspace=$1")
				c.tick(ctx, pool)
				if f.pulls != 1 {
					t.Fatal("worker did not open reviewed PR")
				}
				expect("refresh", "review")
				expect("refresh", "review")
				if f.pulls != 1 {
					t.Fatal("duplicate pull")
				}
				if path == "closed" {
					f.state = "closed"
					expect("refresh", "closed")
					return
				}
				f.state = "merged"
				f.head = testHead
				f.deployment = Deployment{ID: 7, State: "pending"}
				expect("refresh", "deployment")
				if path == "default" || path == "vars-off" || path == "public" {
					f.deployment = Deployment{}
					if path == "vars-off" {
						f.deployment = Deployment{ID: 9, State: "success", Build: hash("current")}
					}
					expected := setupMarker(f.repo.ID, testBase, Service{Root: "apps/store", Framework: "Next.js"})
					marker = hash(expected + ":old")
					expect("refresh", "deployment")
					marker = expected
					if path == "default" {
						marker = hash(expected + ":" + testHead)
						build = hash("current")
					}
					expect("refresh", "checking")
				} else if path == "manual" {
					f.deployment = Deployment{}
					expect("refresh", "deployment")
					sql("UPDATE overline.github_imports SET plan=jsonb_set(plan,'{MergedAt}','1') WHERE workspace=$1")
					expect("refresh", "manual")
					expect("verify", "checking")
				} else {
					if path == "retry" {
						f.deployment.State = "failure"
						expect("refresh", "failed")
					}
					f.deployment = Deployment{ID: 8, State: "success", URL: "https://store.example.com"}
					if path == "vercel" {
						f.deployment = Deployment{ID: 9, State: "success", Build: hash("current")}
						expect("refresh", "deployment")
						build = hash("wrong")
						expect("refresh", "deployment")
						build = hash("current")
					}
					if path == "conflict" {
						f.deployment.URL = "https://other.example.com"
						call(input{Action: "refresh", ID: id}, ErrChanged)
						return
					}
					if path == "retry" {
						expect("refresh", "failed")
						expect("retry", "checking")
					} else {
						expect("refresh", "checking")
					}
				}
			} else {
				expect("commit", "checking")
			}
			monitor := expect("refresh", "checking")["monitor"].(string)
			sql("INSERT INTO overline.checks(workspace,monitor,time,state,detail,probe_region,http_status) VALUES($1,$2,$3,'down','HTTP 503','iad1',503)", monitor, time.Now().UnixMilli())
			expect("refresh", "ready")
			rows := call(input{Action: "repos", Installation: 4}, nil).(object)["repos"].([]decorated)
			if len(rows) != 1 || len(rows[0].Jobs) != 1 || rows[0].Jobs[0]["result"].(*reading).Code != 503 {
				t.Fatal("first failed check not preserved")
			}
			in.SHA = f.head
			reused := call(in, nil).(object)
			if reused["kind"] != "reuse" || reused["monitor"] != monitor {
				t.Fatal("duplicate monitor")
			}
			id = reused["id"].(string)
			expect("commit", "checking")
			c.allowed = nil
			call(input{Action: "refresh", ID: id}, disabled)
			call(input{Action: "disconnect"}, nil)
			var n int
			if err := pool.QueryRow(ctx, "SELECT count(*) FROM overline.monitors WHERE workspace=$1", slug).Scan(&n); err != nil || n != 1 {
				t.Fatal("disconnect changed monitoring")
			}
			sql("DELETE FROM overline.checks WHERE workspace=$1")
			sql("DELETE FROM overline.monitors WHERE workspace=$1")
		})
	}
	secret := strings.Repeat("a", 40)
	c := config{Provider: &fakeApp{}, webhook: secret, allowed: []string{"*"}}
	body := "{\"installation\":{\"id\":4},\"action\":\"created\",\"nonce\":\"" + uuid.NewString() + "\"}"
	send := func(delivery, content string) int {
		h := hmac.New(sha256.New, []byte(secret))
		h.Write([]byte(body))
		r := httptest.NewRequest("POST", "/github/events", strings.NewReader(content))
		r.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(h.Sum(nil)))
		r.Header.Set("X-GitHub-Delivery", delivery)
		r.Header.Set("X-GitHub-Event", "deployment_status")
		return c.receive(r, pool)
	}
	id := uuid.NewString()
	if send(id, body+" ") != 403 || send(id, body) != 202 || send(id, body) != 409 || send(uuid.NewString(), body) != 409 {
		t.Fatal("webhook signature/replay")
	}
}
