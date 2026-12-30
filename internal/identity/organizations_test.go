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
	alice, bob, carol, spare := prefix+"-alice", prefix+"-bob", prefix+"-carol", prefix+"-spare"
	tokens := map[string]string{alice: opaque(), bob: opaque(), carol: opaque()}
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
	// project, when set, is the X-Downbad-Workspace assertion a dashboard tab sends.
	var project string
	send := func(method, user, path string, body object, status int) object {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		req.Header.Set("Origin", brand.Public)
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-overline-session", Value: tokens[user]})
		}
		if project != "" {
			req.Header.Set("X-Downbad-Workspace", project)
		}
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
	names := func(list any) []string {
		var out []string
		items, _ := list.([]any)
		for _, item := range items {
			out = append(out, item.(string))
		}
		return out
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
		// Additive fields let a dashboard group projects and recognize its own row.
		if s["user"].(object)["handle"] != alice || s["workspaces"].([]any)[0].(object)["organization"] != alice {
			t.Fatal("handle or project organization missing", s)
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

	t.Run("invitations", func(t *testing.T) {
		const invites = "/app/api/organization/invitations"
		member := object{"email": " Carol@Example.invalid ", "role": "member", "projects": []string{alice}}
		project = alice
		call(bob, invites, member, 403)
		project = ""
		call(alice, invites, member, 403)
		project = alice
		call(alice, invites, object{"email": "x@example.invalid", "role": "member", "projects": []string{bob}}, 400)
		call(alice, invites, object{"email": "x@example.invalid", "role": "owner", "projects": []string{alice}}, 400)
		created := call(alice, invites, member, 201)
		link := created["link"].(string)
		token := link[strings.Index(link, "#invite=")+8:]
		view := created["invitation"].(object)
		if !strings.HasPrefix(link, brand.Public+"/app#invite=") || view["email"] != "carol@example.invalid" || view["delivery"] != "unavailable" || view["state"] != "pending" {
			t.Fatal("created invitation", created)
		}
		var stored int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.organization_invitations WHERE link_hash=$1 AND id=$2", digest(token), view["id"]).Scan(&stored); err != nil || stored != 1 {
			t.Fatal("link digest not stored", err)
		}
		call(alice, invites, member, 409)

		preview := func(token string, status int) object {
			t.Helper()
			return send("POST", "", "/app/api/invitation", object{"action": "preview", "token": token}, status)
		}
		accept := func(user, token string, status int) object {
			t.Helper()
			return send("POST", user, "/app/api/invitation", object{"action": "accept", "token": token}, status)
		}
		if p := preview(token, 200); p["organization"] != alice || p["role"] != "member" || strings.Join(names(p["projects"]), ",") != alice {
			t.Fatal("preview", p)
		}
		accept("", token, 401)

		id := view["id"].(string)
		call(alice, invites+"/"+id+"/resend", object{}, 429)
		must("UPDATE overline.organization_invitations SET sent=sent-60000 WHERE id=$1", id)
		resent := call(alice, invites+"/"+id+"/resend", object{}, 200)["link"].(string)
		fresh := resent[strings.Index(resent, "#invite=")+8:]
		preview(token, 400)
		accept(carol, token, 400)

		joined := accept(carol, fresh, 200)
		if joined["organization"].(object)["slug"] != alice || joined["organization"].(object)["role"] != "member" || strings.Join(slugs(joined["projects"]), ",") != alice+":"+alice {
			t.Fatal("accepted", joined)
		}
		accept(carol, fresh, 400)
		call(carol, "/app/auth/workspace/select", object{"slug": alice}, 200)
		project = alice
		if org := call(carol, "/app/api/organization", nil, 200); org["role"] != "member" || org["invitations"] != nil || len(org["members"].([]any)) != 3 {
			t.Fatal("member view", org)
		}
		call(carol, invites, object{"email": "y@example.invalid", "role": "member", "projects": []string{alice}}, 403)

		// Someone already in the organization cannot use up an invitation.
		other := call(alice, invites, object{"email": "bob@example.invalid", "role": "admin"}, 201)
		otherToken := other["link"].(string)[strings.Index(other["link"].(string), "#invite=")+8:]
		accept(bob, otherToken, 409)
		preview(otherToken, 200)
		otherID := other["invitation"].(object)["id"].(string)
		send("DELETE", alice, invites+"/"+otherID, nil, 204)
		send("DELETE", alice, invites+"/"+otherID, nil, 404)
		preview(otherToken, 400)

		// The emailed link is a second, independent proof; an expired invitation
		// accepts neither and no longer blocks a new one for that address.
		emailed := call(alice, invites, object{"email": "dave@example.invalid", "role": "member", "projects": []string{alice}}, 201)
		emailedID, emailToken := emailed["invitation"].(object)["id"].(string), opaque()
		must("UPDATE overline.organization_invitations SET email_hash=$2 WHERE id=$1", emailedID, digest(emailToken))
		preview(emailToken, 200)
		must("UPDATE overline.organization_invitations SET expires=sent+1 WHERE id=$1", emailedID)
		preview(emailToken, 400)
		again := call(alice, invites, object{"email": "dave@example.invalid", "role": "member", "projects": []string{alice}}, 201)["link"].(string)
		againToken := again[strings.Index(again, "#invite=")+8:]
		// An invitation stops working once its inviter is no longer an owner or admin.
		must("UPDATE overline.organization_members SET role='owner' WHERE organization=$1 AND user_id=$2", alice, bob)
		must("UPDATE overline.organization_members SET role='member' WHERE organization=$1 AND user_id=$1", alice)
		preview(againToken, 400)
		must("UPDATE overline.organization_members SET role='owner' WHERE organization=$1 AND user_id=$1", alice)
		must("UPDATE overline.organization_members SET role='member' WHERE organization=$1 AND user_id=$2", alice, bob)
		preview(againToken, 200)
		listed := call(alice, "/app/api/organization", nil, 200)["invitations"].([]any)
		states := map[string]int{}
		for _, i := range listed {
			states[i.(object)["state"].(string)]++
		}
		if states["accepted"] != 1 || states["revoked"] != 2 || states["pending"] != 1 {
			t.Fatal("invitation history", states)
		}
		project = ""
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
			if err := rows.Scan(&slug, &handle, &members); err != nil || handle != alice || members != 3 {
				t.Fatal("overview row", handle, members, err)
			}
			seen++
		}
		if seen != 1 {
			t.Fatal("project listed", seen, "times")
		}
	})

	t.Run("removal and roles", func(t *testing.T) {
		members := "/app/api/organization/members/"
		extra := prefix + "-extra"
		must("INSERT INTO overline.workspaces(slug,token_hash,name,created,organization) VALUES($1,$2,'Extra',$3,$4)", extra, digest(opaque()), stamp, alice)
		must("INSERT INTO overline.email_recipients(workspace,id,email,created) VALUES($1,'rc','team@example.invalid',0)", alice)
		project = alice
		send("DELETE", carol, members+bob, object{"role": "member"}, 403)
		send("DELETE", alice, members+bob, object{"role": "admin"}, 409)
		send("DELETE", alice, members+"nobody-here", object{"role": "member"}, 404)
		send("PATCH", alice, members+carol, object{"role": "member", "to": "member"}, 400)
		if r := send("PATCH", alice, members+carol, object{"role": "member", "to": "admin"}, 200); r["role"] != "admin" {
			t.Fatal("promotion", r)
		}
		var access int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM overline.app_members WHERE user_id=$1 AND workspace IN ($2,$3)", carol, alice, extra).Scan(&access); err != nil || access != 2 {
			t.Fatal("admin did not get every project", access, err)
		}
		send("PATCH", carol, members+bob, object{"role": "member", "to": "admin"}, 403)
		send("DELETE", carol, members+alice, object{"role": "owner"}, 403)
		send("DELETE", alice, members+alice, object{"role": "owner"}, 409)
		send("PATCH", alice, members+alice, object{"role": "owner", "to": "member"}, 409)

		// Carol has a live session and a key in the organization's project.
		call(carol, "/app/api/developers", object{"name": "carol", "scopes": []string{"monitors:read"}, "expiresInDays": 1}, 201)
		send("DELETE", alice, members+carol, object{"role": "admin"}, 204)
		call(carol, "/app/api/workspace", nil, 401)
		var projects, keys, kept, sessions, own, recipients int
		if err := admin.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM overline.app_members m JOIN overline.workspaces w ON w.slug=m.workspace WHERE m.user_id=$1 AND w.organization=$2),
   (SELECT count(*) FROM overline.developer_keys WHERE issuer=$1 AND revoked IS NULL),
   (SELECT count(*) FROM overline.developer_keys k JOIN overline.developer_audit a ON a.workspace=k.workspace AND a.key_id=k.id WHERE k.issuer=$1),
   (SELECT count(*) FROM overline.app_sessions WHERE user_id=$1),
   (SELECT count(*) FROM overline.app_members WHERE user_id=$1 AND workspace=$1),
   (SELECT count(*) FROM overline.email_recipients WHERE workspace=$2)`, carol, alice).Scan(&projects, &keys, &kept, &sessions, &own, &recipients); err != nil {
			t.Fatal(err)
		}
		// The key is revoked, not deleted, so the project's key audit stays.
		if projects != 0 || keys != 0 || kept == 0 || sessions != 0 || own != 1 || recipients != 1 {
			t.Fatal("removal", projects, keys, kept, sessions, own, recipients)
		}
		send("DELETE", alice, members+carol, object{"role": "admin"}, 404)
		project = ""
	})

	t.Run("member projects and history", func(t *testing.T) {
		path := "/app/api/organization/members/" + bob + "/projects"
		extra := prefix + "-extra"
		project = alice
		send("PATCH", bob, path, object{"role": "member", "projects": []string{extra}}, 403)
		send("PATCH", alice, "/app/api/organization/members/"+alice+"/projects", object{"role": "member", "projects": []string{extra}}, 409)
		send("PATCH", alice, path, object{"role": "member", "projects": []string{bob}}, 400)
		send("PATCH", alice, path, object{"role": "member", "projects": []string{}}, 400)
		if r := send("PATCH", alice, path, object{"role": "member", "projects": []string{extra}}, 200); strings.Join(names(r["projects"]), ",") != extra {
			t.Fatal("projects", r)
		}
		var kept, sessions int
		if err := admin.QueryRow(ctx, `SELECT (SELECT string_agg(workspace,',') FROM overline.app_members m JOIN overline.workspaces w ON w.slug=m.workspace WHERE m.user_id=$1 AND w.organization=$2) IS NOT DISTINCT FROM $3,
   (SELECT count(*) FROM overline.app_sessions WHERE user_id=$1 AND workspace=$2)`, bob, alice, extra).Scan(new(bool), &sessions); err != nil || sessions != 0 {
			t.Fatal("removed project kept a session", sessions, err)
		}
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM overline.app_members WHERE user_id=$1 AND workspace=$2`, bob, extra).Scan(&kept); err != nil || kept != 1 {
			t.Fatal("chosen project missing", kept, err)
		}
		// Bob's session was in the project he lost, so it ended with his access.
		call(bob, "/app/api/workspace", nil, 401)
		send("PATCH", alice, path, object{"role": "member", "projects": []string{alice, extra}}, 200)
		must("INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires) VALUES($1,$2,$3,$4)", digest(tokens[bob]), bob, alice, stamp+sessionLife.Milliseconds())

		// A member sees teammates but not their project lists or the history.
		view := call(bob, "/app/api/organization", nil, 200)
		if view["audit"] != nil || view["invitations"] != nil {
			t.Fatal("member saw owner detail", view)
		}
		for _, m := range view["members"].([]any) {
			if m.(object)["projects"] != nil {
				t.Fatal("member saw project lists", m)
			}
		}
		view = call(alice, "/app/api/organization", nil, 200)
		for _, m := range view["members"].([]any) {
			if m.(object)["handle"] == bob && strings.Join(names(m.(object)["projects"]), ",") != strings.Join([]string{alice, extra}, ",") {
				t.Fatal("owner did not see member projects", m)
			}
		}
		seen := map[string]bool{}
		for _, raw := range view["audit"].([]any) {
			entry := raw.(object)
			if actor, _ := entry["actor"].(object); actor == nil || actor["handle"] != alice && actor["handle"] != carol && actor["handle"] != bob {
				t.Fatal("audit actor", entry)
			}
			target, _ := entry["target"].(object)
			switch entry["action"] {
			case "invite", "accept", "resend", "revoke":
				if target == nil || target["email"] == nil {
					t.Fatal("invitation without its address", entry)
				}
			case "remove":
				if target == nil || target["handle"] != carol || entry["detail"] != "admin" {
					t.Fatal("removal entry", entry)
				}
			}
			if b, _ := json.Marshal(entry); strings.Contains(string(b), "invite=") {
				t.Fatal("audit kept a link", entry)
			}
			seen[entry["action"].(string)] = true
		}
		for _, action := range []string{"invite", "accept", "revoke", "role", "remove", "projects"} {
			if !seen[action] {
				t.Fatal("audit missed", action, seen)
			}
		}
		if _, err := pool.Exec(ctx, "DELETE FROM overline.organization_audit WHERE organization=$1", alice); err == nil {
			t.Fatal("runtime role deleted history")
		}
		if _, err := pool.Exec(ctx, "UPDATE overline.organization_audit SET detail='' WHERE organization=$1", alice); err == nil {
			t.Fatal("runtime role rewrote history")
		}
		project = ""
	})

	t.Run("leaving the organization removes project access", func(t *testing.T) {
		project = alice
		send("DELETE", bob, "/app/api/organization/members/"+bob, object{"role": "member"}, 204)
		project = ""
		call(bob, "/app/api/workspace", nil, 401)
		if s := call(bob, "/app/auth/session", nil, 200); s["user"] != nil {
			t.Fatal("session survived organization removal", s)
		}
		var access, keys, sessions, projects int
		if err := admin.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM overline.app_members WHERE user_id=$1 AND workspace=$2),
   (SELECT count(*) FROM overline.developer_keys WHERE issuer=$1 AND workspace=$2 AND revoked IS NULL),
   (SELECT count(*) FROM overline.app_sessions WHERE user_id=$1),
   (SELECT count(*) FROM overline.workspaces WHERE slug=$2)`, bob, alice).Scan(&access, &keys, &sessions, &projects); err != nil {
			t.Fatal(err)
		}
		if access != 0 || keys != 0 || sessions != 0 || projects != 1 {
			t.Fatal("leaving kept access or removed the project", access, keys, sessions, projects)
		}
		project = alice
		var left bool
		for _, raw := range call(alice, "/app/api/organization", nil, 200)["audit"].([]any) {
			entry := raw.(object)
			left = left || entry["action"] == "leave" && entry["actor"].(object)["handle"] == bob
		}
		project = ""
		if !left {
			t.Fatal("leaving was not recorded")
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
