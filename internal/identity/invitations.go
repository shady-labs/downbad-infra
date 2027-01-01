package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/brand"
	"github.com/shady-labs/cockblock-api/internal/emaildelivery"
)

const (
	organizationPath   = "/app/api/organization"
	invitationPath     = "/app/api/invitation"
	invitationLife     = 7 * 24 * time.Hour
	pendingInvitations = 25
	dailyInvitations   = 50
)

var invitationGone = fail(400, "This invitation is invalid or no longer available.")

// The organization of the current project: members for everyone in it,
// invitations for owners and admins. Session only; writes must name the
// project the tab was opened in.
func (h *handler) organization(w http.ResponseWriter, r *http.Request, path, slug, user string) error {
	if len(r.Header.Values("Authorization")) > 0 {
		return signedOut
	}
	ctx := r.Context()
	if path == organizationPath && r.Method == "GET" {
		var body object
		err := pgx.BeginTxFunc(ctx, h.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			org, role, err := organizationRole(ctx, tx, slug, user, false)
			if err != nil {
				return err
			}
			body, err = organizationView(ctx, tx, org, role, user)
			return err
		})
		if err != nil {
			return err
		}
		apihttp.DashboardJSON(w, 200, body)
		return nil
	}
	if expected := r.Header.Values("X-Downbad-Workspace"); len(expected) != 1 || expected[0] != slug {
		return fail(403, "Reload the workspace before changing the organization.")
	}
	if path == organizationPath || path == organizationPath+"/projects" || strings.HasPrefix(path, organizationPath+"/projects/") {
		return h.organizationProjects(w, r, path, slug, user)
	}
	if handle, ok := strings.CutPrefix(path, organizationPath+"/members/"); ok {
		if handle, ok := strings.CutSuffix(handle, "/projects"); ok {
			return h.memberProjects(w, r, handle, slug, user)
		}
		return h.member(w, r, handle, slug, user)
	}
	rest, ok := strings.CutPrefix(path, organizationPath+"/invitations")
	if !ok {
		return missing
	}
	var id, action string
	switch {
	case rest == "" && r.Method == "POST":
		action = "invite"
	case r.Method == "DELETE" && uuid.Validate(strings.TrimPrefix(rest, "/")) == nil && strings.HasPrefix(rest, "/"):
		id, action = rest[1:], "revoke"
	case r.Method == "POST" && strings.HasSuffix(rest, "/resend") && strings.HasPrefix(rest, "/") && uuid.Validate(strings.TrimSuffix(rest[1:], "/resend")) == nil:
		id, action = strings.TrimSuffix(rest[1:], "/resend"), "resend"
	default:
		return missing
	}
	var input invitationRequest
	if action == "invite" {
		data, err := requestBody(r, 4096)
		if err != nil {
			return err
		}
		if input, err = parseInvitation(data); err != nil {
			return err
		}
	}
	status := 200
	var body object
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		org, role, err := organizationRole(ctx, tx, slug, user, true)
		if err != nil {
			return err
		}
		if role != "owner" && role != "admin" {
			return fail(403, "Only owners and admins manage invitations.")
		}
		now := time.Now().UnixMilli()
		switch action {
		case "invite":
			status = 201
			body, err = h.createInvitation(ctx, tx, org, user, input, now)
		case "resend":
			body, err = h.resendInvitation(ctx, tx, org, id, now)
		case "revoke":
			status = 204
			var tag pgconn.CommandTag
			tag, err = tx.Exec(ctx, `UPDATE overline.organization_invitations SET state='revoked',link_hash=NULL,email_hash=NULL,decided=$3,
     delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,lease=NULL,lease_until=NULL
     WHERE organization=$1 AND id=$2 AND state='pending'`, org, id, now)
			if err == nil && tag.RowsAffected() != 1 {
				err = missing
			}
		}
		if err != nil {
			return err
		}
		detail := ""
		if action == "invite" {
			id, _ = body["invitation"].(map[string]any)["id"].(string)
			detail = input.Role
		}
		return recordOrganization(ctx, tx, org, user, action, id, detail, now)
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, status, body)
	return nil
}

type invitationRequest struct {
	Email    string   `json:"email"`
	Role     string   `json:"role"`
	Projects []string `json:"projects"`
}

