package identity

import (
	"bytes"
	"context"
	"encoding/json"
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

// Two personal organizations, one shared project, and the database rules that
// keep membership honest. Only the fixture seeds rows with the admin role; all
// requests use the restricted application role.
func TestOrganizations(t *testing.T) {
	runtimeURL, adminURL := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL"), os.Getenv("TEST_ADMIN_URL")
	if runtimeURL == "" || adminURL == "" {
		t.Skip("requires local disposable PostgreSQL and TEST_ADMIN_URL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	open := func(conn string) *pgxpool.Pool {
		loc, err := url.Parse(conn)
		if err != nil || (loc.Hostname() != "localhost" && loc.Hostname() != "127.0.0.1" && loc.Hostname() != "::1") || !strings.HasPrefix(loc.Path, "/cockblock_go_test") {
			t.Fatal("expected local disposable database")
		}
		store, err := postgres.Open(ctx, conn, os.Getenv("OVERLINE_DATABASE_CA"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Close)
		return store.Pool()
	}
	pool, admin := open(runtimeURL), open(adminURL)
	prefix := "org-" + uuid.NewString()[:8]
	alice, bob, spare := prefix+"-alice", prefix+"-bob", prefix+"-spare"
	tokens := map[string]string{alice: opaque(), bob: opaque()}
	spareKey := "ovl_" + opaque()
	stamp := time.Now().UnixMilli()
	defer func() {
		cleanup, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		for _, sql := range []string{
			"DELETE FROM overline.app_users WHERE id LIKE $1||'-%'",
			"DELETE FROM overline.workspaces WHERE slug LIKE $1||'-%'",
		} {
			if _, err := admin.Exec(cleanup, sql, prefix); err != nil {
				t.Error(err)
			}
		}
		var left int
		if err := admin.QueryRow(cleanup, "SELECT count(*) FROM overline.organizations WHERE slug LIKE $1||'-%'", prefix).Scan(&left); err != nil || left != 0 {
			t.Error("organizations outlived their projects", left, err)
		}
	}()
	exec := func(sql string, args ...any) error {
		_, err := admin.Exec(ctx, sql, args...)
		return err
	}
	must := func(sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(why, sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err == nil {
			t.Fatal(why)
		}
	}
	// Seed exactly as the previous API does: workspace, then its single member.
	for uid, token := range tokens {
		must("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Organization fixture',$2)", uid, stamp)
		must("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,$1,$3)", uid, digest(opaque()), stamp)
		must("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", uid, stamp)
		must("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$2,$3)", digest(token), uid, stamp+sessionLife.Milliseconds())
	}
	must("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$2,'Spare',$3)", spare, digest(spareKey), stamp)

	app, err := New(pool, brand.Public, func(w http.ResponseWriter, r *http.Request, slug string) { w.WriteHeader(204) })
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, user, path string, body object, status int) object {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		req.Header.Set("Origin", brand.Public)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: tokens[user]})
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("%s %s returned %d expected %d: %s", method, path, result.Code, status, result.Body)
		}
		var parsed object
		_ = json.Unmarshal(result.Body.Bytes(), &parsed)
		return parsed
	}
	call := func(user, path string, body object, status int) object {
		t.Helper()
		if body == nil {
			return send("GET", user, path, nil, status)
		}
		return send("POST", user, path, body, status)
	}
	slugs := func(list any) []string {
		var out []string
		items, _ := list.([]any)
		for _, item := range items {
			out = append(out, item.(object)["slug"].(string)+":"+item.(object)["name"].(string))
		}
		return out
	}

	t.Run("personal organization keeps the legacy session", func(t *testing.T) {
		s := call(alice, "/app/auth/session", nil, 200)
		if s["workspace"].(object)["slug"] != alice || strings.Join(slugs(s["workspaces"]), ",") != alice+":"+alice {
			t.Fatal("legacy workspace fields changed", s)
		}
		org := s["organization"].(object)
		if org["slug"] != alice || org["role"] != "owner" || len(slugs(s["organizations"])) != 1 || strings.Join(slugs(s["projects"]), ",") != alice+":"+alice {
			t.Fatal("organization fields", s)
		}
	})

	t.Run("non-member is refused", func(t *testing.T) {
		call(bob, "/app/auth/workspace/select", object{"slug": alice}, 404)
		refused("project access before organization membership", "INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,$3)", bob, alice, stamp)
		if call(bob, "/app/api/workspace", nil, 200)["slug"] != bob {
			t.Fatal("wrong scope")
		}
	})

	t.Run("key claims only an unowned organization", func(t *testing.T) {
		call(bob, "/app/auth/workspace/link", object{"key": spareKey}, 200)
		call(alice, "/app/auth/workspace/link", object{"key": spareKey}, 409)
		org := call(bob, "/app/auth/session", nil, 200)["organization"].(object)
		if org["slug"] != spare || org["role"] != "owner" {
			t.Fatal("claim did not make an owner", org)
		}
		call(bob, "/app/auth/workspace/select", object{"slug": bob}, 200)
	})

	t.Run("member opens the shared project", func(t *testing.T) {
		must("INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES($1,$2,'member',$3)", alice, bob, stamp+1)
		must("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,$3)", bob, alice, stamp+1)
		call(bob, "/app/auth/workspace/select", object{"slug": alice}, 200)
		s := call(bob, "/app/auth/session", nil, 200)
		if s["organization"].(object)["slug"] != alice || s["organization"].(object)["role"] != "member" ||
			strings.Join(slugs(s["projects"]), ",") != alice+":"+alice || len(slugs(s["organizations"])) != 3 || len(slugs(s["workspaces"])) != 3 {
			t.Fatal("member session", s)
		}
		if call(bob, "/app/api/workspace", nil, 200)["slug"] != alice {
			t.Fatal("member scope")
		}
		// The owner still sees only their own organization.
		if s := call(alice, "/app/auth/session", nil, 200); len(slugs(s["organizations"])) != 1 {
			t.Fatal("membership leaked to owner list")
		}
	})

	t.Run("last owner stays", func(t *testing.T) {
		refused("demoted the last owner", "UPDATE overline.organization_members SET role='admin' WHERE organization=$1 AND user_id=$1", alice)
		refused("removed the last owner", "DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$1", alice)
		must("UPDATE overline.organization_members SET role='owner' WHERE organization=$1 AND user_id=$2", alice, bob)
		must("UPDATE overline.organization_members SET role='admin' WHERE organization=$1 AND user_id=$1", alice)
		refused("removed the new last owner", "DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$2", alice, bob)
		must("UPDATE overline.organization_members SET role='owner' WHERE organization=$1 AND user_id=$1", alice)
		must("UPDATE overline.organization_members SET role='member' WHERE organization=$1 AND user_id=$2", alice, bob)
	})

	var bobKey string
	t.Run("keys belong to their issuer", func(t *testing.T) {
		issue := func(user string) string {
			t.Helper()
			key := call(user, "/app/api/developers", object{"name": user, "scopes": []string{"monitors:read"}, "expiresInDays": 1}, 201)
			return key["key"].(object)["id"].(string)
		}
		call(alice, "/app/auth/workspace/select", object{"slug": alice}, 200)
		aliceKey := issue(alice)
		bobKey = issue(bob)
		listed := func(user string) []string {
			var ids []string
			for _, k := range call(user, "/app/api/developers", nil, 200)["keys"].([]any) {
				ids = append(ids, k.(object)["id"].(string))
			}
			return ids
		}
		if got := listed(bob); len(got) != 1 || got[0] != bobKey {
			t.Fatal("member saw a teammate's key", got)
		}
		if got := listed(alice); len(got) != 1 || got[0] != aliceKey {
			t.Fatal("owner saw a teammate's key", got)
		}
		send("DELETE", bob, "/app/api/developers/"+aliceKey, nil, 404)
		var revoked bool
		if err := admin.QueryRow(ctx, "SELECT revoked IS NOT NULL FROM overline.developer_keys WHERE workspace=$1 AND id=$2", alice, aliceKey).Scan(&revoked); err != nil || revoked {
			t.Fatal("teammate revoked a key", err)
		}
	})

	t.Run("admin overview lists each project once", func(t *testing.T) {
		var sql string
		for _, q := range overviewQueries {
			if q.field == "workspaces" {
				sql = q.sql
			}
		}
		rows, err := admin.Query(ctx, "SELECT slug,handle,members FROM ("+sql+") w WHERE slug=$1", alice)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var seen int
		for rows.Next() {
			var slug, handle string
			var members int
			if err := rows.Scan(&slug, &handle, &members); err != nil || handle != alice || members != 2 {
				t.Fatal("overview row", handle, members, err)
			}
			seen++
		}
		if seen != 1 {
			t.Fatal("project listed", seen, "times")
		}
	})

	t.Run("leaving the organization removes project access", func(t *testing.T) {
		must("DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$2", alice, bob)
		call(bob, "/app/api/workspace", nil, 401)
		if s := call(bob, "/app/auth/session", nil, 200); s["user"] != nil {
			t.Fatal("session survived organization removal", s)
		}
		var access, keys, sessions, projects int
		if err := admin.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM overline.app_members WHERE user_id=$1 AND workspace=$2),
   (SELECT count(*) FROM overline.developer_keys WHERE issuer=$1 AND workspace=$2),
   (SELECT count(*) FROM overline.app_sessions WHERE user_id=$1),
   (SELECT count(*) FROM overline.workspaces WHERE slug=$2)`, bob, alice).Scan(&access, &keys, &sessions, &projects); err != nil {
			t.Fatal(err)
		}
		if access != 0 || keys != 0 || sessions != 0 || projects != 1 {
			t.Fatal("leaving kept access or removed the project", access, keys, sessions, projects)
		}
		// Bob's own organizations are untouched.
		var own int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.app_members WHERE user_id=$1", bob).Scan(&own); err != nil || own != 2 {
			t.Fatal("left other organizations", own, err)
		}
	})

	t.Run("deleting the only owner account still cascades", func(t *testing.T) {
		must("DELETE FROM overline.app_users WHERE id=$1", bob)
		var owners int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.organization_members WHERE organization IN ($1,$2)", bob, spare).Scan(&owners); err != nil || owners != 0 {
			t.Fatal("owner rows outlived the account", owners, err)
		}
	})
}
