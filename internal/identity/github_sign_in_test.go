package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shady-labs/cockblock-api/internal/brand"
)

// Codes stand in for GitHub's answer: each maps to one identity.
type fakeGitHub map[string]githubIdentity

func (f fakeGitHub) authURL(state, challenge string) string {
	return "https://github.test/authorize?" + url.Values{"state": {state}, "code_challenge": {challenge}}.Encode()
}

func (f fakeGitHub) identify(_ context.Context, code, verifier string) (githubIdentity, error) {
	who, ok := f[code]
	if !ok || len(verifier) != 86 {
		return githubIdentity{}, fail(400, "GitHub didn’t confirm this sign-in. Try again.")
	}
	return who, nil
}

func TestGitHubSignInUnconfigured(t *testing.T) {
	previous := githubLoginProvider
	githubLoginProvider = func() githubLogin { return nil }
	t.Cleanup(func() { githubLoginProvider = previous })
	app, err := New(nil, brand.Pilot, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/app/auth/github/start", bytes.NewReader([]byte("{}")))
	req.Header.Set("Origin", brand.Public)
	req.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	app.ServeHTTP(result, req)
	if result.Code != 404 {
		t.Fatalf("unconfigured GitHub sign-in returned %d", result.Code)
	}
}

// Signup, sign-in, passkey-only administration, the last-method guard and
// connecting GitHub to an existing passkey account.
func TestGitHubSignInLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	pool, admin := disposablePools(t, ctx)
	prefix := "gh" + uuid.NewString()[:8]
	base := rand.Int64N(1<<40) + 1
	provider := fakeGitHub{
		"new": {ID: base, Login: "octo-" + prefix},
		"key": {ID: base + 1, Login: "key-" + prefix},
	}
	previous := githubLoginProvider
	githubLoginProvider = func() githubLogin { return provider }
	t.Cleanup(func() { githubLoginProvider = previous })
	keyUser, keyToken := prefix+"-key", opaque()
	stamp := time.Now().UnixMilli()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		cleanup, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		users := "SELECT id FROM overline.app_users WHERE handle LIKE $1::text||'%'"
		for _, sql := range []string{
			"DELETE FROM overline.platform_admins WHERE user_id IN (" + users + ")",
			`WITH spaces AS (SELECT workspace FROM overline.app_members WHERE user_id IN (` + users + `)),
   gone AS (DELETE FROM overline.app_users WHERE handle LIKE $1::text||'%')
   DELETE FROM overline.workspaces WHERE slug IN (SELECT workspace FROM spaces)`,
		} {
			if _, err := admin.Exec(cleanup, sql, prefix); err != nil {
				t.Error(err)
			}
		}
	}()
	exec("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Key fixture',$2)", keyUser, stamp)
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Fixture',$3)", keyUser, digest(opaque()), stamp)
	exec("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", keyUser, stamp)
	exec("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$2,$3)", digest(keyToken), keyUser, stamp+sessionLife.Milliseconds())
	exec("INSERT INTO overline.app_passkeys(id,user_id,public_key,counter) VALUES($1,$2,'\\x00',0)", prefix+"-cred", keyUser)

	app, err := New(pool, brand.Pilot, func(w http.ResponseWriter, _ *http.Request, _ string) { w.WriteHeader(204) })
	if err != nil {
		t.Fatal(err)
	}
	client := 0
	type jar struct{ session, challenge string }
	request := func(c *jar, path string, body any, status int) object {
		t.Helper()
		method := "GET"
		var b []byte
		if body != nil {
			method = "POST"
			b, _ = json.Marshal(body)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		client++
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:4000", client%250+1)
		req.Header.Set("Origin", brand.Public)
		req.Header.Set("Content-Type", "application/json")
		if c.session != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: c.session})
		}
		if c.challenge != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-overline-challenge", Value: c.challenge})
		}
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("%s %s returned %d expected %d: %s", method, path, result.Code, status, result.Body.String())
		}
		for _, k := range result.Result().Cookies() {
			switch k.Name {
			case "__Host-overline-session":
				c.session = k.Value
			case "__Host-overline-challenge":
				c.challenge = k.Value
			}
		}
		var out object
		_ = json.Unmarshal(result.Body.Bytes(), &out)
		return out
	}
	start := func(c *jar, connect bool) string {
		t.Helper()
		link, err := url.Parse(request(c, "/app/auth/github/start", object{"connect": connect}, 200)["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return link.Query().Get("state")
	}

	if request(&jar{}, "/app/auth/session", nil, 200)["githubSignIn"] != true {
		t.Fatal("configured GitHub sign-in not offered")
	}
	// A wrong state consumes nothing; the right one starts a signup.
	browser := &jar{}
	state := start(browser, false)
	request(browser, "/app/auth/github/finish", object{"code": "new", "state": opaque()}, 400)
	if got := request(browser, "/app/auth/github/finish", object{"code": "new", "state": state}, 200); got["purpose"] != "sign-up" || got["login"] != "octo-"+prefix {
		t.Fatalf("new identity %v", got)
	}
	if browser.session != "" {
		t.Fatal("an unfinished signup must not sign in")
	}
	request(browser, "/app/auth/github/finish", object{"code": "new", "state": state}, 400)
	request(browser, "/app/auth/github/create", object{"name": "GitHub fixture", "handle": "1bad"}, 400)
	if got := request(browser, "/app/auth/github/create", object{"name": "GitHub fixture", "handle": prefix + "-gh"}, 201); got["suggestPasskey"] != true {
		t.Fatalf("signup %v", got)
	}
	me := request(browser, "/app/auth/session", nil, 200)["user"].(map[string]any)
	if me["github"] != "octo-"+prefix || me["passkeys"] != false {
		t.Fatalf("session user %v", me)
	}
	var ghUser, method string
	if err := admin.QueryRow(ctx, "SELECT user_id,method FROM overline.app_sessions WHERE token_hash=$1", digest(browser.session)).Scan(&ghUser, &method); err != nil || method != "github" {
		t.Fatalf("session method %q: %v", method, err)
	}
	exec("INSERT INTO overline.platform_admins(user_id,granted) VALUES($1,$2)", ghUser, stamp-1000)
	request(browser, "/admin/overview", nil, 401)
	request(browser, "/app/auth/github/unlink", object{}, 409)

	// Signing in again reuses the account; the passkey offer came with signup.
	again := &jar{}
	if got := request(again, "/app/auth/github/finish", object{"code": "new", "state": start(again, false)}, 200); got["purpose"] != "sign-in" || got["suggestPasskey"] != false || again.session == "" {
		t.Fatalf("sign-in %v", got)
	}

	// A passkey account connects GitHub; another account's GitHub is refused.
	key := &jar{session: keyToken}
	if got := request(key, "/app/auth/github/finish", object{"code": "key", "state": start(key, true)}, 200); got["purpose"] != "connect" {
		t.Fatalf("connect %v", got)
	}
	request(key, "/app/auth/github/finish", object{"code": "new", "state": start(key, true)}, 409)
	if me := request(key, "/app/auth/session", nil, 200)["user"].(map[string]any); me["github"] != "key-"+prefix {
		t.Fatalf("connected user %v", me)
	}
	request(key, "/app/auth/github/unlink", object{}, 200)
	request(&jar{}, "/app/auth/github/start", object{"connect": true}, 401)
}