func parseInvitation(data []byte) (invitationRequest, error) {
	var input invitationRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil {
		return input, fail(400, "Enter an email address, a role and the projects to share.")
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	if addr, err := mail.ParseAddress(input.Email); err != nil || addr.Address != input.Email || len(input.Email) > 254 {
		return input, fail(400, "Enter a valid email address.")
	}
	switch input.Role {
	case "admin":
		if len(input.Projects) != 0 {
			return input, fail(400, "Admins open every project. Leave projects empty.")
		}
		input.Projects = []string{}
	case "member":
		if len(input.Projects) == 0 || len(input.Projects) > 20 {
			return input, fail(400, "Choose 1–20 projects for a member.")
		}
		for i, p := range input.Projects {
			if !workspaceSlug.MatchString(p) || slices.Contains(input.Projects[:i], p) {
				return input, fail(400, "Choose each project once.")
			}
		}
	default:
		return input, fail(400, "Choose the admin or member role.")
	}
	return input, nil
}

// Lock the organization and the caller's membership for writes, so a
// concurrent role change or removal cannot slip between this check and the
// change it guards: a removed or demoted caller is seen once the lock is held.
func organizationRole(ctx context.Context, tx pgx.Tx, slug, user string, lock bool) (org, role string, err error) {
	query := `SELECT o.slug,m.role FROM overline.workspaces w JOIN overline.organizations o ON o.slug=w.organization
 JOIN overline.organization_members m ON m.organization=o.slug AND m.user_id=$2
 JOIN overline.app_users u ON u.id=m.user_id AND NOT u.suspended WHERE w.slug=$1`
	if lock {
		query += " FOR UPDATE OF o FOR SHARE OF m"
	}
	err = tx.QueryRow(ctx, query, slug, user).Scan(&org, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		err = fail(403, "Organization access changed. Reload to continue.")
	}
	return org, role, err
}

const invitationFields = `id::text AS id,email,role,projects,created,sent,expires,
 CASE WHEN state='pending' AND expires<=(extract(epoch from now())*1000)::bigint THEN 'expired' ELSE state END AS state,
 delivery_state AS delivery`

func organizationView(ctx context.Context, tx pgx.Tx, org, role, user string) (object, error) {
	var body object
	err := tx.QueryRow(ctx, `SELECT jsonb_build_object('slug',o.slug,'name',o.name,'role',$2::text,
 'members',(SELECT jsonb_agg(jsonb_build_object('name',u.name,'handle',u.handle,'role',m.role,'joined',m.joined,
   'projects',CASE WHEN $2 IN ('owner','admin') AND m.role='member' THEN coalesce((SELECT jsonb_agg(a.workspace ORDER BY a.workspace)
     FROM overline.app_members a JOIN overline.workspaces w ON w.slug=a.workspace WHERE a.user_id=m.user_id AND w.organization=o.slug),'[]'::jsonb) END)
   ORDER BY array_position(ARRAY['owner','admin','member'],m.role),m.joined,u.handle)
   FROM overline.organization_members m JOIN overline.app_users u ON u.id=m.user_id WHERE m.organization=o.slug),
 'projects',coalesce((SELECT jsonb_agg(jsonb_build_object('slug',w.slug,'name',w.name) ORDER BY w.created,w.slug)
   FROM overline.workspaces w WHERE w.organization=o.slug AND ($2 IN ('owner','admin')
   OR EXISTS(SELECT 1 FROM overline.app_members a WHERE a.workspace=w.slug AND a.user_id=$3))),'[]'::jsonb))
 FROM overline.organizations o WHERE o.slug=$1`, org, role, user).Scan(&body)
	if err != nil || (role != "owner" && role != "admin") {
		return body, err
	}
	rows, err := tx.Query(ctx, `SELECT `+invitationFields+` FROM overline.organization_invitations
 WHERE organization=$1 ORDER BY created DESC,id LIMIT 50`, org)
	if err != nil {
		return nil, err
	}
	invitations, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return nil, err
	}
	body["invitations"] = invitations
	body["audit"], err = organizationAudit(ctx, tx, org)
	return body, err
}

func (h *handler) invitationLink(token string) string {
	return brand.PublicLink(h.origin) + "/app#invite=" + token
}

