package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

var memberChanged = fail(409, "This member changed. Reload before continuing.")
var lastOwner = fail(409, "Make someone else an owner first.")

// Remove a member or change a role. The request names the person by handle and
// repeats the role the screen showed, so a stale screen never acts on someone
// whose standing changed. Anyone may leave; owners remove anyone and change
// roles; admins remove members. Removing someone deletes their organization
// membership, and the database (migration 039) removes their project access
// with its sessions, API keys, assistant grants, device requests and GitHub
// connections in this organization's projects, in the same transaction.
// Monitors, servers, alerts and history stay with the project.
func (h *handler) member(w http.ResponseWriter, r *http.Request, handle, slug, user string) error {
	if !handlePattern.MatchString(handle) || (r.Method != "DELETE" && r.Method != "PATCH") {
		return missing
	}
	data, err := requestBody(r, 256)
	if err != nil {
		return err
	}
	var input struct {
		Role string `json:"role"`
		To   string `json:"to"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	valid := func(role string) bool { return role == "owner" || role == "admin" || role == "member" }
	if decoder.Decode(&input) != nil || !valid(input.Role) || (r.Method == "DELETE") != (input.To == "") || (input.To != "" && (!valid(input.To) || input.To == input.Role)) {
		return fail(400, "Send the member's current role and, to change it, the new role.")
	}
	ctx := r.Context()
	var body object
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		org, actor, err := organizationRole(ctx, tx, slug, user, true)
		if err != nil {
			return err
		}
		var target, role string
		var owners int
		err = tx.QueryRow(ctx, `SELECT m.user_id,m.role,(SELECT count(*) FROM overline.organization_members o WHERE o.organization=m.organization AND o.role='owner')
   FROM overline.organization_members m JOIN overline.app_users u ON u.id=m.user_id
   WHERE m.organization=$1 AND u.handle=$2 FOR UPDATE OF m`, org, handle).Scan(&target, &role, &owners)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if role != input.Role {
			return memberChanged
		}
		switch {
		case input.To == "" && target != user && actor != "owner" && !(actor == "admin" && role == "member"):
			return fail(403, "Only owners remove admins and owners; admins remove members.")
		case input.To != "" && actor != "owner":
			return fail(403, "Only owners change roles.")
		case role == "owner" && owners == 1:
			return lastOwner
		}
		now := time.Now().UnixMilli()
		if input.To == "" {
			if _, err = tx.Exec(ctx, `DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$2`, org, target); err != nil {
				return ownerKept(err)
			}
			action := "remove"
			if target == user {
				action = "leave"
			}
			return recordOrganization(ctx, tx, org, user, action, target, role, now)
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.organization_members SET role=$3 WHERE organization=$1 AND user_id=$2`, org, target, input.To); err != nil {
			return ownerKept(err)
		}
		if err = recordOrganization(ctx, tx, org, user, "role", target, role+" → "+input.To, now); err != nil {
			return err
		}
		// Owners and admins open every project. A demoted admin keeps the
		// projects they already had; access is removed only by removal.
		if input.To != "member" {
			if err = grantAllProjects(ctx, tx, org, target); err != nil {
				return err
			}
		}
		body = object{"handle": handle, "role": input.To}
		return nil
	})
	if err != nil {
		return err
	}
	if body == nil {
		apihttp.DashboardJSON(w, 204, nil)
		return nil
	}
	apihttp.DashboardJSON(w, 200, body)
	return nil
}

