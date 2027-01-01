package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

var workspaceSlug = regexp.MustCompile(`^[a-z][a-z0-9-]{2,39}$`)
var workspaceKey = regexp.MustCompile(`^ovl_[A-Za-z0-9_-]{43}$`)

func (h *handler) workspace(ctx context.Context, token string) (object, error) {
	if token == "" {
		return nil, signedOut
	}
	var tenant object
	err := h.pool.QueryRow(ctx, `SELECT jsonb_build_object('userId',u.id,'userName',u.name,'slug',w.slug,'name',w.name,
 'selfServe',w.self_serve,'monitorLimit',coalesce(w.monitor_limit,case when w.self_serve then 3 else 100 end),'hookLimit',coalesce(w.hook_limit,case when w.self_serve then 3 else 25 end),'serverLimit',w.server_limit,'agentSignup',w.agent_signup,'webhookSignup',w.webhook_signup,'admin',EXISTS(SELECT 1 FROM overline.platform_admins a WHERE a.user_id=u.id))
 FROM overline.app_sessions s JOIN overline.workspaces w ON s.workspace=w.slug
 JOIN overline.app_users u ON u.id=s.user_id AND NOT u.suspended
 JOIN overline.organization_members om ON om.organization=w.organization AND om.user_id=u.id
 WHERE s.token_hash=$1 AND s.expires>$2`, digest(token), time.Now().UnixMilli()).Scan(&tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, signedOut
	}
	return tenant, err
}

func (h *handler) session(ctx context.Context, token string) (object, error) {
	anonymous := object{"user": nil, "githubSignIn": h.githubOffered()}
	if token == "" {
		return anonymous, nil
	}
	var body object
	err := h.pool.QueryRow(ctx, `SELECT jsonb_build_object(
 'githubSignIn',$3::boolean,
 'user',jsonb_build_object('name',u.name,'handle',u.handle,'email',(SELECT e.email FROM overline.app_emails e WHERE e.user_id=u.id),
 'passkeys',EXISTS(SELECT 1 FROM overline.app_passkeys p WHERE p.user_id=u.id),
 'github',(SELECT g.login FROM overline.app_github_accounts g WHERE g.user_id=u.id)),
 'admin',EXISTS(SELECT 1 FROM overline.platform_admins a WHERE a.user_id=u.id),
 'workspace',jsonb_build_object('slug',w.slug,'name',w.name,'pilot',w.self_serve),
 'workspaces',(SELECT jsonb_agg(jsonb_build_object('slug',mw.slug,'name',mw.name,'organization',mw.organization) ORDER BY m.joined,mw.slug)
 FROM overline.app_members m JOIN overline.workspaces mw ON mw.slug=m.workspace WHERE m.user_id=u.id),
 'organization',jsonb_build_object('slug',o.slug,'name',o.name,'role',om.role),
 'organizations',(SELECT jsonb_agg(jsonb_build_object('slug',mo.slug,'name',mo.name,'role',mm.role) ORDER BY mm.joined,mo.slug)
 FROM overline.organization_members mm JOIN overline.organizations mo ON mo.slug=mm.organization WHERE mm.user_id=u.id),
 'projects',(SELECT jsonb_agg(jsonb_build_object('slug',pw.slug,'name',pw.name) ORDER BY pm.joined,pw.slug)
 FROM overline.app_members pm JOIN overline.workspaces pw ON pw.slug=pm.workspace
 WHERE pm.user_id=u.id AND pw.organization=o.slug))
 FROM overline.app_sessions s JOIN overline.app_users u ON u.id=s.user_id AND NOT u.suspended
 JOIN overline.workspaces w ON w.slug=s.workspace
 JOIN overline.organizations o ON o.slug=w.organization
 JOIN overline.organization_members om ON om.organization=o.slug AND om.user_id=u.id
 WHERE s.token_hash=$1 AND s.expires>$2`, digest(token), time.Now().UnixMilli(), h.githubOffered()).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return anonymous, nil
	}
	return body, err
}

