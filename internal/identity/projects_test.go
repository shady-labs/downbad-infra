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

// Projects inside one workspace (organization), new workspaces and their
// limits. Only the fixture seeds rows with the admin role.
func TestWorkspaceProjects(t *testing.T) {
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
	prefix := "prj-" + uuid.NewString()[:8]
	alice, bob, carol, dave := prefix+"-alice", prefix+"-bob", prefix+"-carol", prefix+"-dave"
	tokens := map[string]string{alice: opaque(), bob: opaque(), carol: opaque(), dave: opaque()}
	stamp := time.Now().UnixMilli()
	defer func() {
		cleanup, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		// Created projects have random slugs: find them through their people.
		for _, sql := range []string{
			`DELETE FROM overline.workspaces WHERE organization IN (SELECT organization FROM overline.organization_members WHERE user_id LIKE $1||'-%')`,
			"DELETE FROM overline.app_users WHERE id LIKE $1||'-%'",
		} {
			if _, err := admin.Exec(cleanup, sql, prefix); err != nil {
				t.Error(err)
			}
		}
	}()
	must := func(sql string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for uid, token := range tokens {
		must("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Project fixture',$2)", uid, stamp)
		must("INSERT INTO overline.workspaces(slug,token_hash,name,created,self_serve) VALUES($1,$2,$1,$3,true)", uid, digest(opaque()), stamp)
		must("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,$2)", uid, stamp)
		must("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$2,$3)", digest(token), uid, stamp+sessionLife.Milliseconds())
	}
	// Bob is an admin and Carol a member of Alice's workspace, both working in it.
	must("INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES($1,$2,'admin',$3),($1,$4,'member',$3)", alice, bob, stamp+1, carol)
	must("INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$3,$4),($2,$3,$4)", bob, carol, alice, stamp+1)
	must("UPDATE overline.app_sessions SET workspace=$1 WHERE user_id IN ($2,$3)", alice, bob, carol)

	app, err := New(pool, brand.Public, func(w http.ResponseWriter, r *http.Request, slug string) { w.WriteHeader(204) })
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, user, project, path string, body any, status int) object {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		req.Header.Set("Origin", brand.Public)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: tokens[user]})
		if project != "" {
			req.Header.Set("X-Downbad-Workspace", project)
		}
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code != status {
			t.Fatalf("%s %s as %s returned %d expected %d: %s", method, path, user, result.Code, status, result.Body)
		}
		var parsed object
		_ = json.Unmarshal(result.Body.Bytes(), &parsed)
		return parsed
	}
	session := func(user string) object { return send("GET", user, "", "/app/auth/session", nil, 200) }
	count := func(list any) int { items, _ := list.([]any); return len(items) }

	var billing string
	t.Run("owners and admins create projects for every owner and admin", func(t *testing.T) {
		send("POST", carol, alice, "/app/api/organization/projects", object{"name": "Billing"}, 403)
		send("POST", bob, "", "/app/api/organization/projects", object{"name": "Billing"}, 403)
		send("POST", bob, alice, "/app/api/organization/projects", object{"name": ""}, 400)
		send("POST", bob, alice, "/app/api/organization/projects", object{"name": strings.Repeat("x", 61)}, 400)
		send("POST", bob, alice, "/app/api/organization/projects", object{"name": "Billing", "extra": "x"}, 400)
		created := send("POST", bob, alice, "/app/api/organization/projects", object{"name": "  Billing  "}, 201)
		billing, _ = created["slug"].(string)
		if created["name"] != "Billing" || !workspaceSlug.MatchString(billing) {
			t.Fatal("created project", created)
		}
		send("POST", alice, "", "/app/auth/workspace/select", object{"slug": billing}, 200)
		send("POST", bob, "", "/app/auth/workspace/select", object{"slug": billing}, 200)
		send("POST", carol, "", "/app/auth/workspace/select", object{"slug": billing}, 404)
		if s := session(alice); s["organization"].(object)["slug"] != alice || count(s["projects"]) != 2 {
			t.Fatal("owner session", s)
		}
		var selfServe bool
		if err := admin.QueryRow(ctx, "SELECT self_serve FROM overline.workspaces WHERE slug=$1 AND organization=$2", billing, alice).Scan(&selfServe); err != nil || !selfServe {
			t.Fatal("new project kept neither workspace nor plan", err)
		}
		// Later owners and admins still get it through the existing rule.
		send("POST", alice, billing, "/app/api/organization/projects", object{"name": "Web"}, 201)
	})

	t.Run("renames stay inside the workspace and keep history", func(t *testing.T) {
		send("PATCH", carol, alice, "/app/api/organization/projects/"+billing, object{"name": "Payments"}, 403)
		send("PATCH", bob, billing, "/app/api/organization/projects/"+dave, object{"name": "Taken"}, 404)
		if r := send("PATCH", bob, billing, "/app/api/organization/projects/"+billing, object{"name": "Payments"}, 200); r["name"] != "Payments" {
			t.Fatal("project rename", r)
		}
		send("PATCH", bob, billing, "/app/api/organization", object{"name": "Acme"}, 403)
		send("PATCH", alice, billing, "/app/api/organization", object{"name": "Acme"}, 200)
		if s := session(bob); s["organization"].(object)["name"] != "Acme" || s["workspace"].(object)["name"] != "Payments" {
			t.Fatal("renamed session", s)
		}
		view := send("GET", alice, "", "/app/api/organization", nil, 200)
		var actions []string
		for _, e := range view["audit"].([]any) {
			actions = append(actions, e.(object)["action"].(string)+":"+e.(object)["detail"].(string))
		}
		joined := strings.Join(actions, "|")
		for _, want := range []string{"project:created Billing", "project:renamed Billing to Payments", "rename:" + alice + " → Acme"} {
			if !strings.Contains(joined, want) {
				t.Fatal("history missing", want, joined)
			}
		}
	})

	t.Run("a workspace holds at most ten projects", func(t *testing.T) {
		for i := 0; i < 7; i++ {
			must("INSERT INTO overline.workspaces(slug,token_hash,name,created,organization) VALUES($1,$2,'Filler',$3,$4)", prefix+"-fill"+string(rune('a'+i)), digest(opaque()), stamp, alice)
		}
		send("POST", alice, billing, "/app/api/organization/projects", object{"name": "One more"}, 409)
	})

	t.Run("a person owns at most five workspaces and still joins others", func(t *testing.T) {
		send("POST", dave, "", "/app/api/organizations", object{"name": "Side"}, 403)
		var first string
		for i := 0; i < 4; i++ {
			r := send("POST", dave, dave, "/app/api/organizations", object{"name": "Side project"}, 201)
			org := r["organization"].(object)
			if org["role"] != "owner" || org["name"] != "Side project" || r["project"].(object)["slug"] != org["slug"] {
				t.Fatal("new workspace", r)
			}
			if first == "" {
				first = org["slug"].(string)
			}
		}
		send("POST", dave, dave, "/app/api/organizations", object{"name": "Sixth"}, 409)
		send("POST", dave, "", "/app/auth/workspace/select", object{"slug": first}, 200)
		s := session(dave)
		if s["organization"].(object)["name"] != "Side project" || s["organization"].(object)["role"] != "owner" || count(s["organizations"]) != 5 {
			t.Fatal("switched into the new workspace", s)
		}
		// Invitations still work past the limit: membership is not ownership.
		must("INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES($1,$2,'member',$3)", alice, dave, stamp+2)
		if s := session(dave); count(s["organizations"]) != 6 {
			t.Fatal("joined a sixth workspace", s)
		}
		req := httptest.NewRequestWithContext(ctx, "POST", "/app/api/organizations", strings.NewReader(`{"name":"Bearer"}`))
		req.Header.Set("Authorization", "Bearer "+tokens[dave])
		result := httptest.NewRecorder()
		app.ServeHTTP(result, req)
		if result.Code == 201 {
			t.Fatal("a bearer token created a workspace")
		}
	})
}