// Replace the projects a member opens. Owners and admins open every project,
// so only a member's list can change. Taking a project away removes the
// person's access to it with their sessions, API keys, assistant grants,
// device requests and GitHub connections there; its monitors and history stay.
// The request repeats the role the screen showed, like removal.
func (h *handler) memberProjects(w http.ResponseWriter, r *http.Request, handle, slug, user string) error {
	if !handlePattern.MatchString(handle) || r.Method != "PATCH" {
		return missing
	}
	data, err := requestBody(r, 2048)
	if err != nil {
		return err
	}
	var input struct {
		Role     string   `json:"role"`
		Projects []string `json:"projects"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.Role != "member" || len(input.Projects) == 0 || len(input.Projects) > 20 {
		return fail(400, "Choose 1–20 projects for a member.")
	}
	for i, p := range input.Projects {
		if !workspaceSlug.MatchString(p) || slices.Contains(input.Projects[:i], p) {
			return fail(400, "Choose each project once.")
		}
	}
	ctx := r.Context()
	var body object
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		org, actor, err := organizationRole(ctx, tx, slug, user, true)
		if err != nil {
			return err
		}
		if actor != "owner" && actor != "admin" {
			return fail(403, "Only owners and admins choose a member's projects.")
		}
		var target, role string
		err = tx.QueryRow(ctx, `SELECT m.user_id,m.role FROM overline.organization_members m JOIN overline.app_users u ON u.id=m.user_id
   WHERE m.organization=$1 AND u.handle=$2 FOR UPDATE OF m`, org, handle).Scan(&target, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if role != input.Role {
			return memberChanged
		}
		var found int
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM overline.workspaces WHERE organization=$1 AND slug=ANY($2)`, org, input.Projects).Scan(&found); err != nil {
			return err
		}
		if found != len(input.Projects) {
			return fail(400, "Choose projects in this organization.")
		}
		now := time.Now().UnixMilli()
		if _, err = tx.Exec(ctx, `DELETE FROM overline.app_members a USING overline.workspaces w
   WHERE a.workspace=w.slug AND w.organization=$1 AND a.user_id=$2 AND NOT a.workspace=ANY($3)`, org, target, input.Projects); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined) SELECT $1,p,$3 FROM unnest($2::text[]) AS p
   ON CONFLICT DO NOTHING`, target, input.Projects, now); err != nil {
			return err
		}
		chosen := slices.Sorted(slices.Values(input.Projects))
		if err = recordOrganization(ctx, tx, org, user, "projects", target, strings.Join(chosen, ", "), now); err != nil {
			return err
		}
		body = object{"handle": handle, "role": role, "projects": chosen}
		return nil
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, body)
	return nil
}

// Append to the organization's history in the same transaction as the change.
// Targets are user or invitation IDs; details are roles or project slugs.
func recordOrganization(ctx context.Context, tx pgx.Tx, org, actor, action, target, detail string, now int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO overline.organization_audit(id,organization,actor,action,target,detail,created)
 VALUES($1,$2,$3,$4,$5,left($6,512),$7)`, uuid.NewString(), org, actor, action, target, detail, now)
	return err
}

// The last 100 changes in 90 days, with people's current names. A removed
// account shows no name; an invitation shows the address it was sent to.
func organizationAudit(ctx context.Context, tx pgx.Tx, org string) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT a.id::text AS id,a.action,a.detail,a.created,
 CASE WHEN au.id IS NULL THEN NULL ELSE jsonb_build_object('name',au.name,'handle',au.handle) END AS actor,
 CASE WHEN i.id IS NOT NULL THEN jsonb_build_object('email',i.email)
   WHEN tu.id IS NOT NULL THEN jsonb_build_object('name',tu.name,'handle',tu.handle) END AS target
 FROM overline.organization_audit a
 LEFT JOIN overline.app_users au ON au.id=a.actor
 LEFT JOIN overline.organization_invitations i ON a.action IN ('invite','resend','revoke','accept') AND i.organization=a.organization AND i.id::text=a.target
 LEFT JOIN overline.app_users tu ON a.action IN ('remove','leave','role','projects') AND tu.id=a.target
 WHERE a.organization=$1 AND a.created>(extract(epoch from now())*1000)::bigint-7776000000
 ORDER BY a.created DESC,a.id LIMIT 100`, org)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToMap)
}

func grantAllProjects(ctx context.Context, tx pgx.Tx, org, user string) error {
	_, err := tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined)
 SELECT $2,w.slug,$3 FROM overline.workspaces w WHERE w.organization=$1 ON CONFLICT DO NOTHING`, org, user, time.Now().UnixMilli())
	return err
}

// The database refuses to leave an organization without an owner even if two
// requests race past the check above.
func ownerKept(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23514" && strings.Contains(pg.Message, "must keep an owner") {
		return lastOwner
	}
	return err
}