func (h *handler) changeWorkspace(ctx context.Context, token string, data []byte, link bool) (slug string, err error) {
	if token == "" {
		return "", signedOut
	}
	var input struct{ Key, Slug string }
	_ = json.Unmarshal(data, &input)
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var user string
		now := time.Now().UnixMilli()
		err := tx.QueryRow(ctx, `SELECT s.user_id FROM overline.app_sessions s JOIN overline.app_users u
   ON s.user_id=u.id AND NOT u.suspended WHERE s.token_hash=$1 AND s.expires>$2 FOR UPDATE OF s`, digest(token), now).Scan(&user)
		if errors.Is(err, pgx.ErrNoRows) {
			return signedOut
		}
		if err != nil {
			return err
		}
		slug = input.Slug
		if link {
			if !workspaceKey.MatchString(input.Key) {
				return fail(400, "Enter a valid pninefive workspace API key.")
			}
			err = tx.QueryRow(ctx, `SELECT slug FROM overline.workspaces WHERE token_hash=$1 FOR UPDATE`, digest(input.Key)).Scan(&slug)
			if errors.Is(err, pgx.ErrNoRows) {
				return fail(404, "That workspace key was not recognized.")
			}
			if err != nil {
				return err
			}
			// A key claims only a workspace whose organization has nobody in it
			// yet; the database then makes this user its owner. Members of the
			// project just switch to it. Anyone else needs an invitation.
			var member, claimed bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.app_members WHERE workspace=w.slug AND user_id=$2),
   EXISTS(SELECT 1 FROM overline.organization_members WHERE organization=w.organization)
   FROM overline.workspaces w WHERE w.slug=$1`, slug, user).Scan(&member, &claimed)
			switch {
			case err != nil:
				return err
			case member:
			case claimed:
				return fail(409, "That workspace is already linked to an account.")
			default:
				_, err = tx.Exec(ctx, "INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,$3)", user, slug, now)
				if err != nil {
					return err
				}
			}
		} else if !workspaceSlug.MatchString(slug) {
			return fail(400, "Select a valid workspace.")
		}
		tag, err := tx.Exec(ctx, `UPDATE overline.app_sessions s SET workspace=$2
   WHERE s.token_hash=$1 AND s.expires>$3 AND EXISTS
   (SELECT 1 FROM overline.app_members WHERE user_id=s.user_id AND workspace=$2)`, digest(token), slug, time.Now().UnixMilli())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if link {
				return fail(401, "Sign in again to continue.")
			}
			return fail(404, "Workspace not found.")
		}
		return nil
	})
	return slug, err
}

func lock(ctx context.Context, tx pgx.Tx, key string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO overline.runtime(key,value) VALUES($1,0) ON CONFLICT DO NOTHING`, key); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT key FROM overline.runtime WHERE key=$1 FOR UPDATE`, key)
	return err
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func available(ctx context.Context, q queryer, handle string) error {
	var full, taken bool
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM overline.app_users)>=COALESCE(
  (SELECT value FROM overline.runtime WHERE key='account_limit'),10),
  EXISTS(SELECT 1 FROM overline.app_users WHERE handle=$1)`, handle).Scan(&full, &taken)
	if err != nil {
		return err
	}
	if full {
		return fail(409, "The free pilot has reached its account limit.")
	}
	if taken {
		return fail(409, "That username is already taken.")
	}
	return nil
}

