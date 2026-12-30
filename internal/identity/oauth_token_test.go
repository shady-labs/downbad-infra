package identity

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func TestOAuthTokenForm(t *testing.T) {
	for _, tt := range []struct {
		method, query, body string
		status              int
	}{
		{"GET", "", "", 405},
		{"POST", "?code=test", "", 400},
		{"POST", "", "client_id=" + oauthClientID + "&client_id=" + oauthClientID, 400},
		{"POST", "", "client_id=" + oauthClientID + "&client_secret=x", 400},
		{"POST", "", "client_id=" + oauthClientID + "&grant_type=password", 400},
		{"POST", "", "client_id=" + oauthClientID + "&grant_type=authorization_code&code=" + opaque(), 400},
		{"POST", "", "client_id=" + oauthClientID + "&grant_type=refresh_token&refresh_token=" + opaque(), 400},
		{"POST", "", strings.Repeat("x", 8193), 400},
	} {
		r := httptest.NewRequest(tt.method, "/oauth/token"+tt.query, strings.NewReader(tt.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		OAuthToken(w, r, nil)
		if w.Code != tt.status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Pragma") != "no-cache" {
			t.Errorf("unexpected OAuth response %d %v", w.Code, w.Header())
		}
	}
}

func TestOAuthTokens(t *testing.T) {
	runtimeURL, adminURL := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL"), os.Getenv("TEST_ADMIN_URL")
	if runtimeURL == "" || adminURL == "" {
		t.Skip("requires local disposable PostgreSQL")
	}
	ctx := t.Context()
	var target string
	fixture := func(conn string) *postgres.Store {
		loc, err := url.Parse(conn)
		if err != nil || (loc.Hostname() != "localhost" && loc.Hostname() != "127.0.0.1" && loc.Hostname() != "::1") || !strings.HasPrefix(loc.Path, "/cockblock_go_test") || loc.RawQuery != "" || target != "" && target != loc.Host+loc.Path {
			t.Fatal("expected matching disposable database")
		}
		target = loc.Host + loc.Path
		s, err := postgres.Open(ctx, conn, os.Getenv("OVERLINE_DATABASE_CA"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	store, admin := fixture(runtimeURL), fixture(adminURL).Pool()
	pool := store.Pool()
	uid := "oa-" + uuid.NewString()[:8]
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UnixMilli()
	exec("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Identity fixture',$2)", uid, stamp)
	defer exec("DELETE FROM overline.app_users WHERE id=$1", uid)
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Fixture',$3)", uid, digest(opaque()), stamp)
	defer exec("DELETE FROM overline.workspaces WHERE slug=$1", uid)
	exec("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", uid, stamp)

	verifier := opaque()
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	issue := func(nonce string) (string, error) {
		var code string
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var err error
			code, err = IssueOAuthCode(ctx, tx, uid, uid, oauthClientID, oauthRedirect, oauthResource, challenge, oauthScopes, nonce)
			return err
		})
		return code, err
	}
	nonce := opaque()
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return DenyOAuthCode(ctx, tx, nonce) }); err != nil {
		t.Fatal(err)
	}
	if _, err := issue(nonce); err == nil {
		t.Fatal("accepted a denied nonce")
	}
	authorize := func() url.Values {
		nonce := opaque()
		code, err := issue(nonce)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = issue(nonce); err == nil {
			t.Fatal("reused approval")
		}
		return url.Values{"grant_type": {"authorization_code"}, "client_id": {oauthClientID}, "code": {code}, "code_verifier": {verifier}, "resource": {oauthResource}, "redirect_uri": {oauthRedirect}}
	}
	type result struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Scope   string `json:"scope"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
		status  int
	}
	request := func(path string, form url.Values) result {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if path == "/oauth/revoke" {
			OAuthRevoke(w, r, pool)
		} else {
			OAuthToken(w, r, pool)
		}
		var out result
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Error("invalid token endpoint JSON")
		}
		out.status = w.Code
		return out
	}
	token := func(form url.Values, want string) result {
		t.Helper()
		out := request("/oauth/token", form)
		if want == "" {
			if out.status != 200 || out.Error != "" || !strings.HasPrefix(out.Access, "dbo_") || !strings.HasPrefix(out.Refresh, "dbr_") || out.Scope != strings.Join(oauthScopes, " ") || out.Expires != 900 {
				t.Fatalf("bad token response %d %s", out.status, out.Error)
			}
		} else if out.status != 400 || out.Error != want || out.Access != "" || out.Refresh != "" {
			t.Fatalf("expected %s, got %d %s", want, out.status, out.Error)
		}
		return out
	}
	refresh := func(out result) url.Values {
		return url.Values{"client_id": {oauthClientID}, "grant_type": {"refresh_token"}, "refresh_token": {out.Refresh}}
	}
	access := func(bearer string, want bool) {
		t.Helper()
		a, err := store.AuthorizeDeveloper(ctx, bearer, "mcp")
		if (err == nil) != want || want && (!a.OAuth || a.Slug != uid || a.Client != "mcp") {
			t.Fatalf("expected access %v, error %v", want, err)
		}
	}

	expired := authorize()
	exec("UPDATE overline.developer_keys k SET created=created-70000,expires=expires-70000,oauth_access_expires=oauth_access_expires-70000 WHERE id=(SELECT key_id FROM overline.oauth_tickets WHERE token_hash=$1)", digest(expired.Get("code")))
	token(expired, "invalid_grant")
	expired = authorize()
	exec("UPDATE overline.oauth_tickets SET expires=0 WHERE token_hash=$1", digest(expired.Get("code")))
	token(expired, "invalid_grant")

	form := authorize()
	for k, v := range map[string]string{"client_id": "invalid_client", "redirect_uri": "invalid_grant", "resource": "invalid_target", "code_verifier": "invalid_grant"} {
		prior := form.Get(k)
		form.Set(k, opaque())
		token(form, v)
		form.Set(k, prior)
	}
	form.Del("redirect_uri")
	first := token(form, "")
	access(first.Access, true)
	access(first.Refresh, false)
	token(form, "invalid_grant")
	access(first.Access, false)
	token(refresh(first), "invalid_grant")

	first = token(authorize(), "")
	exec("UPDATE overline.developer_keys SET oauth_access_expires=0 WHERE token_hash=$1", digest(first.Access))
	access(first.Access, false)
	next := refresh(first)
	next.Set("resource", "https://unrelated.invalid")
	token(next, "invalid_target")
	next.Del("resource")
	next.Set("scope", "monitors:write")
	token(next, "invalid_scope")
	next.Del("scope")
	second := token(next, "")
	access(second.Access, true)
	token(next, "invalid_grant")
	access(second.Access, false)
	token(refresh(second), "invalid_grant")

	for _, useRefresh := range []bool{true, false} {
		key := token(authorize(), "")
		bearer := key.Access
		if useRefresh {
			bearer = key.Refresh
		}
		for range 2 {
			if request("/oauth/revoke", url.Values{"client_id": {oauthClientID}, "token": {bearer}}).status != 200 {
				t.Fatal("non-idempotent revocation")
			}
		}
		access(key.Access, false)
		token(refresh(key), "invalid_grant")
	}

	key := token(authorize(), "")
	exec("UPDATE overline.developer_keys SET revoked=$1 WHERE token_hash=$2", stamp, digest(key.Access))
	token(refresh(key), "invalid_grant")
	key = token(authorize(), "")
	ch := make(chan result, 2)
	for range 2 {
		go func() { ch <- request("/oauth/token", refresh(key)) }()
	}
	a, b := <-ch, <-ch
	if a.status != 200 {
		a, b = b, a
	}
	if a.status != 200 || b.Error != "invalid_grant" {
		t.Fatalf("refresh race %d %d %s", a.status, b.status, b.Error)
	}
	access(a.Access, false)
	token(refresh(a), "invalid_grant")

	key = token(authorize(), "")
	exec("DELETE FROM overline.app_members WHERE user_id=$1", uid)
	access(key.Access, false)
	token(refresh(key), "invalid_grant")
}