func deliveryState() string {
	if emaildelivery.Configured() {
		return "queued"
	}
	return "unavailable"
}

func (h *handler) createInvitation(ctx context.Context, tx pgx.Tx, org, user string, input invitationRequest, now int64) (object, error) {
	var found int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM overline.workspaces WHERE organization=$1 AND slug=ANY($2)`, org, input.Projects).Scan(&found); err != nil {
		return nil, err
	}
	if found != len(input.Projects) {
		return nil, fail(400, "Choose projects in this organization.")
	}
	// An expired invitation for the same address no longer blocks a new one.
	if _, err := tx.Exec(ctx, `UPDATE overline.organization_invitations SET state='revoked',link_hash=NULL,email_hash=NULL,decided=$3,
   delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,lease=NULL,lease_until=NULL
   WHERE organization=$1 AND email=$2 AND state='pending' AND expires<=$3`, org, input.Email, now); err != nil {
		return nil, err
	}
	var duplicate bool
	var pending, recent int
	err := tx.QueryRow(ctx, `SELECT coalesce(bool_or(email=$2 AND state='pending'),false),count(*) FILTER (WHERE state='pending'),count(*) FILTER (WHERE created>$3)
   FROM overline.organization_invitations WHERE organization=$1`, org, input.Email, now-86400000).Scan(&duplicate, &pending, &recent)
	switch {
	case err != nil:
		return nil, err
	case duplicate:
		return nil, fail(409, "That address already has a pending invitation. Resend it instead.")
	case pending >= pendingInvitations:
		return nil, fail(409, "Revoke a pending invitation before sending more than 25.")
	case recent >= dailyInvitations:
		return nil, fail(429, "This organization has sent 50 invitations today. Try again tomorrow.")
	}
	token := opaque()
	rows, err := tx.Query(ctx, `INSERT INTO overline.organization_invitations
   (id,organization,email,role,projects,inviter,created,sent,expires,link_hash,delivery,delivery_state,delivery_due)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8,$9,$10,$11,$7) RETURNING `+invitationFields,
		uuid.NewString(), org, input.Email, input.Role, input.Projects, user, now, now+invitationLife.Milliseconds(), digest(token), uuid.NewString(), deliveryState())
	if err != nil {
		return nil, err
	}
	view, err := pgx.CollectOneRow(rows, pgx.RowToMap)
	return object{"invitation": view, "link": h.invitationLink(token)}, err
}

// Resending replaces both links and restarts the expiry. Earlier links stop.
func (h *handler) resendInvitation(ctx context.Context, tx pgx.Tx, org, id string, now int64) (object, error) {
	var sent int64
	err := tx.QueryRow(ctx, `SELECT sent FROM overline.organization_invitations WHERE organization=$1 AND id=$2 AND state='pending' FOR UPDATE`, org, id).Scan(&sent)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, missing
	}
	if err != nil {
		return nil, err
	}
	if now-sent < 60000 {
		return nil, fail(429, "Wait a minute before resending this invitation.")
	}
	token := opaque()
	rows, err := tx.Query(ctx, `UPDATE overline.organization_invitations SET link_hash=$3,email_hash=NULL,sent=$4,expires=$5,
   delivery=$6,delivery_state=$7,delivery_due=$4,attempts=0,lease=NULL,lease_until=NULL
   WHERE organization=$1 AND id=$2 RETURNING `+invitationFields,
		org, id, digest(token), now, now+invitationLife.Milliseconds(), uuid.NewString(), deliveryState())
	if err != nil {
		return nil, err
	}
	view, err := pgx.CollectOneRow(rows, pgx.RowToMap)
	return object{"invitation": view, "link": h.invitationLink(token)}, err
}

// A live invitation: pending, unexpired, and still backed by an owner or admin
// of its organization. Either the shown or the emailed link identifies it.
const liveInvitation = `FROM overline.organization_invitations i JOIN overline.organizations o ON o.slug=i.organization
 JOIN overline.organization_members im ON im.organization=i.organization AND im.user_id=i.inviter AND im.role IN ('owner','admin')
 JOIN overline.app_users iu ON iu.id=i.inviter AND NOT iu.suspended
 WHERE (i.link_hash=$1 OR i.email_hash=$1) AND i.state='pending' AND i.expires>$2`

// Preview needs no session, so a new person can see what they would join
// before creating an account. Accepting needs a signed-in passkey session and
// never consumes the invitation for someone already in the organization.
func (h *handler) invitation(w http.ResponseWriter, r *http.Request, token string) error {
	if r.Method != "POST" || r.URL.RawQuery != "" || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Origin")) != 1 {
		return missing
	}
	raw, err := requestBody(r, 256)
	if err != nil {
		return err
	}
	var data map[string]string
	if json.Unmarshal(raw, &data) != nil || len(data) != 2 || !validToken.MatchString(data["token"]) {
		return invitationGone
	}
	key := digest(data["token"])
	ctx := r.Context()
	now := time.Now().UnixMilli()
	switch data["action"] {
	case "preview":
		var body object
		err = h.pool.QueryRow(ctx, `SELECT jsonb_build_object('organization',o.name,'role',i.role,'inviter',iu.name,'expires',i.expires,
 'projects',CASE WHEN i.role='admin' THEN NULL ELSE (SELECT jsonb_agg(w.name ORDER BY w.name) FROM overline.workspaces w
   WHERE w.organization=i.organization AND w.slug=ANY(i.projects)) END) `+liveInvitation, key, now).Scan(&body)
		if errors.Is(err, pgx.ErrNoRows) {
			return invitationGone
		}
		if err != nil {
			return err
		}
		apihttp.DashboardJSON(w, 200, body)
		return nil
	case "accept":
		body, err := h.acceptInvitation(ctx, token, key, now)
		if err != nil {
			return err
		}
		apihttp.DashboardJSON(w, 200, body)
		return nil
	}
	return invitationGone
}

func (h *handler) acceptInvitation(ctx context.Context, token, key string, now int64) (object, error) {
	if token == "" {
		return nil, signedOut
	}
	var body object
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var user string
		err := tx.QueryRow(ctx, `SELECT s.user_id FROM overline.app_sessions s JOIN overline.app_users u ON u.id=s.user_id AND NOT u.suspended
   WHERE s.token_hash=$1 AND s.expires>$2`, digest(token), now).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return signedOut
		}
		if err != nil {
			return err
		}
		var id, org, role string
		var projects []string
		err = tx.QueryRow(ctx, `SELECT i.id::text,i.organization,i.role,i.projects `+liveInvitation+` FOR UPDATE OF i,o FOR SHARE OF im`, key, now).Scan(&id, &org, &role, &projects)
		if errors.Is(err, pgx.ErrNoRows) {
			return invitationGone
		}
		if err != nil {
			return err
		}
		var member bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.organization_members WHERE organization=$1 AND user_id=$2)`, org, user).Scan(&member); err != nil {
			return err
		}
		if member {
			return fail(409, "You are already in this organization.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES($1,$2,$3,$4)`, org, user, role, now); err != nil {
			return err
		}
		// Recheck the projects now: a deleted project is skipped, and a
		// member left with none gets nothing.
		tag, err := tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined)
   SELECT $2,w.slug,$4 FROM overline.workspaces w WHERE w.organization=$1 AND ($3='admin' OR w.slug=ANY($5))`, org, user, role, now, projects)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fail(409, "The projects in this invitation no longer exist. Ask for a new invitation.")
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.organization_invitations SET state='accepted',accepted_by=$2,decided=$3,link_hash=NULL,email_hash=NULL,
   delivery_state=CASE WHEN delivery_state='queued' THEN 'cancelled' ELSE delivery_state END,lease=NULL,lease_until=NULL WHERE id=$1`, id, user, now); err != nil {
			return err
		}
		if err = recordOrganization(ctx, tx, org, user, "accept", id, role, now); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT jsonb_build_object('organization',jsonb_build_object('slug',o.slug,'name',o.name,'role',$3::text),
   'projects',(SELECT jsonb_agg(jsonb_build_object('slug',w.slug,'name',w.name) ORDER BY w.created,w.slug)
   FROM overline.app_members a JOIN overline.workspaces w ON w.slug=a.workspace WHERE a.user_id=$2 AND w.organization=o.slug))
   FROM overline.organizations o WHERE o.slug=$1`, org, user, role).Scan(&body)
	})
	return body, err
}