// Rotate the old cookie's database session in the same transaction as the
// credential counter (or new account) so a failed login can't revoke it.
func insertSession(ctx context.Context, tx pgx.Tx, user, workspace, prior, token, method string) error {
	if prior != "" {
		if _, err := tx.Exec(ctx, "DELETE FROM overline.app_sessions WHERE token_hash=$1", digest(prior)); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO overline.app_sessions(token_hash,user_id,workspace,expires,method) VALUES($1,$2,$3,$4,$5)`,
		digest(token), user, workspace, time.Now().Add(sessionLife).UnixMilli(), method)
	return err
}

func (h *handler) createAccount(ctx context.Context, user account, cred *webauthn.Credential, prior, token, scope string) error {
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		slug, now, err := newAccount(ctx, tx, user)
		if err != nil {
			return err
		}
		transports := make([]string, 0, 8)
		for _, v := range cred.Transport {
			if len(transports) == 8 {
				break
			}
			transports = append(transports, string(v))
		}
		raw, err := json.Marshal(transports)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO overline.app_passkeys(id,user_id,public_key,counter,transports,created,rp_scope)
   VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''))`, base64.RawURLEncoding.EncodeToString(cred.ID), user.ID, cred.PublicKey, int64(cred.Authenticator.SignCount), string(raw), now, scope)
		if err != nil {
			return err
		}
		return insertSession(ctx, tx, user.ID, slug, prior, token, "passkey")
	})
}

// newAccount creates the user, their first workspace and its membership under
// the signup gate. The caller adds a sign-in method and the session.
func newAccount(ctx context.Context, tx pgx.Tx, user account) (slug string, now int64, err error) {
	if err = lock(ctx, tx, "app_signup_gate"); err != nil {
		return
	}
	if err = available(ctx, tx, user.Handle); err != nil {
		return
	}
	var b [8]byte
	rand.Read(b[:])
	slug = "team-" + hex.EncodeToString(b[:])
	now = time.Now().UnixMilli()
	if _, err = tx.Exec(ctx, `INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$2,$3,$4)`, user.ID, user.Handle, user.Name, now); err != nil {
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO overline.workspaces(slug,token_hash,name,created,self_serve)
   VALUES($1,$2,$3,$4,true)`, slug, digest(opaque()), user.Name, now); err != nil {
		return
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$2,$3)`, user.ID, slug, now)
	return
}

func (h *handler) login(ctx context.Context, key storedKey, next int64, prior, token string) error {
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var current int64
		err := tx.QueryRow(ctx, `SELECT counter FROM overline.app_passkeys WHERE id=$1 AND user_id=$2 FOR UPDATE`, key.ID, key.UserID).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != key.Counter) {
			return fail(409, "The passkey was used in another sign-in. Try again.")
		}
		if err != nil {
			return err
		}
		var suspended bool
		err = tx.QueryRow(ctx, "SELECT suspended FROM overline.app_users WHERE id=$1 FOR UPDATE", key.UserID).Scan(&suspended)
		if errors.Is(err, pgx.ErrNoRows) || suspended {
			return fail(403, "Account access is suspended.")
		}
		if err != nil {
			return err
		}
		member, err := memberWorkspace(ctx, tx, key.UserID, prior)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.app_passkeys SET counter=$2,last_used=$3,last_sign_in=$3,
          rp_scope=NULLIF($4,'') WHERE id=$1`, key.ID, next, time.Now().UnixMilli(), passkeyScope(h.web)); err != nil {
			return err
		}
		return insertSession(ctx, tx, key.UserID, member, prior, token, "passkey")
	})
}

// Keep the workspace the old cookie had open, else the most recently joined.
func memberWorkspace(ctx context.Context, tx pgx.Tx, user, prior string) (string, error) {
	var member string
	err := tx.QueryRow(ctx, `SELECT workspace FROM overline.app_members WHERE user_id=$1
    ORDER BY (workspace=(SELECT workspace FROM overline.app_sessions
    WHERE token_hash=$2 AND user_id=$1 AND expires>$3)) DESC,joined DESC,workspace LIMIT 1`,
		user, digest(prior), time.Now().UnixMilli()).Scan(&member)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fail(403, "There is no workspace for this account.")
	}
	return member, err
}
