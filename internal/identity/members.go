package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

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
		if input.To == "" {
			_, err = tx.Exec(ctx, `DELETE FROM overline.organization_members WHERE organization=$1 AND user_id=$2`, org, target)
			return ownerKept(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.organization_members SET role=$3 WHERE organization=$1 AND user_id=$2`, org, target, input.To); err != nil {
			return ownerKept(err)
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
