package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/brand"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func TestSignInAddress(t *testing.T) {
	for raw, want := range map[string]string{
		`{"email":"Ops@Example.com"}`:   "ops@example.com",
		`{"email":" a@b.test "}`:        "a@b.test",
		`{"email":"Ops <ops@x.test>"}`:  "",
		`{"email":"no-at-sign"}`:        "",
		`{"email":"a@b.test\r\nBcc:x"}`: "",
		`{"email":7}`:                   "",
		`{}`:                            "",
	} {
		got, err := signInAddress([]byte(raw))
		if got != want || (want == "") != (err != nil) {
			t.Errorf("%s: got %q, %v", raw, got, err)
		}
	}
	if maskAddress("ops@example.com") != "o•••@example.com" || maskAddress("a@b.test") != "•••@b.test" {
		t.Error("masked address changed")
	}
}

// One journey through the email link API against a disposable database:
// signup, sign-in, passkey-only administration, the first passkey window,
// adding an address to a passkey account and the per-address limit.
func TestEmailSignInLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	pool, admin := disposablePools(t, ctx)
	prefix := "em" + uuid.NewString()[:8]
	domain := prefix + ".example.test"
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
		for _, step := range []struct {
			sql string
			arg string
		}{
			{"DELETE FROM overline.email_sign_in_links WHERE email LIKE '%@'||$1::text", domain},
			{"DELETE FROM overline.platform_admins WHERE user_id IN (" + users + ")", prefix},
			{"DELETE FROM overline.admin_audit WHERE actor IN (" + users + ")", prefix},
			{`WITH spaces AS (SELECT workspace FROM overline.app_members WHERE user_id IN (` + users + `)),
   gone AS (DELETE FROM overline.app_users WHERE handle LIKE $1::text||'%')
   DELETE FROM overline.workspaces WHERE slug IN (SELECT workspace FROM spaces)`, prefix},
		} {
			if _, err := admin.Exec(cleanup, step.sql, step.arg); err != nil {
				t.Error(err)
			}
		}
	}()
	// A passkey account that later adds an address.
	exec("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Key fixture',$2)", keyUser, stamp)
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Fixture',$3)", keyUser, digest(opaque()), stamp)
	exec("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", keyUser, stamp)
	exec("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$2,$3)", digest(keyToken), keyUser, stamp+sessionLife.Milliseconds())
	exec("INSERT INTO overline.app_passkeys(id,user_id,public_key,counter) VALUES($1,$2,'\\x00',0)", prefix+"-cred", keyUser)

	origin := brand.Pilot
	app, err := New(pool, origin, func(w http.ResponseWriter, _ *http.Request, _ string) { w.WriteHeader(204) })
	if err != nil {
		t.Fatal(err)
	}
	client := 0
	request := func(token, path string, body object, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		client++
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", client)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: token})
		}
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("%s %s returned %d expected %d: %s", method, path, result.Code, status, result.Body.String())
		}
		return result
	}
	parse := func(r *httptest.ResponseRecorder) object {
		t.Helper()
		var result object
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	// Stand in for the worker: give the newest queued link a known proof.
	deliver := func(address, purpose string) string {
		t.Helper()
		token := opaque()
		tag, err := admin.Exec(ctx, `UPDATE overline.email_sign_in_links SET token_hash=$3 WHERE id=(SELECT id FROM overline.email_sign_in_links
   WHERE email=$1 AND purpose=$2 ORDER BY created DESC LIMIT 1)`, address, purpose, digest(token))
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("no %s link for %s: %v", purpose, address, err)
		}
		return token
	}
	links := func(address string) (n int) {
		t.Helper()
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.email_sign_in_links WHERE email=$1", address).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	session := func(r *httptest.ResponseRecorder) string {
		t.Helper()
		for _, c := range r.Result().Cookies() {
			if c.Name == "__Host-overline-session" && c.Value != "" {
				return c.Value
			}
		}
		t.Fatal("no session cookie")
		return ""
	}

	// Signup: the form answers the same as for a known address.
	address := "New@" + domain
	lower := strings.ToLower(address)
	request("", "/app/auth/email/request", object{"email": address}, 202)
	token := deliver(lower, "sign-up")
	preview := parse(request("", "/app/auth/email/preview", object{"token": token}, 200))
	if preview["purpose"] != "sign-up" || preview["address"] != "n•••@"+domain || preview["handle"] != "" {
		t.Fatalf("signup preview %v", preview)
	}
	// A rejected signup keeps the link.
	request("", "/app/auth/email/use", object{"token": token, "name": "Email fixture", "handle": "1bad"}, 400)
	used := request("", "/app/auth/email/use", object{"token": token, "name": "Email fixture", "handle": prefix + "-mail"}, 201)
	if body := parse(used); body["suggestPasskey"] != true || body["purpose"] != "sign-up" {
		t.Fatalf("signup result %v", body)
	}
	mailToken := session(used)
	request("", "/app/auth/email/use", object{"token": token}, 400)
	request("", "/app/auth/email/preview", object{"token": token}, 400)
	me := parse(request(mailToken, "/app/auth/session", nil, 200))["user"].(map[string]any)
	if me["email"] != lower || me["passkeys"] != false {
		t.Fatalf("session user %v", me)
	}

	// Administration stays passkey-only even for a fresh email session.
	var mailUser string
	if err := admin.QueryRow(ctx, "SELECT id FROM overline.app_users WHERE handle=$1", prefix+"-mail").Scan(&mailUser); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO overline.platform_admins(user_id,granted) VALUES($1,$2)", mailUser, stamp-1000)
	request(mailToken, "/admin/overview", nil, 401)

	// Sign-in by link. The passkey suggestion appears only on the first email sign-in.
	request("", "/app/auth/email/request", object{"email": lower}, 202)
	signIn := request("", "/app/auth/email/use", object{"token": deliver(lower, "sign-in")}, 200)
	if body := parse(signIn); body["suggestPasskey"] != false || body["purpose"] != "sign-in" {
		t.Fatalf("sign-in result %v", body)
	}
	mailToken = session(signIn)

	// The only sign-in method can't be removed.
	request(mailToken, "/app/auth/email/remove", object{}, 409)
	// A first passkey needs a fresh session; an old one must sign in again.
	if opts := parse(request(mailToken, "/app/auth/passkeys/first", object{}, 200)); opts["challenge"] == nil {
		t.Fatalf("first passkey options %v", opts)
	}
	exec("UPDATE overline.app_sessions SET expires=expires-$2 WHERE token_hash=$1", digest(mailToken), (firstPasskeyWindow + time.Minute).Milliseconds())
	request(mailToken, "/app/auth/passkeys/first", object{}, 401)
	request(keyToken, "/app/auth/passkeys/first", object{}, 409)

	// Adding another account's address answers the same and sends nothing.
	before := links(lower)
	request(keyToken, "/app/auth/email/add", object{"email": lower}, 202)
	if links(lower) != before {
		t.Fatal("queued a link for another account's address")
	}
	added := "key@" + domain
	request(keyToken, "/app/auth/email/add", object{"email": added}, 202)
	confirm := request("", "/app/auth/email/use", object{"token": deliver(added, "add-email")}, 200)
	if len(confirm.Result().Cookies()) != 0 {
		t.Fatal("confirming an address must not change sessions")
	}
	request(keyToken, "/app/auth/email/add", object{"email": added}, 409)
	me = parse(request(keyToken, "/app/auth/session", nil, 200))["user"].(map[string]any)
	if me["email"] != added || me["passkeys"] != true {
		t.Fatalf("passkey user %v", me)
	}
	request(keyToken, "/app/auth/email/remove", object{}, 200)

	// Three recent links per address, then silence.
	flood := "flood@" + domain
	for range emailPerAddress + 1 {
		request("", "/app/auth/email/request", object{"email": flood}, 202)
	}
	if links(flood) != emailPerAddress {
		t.Fatalf("per-address limit: %d links", links(flood))
	}
	request("", "/app/auth/email/request", object{"email": "bad address"}, 400)
}

// The runtime pool serves requests; the admin pool seeds and cleans fixtures.
func disposablePools(t *testing.T, ctx context.Context) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	runtimeURL, adminURL := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL"), os.Getenv("TEST_ADMIN_URL")
	if runtimeURL == "" || adminURL == "" {
		t.Skip("requires local disposable PostgreSQL and TEST_ADMIN_URL")
	}
	open := func(conn string) *pgxpool.Pool {
		loc, err := url.Parse(conn)
		if err != nil || (loc.Hostname() != "localhost" && loc.Hostname() != "127.0.0.1" && loc.Hostname() != "::1") || !strings.HasPrefix(loc.Path, "/cockblock_go_test") || loc.RawQuery != "" {
			t.Fatal("expected local disposable database")
		}
		store, err := postgres.Open(ctx, conn, os.Getenv("OVERLINE_DATABASE_CA"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Close)
		return store.Pool()
	}
	return open(runtimeURL), open(adminURL)
}
