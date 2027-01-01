package identity

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

type backupBinding struct {
	Session string `json:"session"`
	User    string `json:"user"`
	loginBinding
}

// Only called after a successful legacy login, never an HTTP route.
func (h *handler) offerUpgrade(w http.ResponseWriter, r *http.Request, token string) error {
	return h.passkeyFlow(w, r, token, "", nil, true)
}

func (h *handler) backup(w http.ResponseWriter, r *http.Request, token, step string, data []byte) error {
	return h.passkeyFlow(w, r, token, step, data, false)
}

// Backup ceremonies never create or rotate sessions and are distinct from login
// and signup. Recheck the original session inside the final write transaction.
func (h *handler) passkeyFlow(w http.ResponseWriter, r *http.Request, token, step string, data []byte, upgrade bool) error {
	ctx := r.Context()
	if token == "" {
		return signedOut
	}
	var user account
	session := digest(token)
	err := h.pool.QueryRow(ctx, `SELECT u.id,u.handle,u.name FROM overline.app_sessions s JOIN overline.app_users u ON u.id=s.user_id
 WHERE NOT u.suspended AND s.token_hash=$1 AND s.expires>$2`, session, time.Now().UnixMilli()).Scan(&user.ID, &user.Handle, &user.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return signedOut
	}
	if err != nil {
		return err
	}

	binding := backupBinding{session, user.ID, h.binding(h.web)}
	if upgrade {
		return h.beginBackup(w, r, user, binding, true)
	}
	var kind string
	switch step {
	case "first":
		return h.firstPasskey(w, r, user, binding)
	case "label":
		return h.labelPasskey(w, r, data, binding)
	case "list":
		return h.listPasskeys(w, r, user.ID)
	case "options", "window-options":
		prompt := h.web
		if step == "window-options" {
			if h.original == nil {
				return missing
			}
			prompt = h.original
			binding.loginBinding = h.binding(prompt)
		}
		opts, sd, err := prompt.BeginDiscoverableLogin()
		if err != nil {
			return err
		}
		return h.issueChallenge(w, r, "backup_proof", sd.Challenge, opts.Response, binding)
	case "register":
		kind = "backup_proof"
	case "verify":
		kind = "backup_create"
	default:
		return missing
	}
	var issued loginBinding
	var challenge string
	err = h.pool.QueryRow(ctx, `DELETE FROM overline.app_challenges WHERE token_hash=$1 AND kind=$2 AND expires>$3 AND context->>'session'=$4 AND context->>'user'=$5 RETURNING challenge,context`, digest(cookie(r, h.challengeName)), kind, time.Now().UnixMilli(), session, user.ID).Scan(&challenge, &issued)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(400, "This backup request expired. Start again.")
	}
	if err != nil {
		return err
	}
	prompt, err := h.verifier(issued)
	if err != nil {
		return err
	}
	if step == "register" {
		verifier := *h
		verifier.web = prompt
		key, next, err := verifier.assertAccount(ctx, data, challenge)
		if err != nil {
			return err
		}
		if key.UserID != user.ID {
			return fail(403, "Use a passkey for this account.")
		}
		tag, err := h.pool.Exec(ctx, "UPDATE overline.app_passkeys SET counter=$1,last_used=$5,rp_scope=NULLIF($6,'') WHERE id=$2 AND user_id=$3 AND counter=$4", next, key.ID, user.ID, key.Counter, time.Now().UnixMilli(), passkeyScope(prompt))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(409, "Passkey changed. Start again.")
		}

		return h.beginBackup(w, r, user, binding, false)
	}
	if issued.Window {
		return fail(400, "Invalid registration request.")
	}

	return h.saveBackup(w, r, user, session, data, challenge, prompt)
}

func (h *handler) labelPasskey(w http.ResponseWriter, r *http.Request, data []byte, binding backupBinding) error {
	ctx := r.Context()
	var input struct {
		ID    string
		Label *string
	}
	if json.Unmarshal(data, &input) != nil || input.Label == nil || uuid.Validate(input.ID) != nil || len(input.ID) != 36 {
		return fail(400, "Choose a passkey and provide its label.")
	}
	label := strings.TrimSpace(*input.Label)
	if utf8.RuneCountInString(label) > 48 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return fail(400, "Use up to 48 characters on one line.")
	}
	tag, err := h.pool.Exec(ctx, `UPDATE overline.app_passkeys p SET label=$1
    WHERE p.user_id=$2 AND p.display_id=$3::uuid AND EXISTS(
      SELECT 1 FROM overline.app_sessions s JOIN overline.app_users u ON u.id=s.user_id
      WHERE s.user_id=p.user_id AND s.token_hash=$4 AND s.expires>$5 AND NOT u.suspended)`, label, binding.User, input.ID, binding.Session, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fail(404, "Passkey unavailable. Refresh your list.")
	}
	apihttp.DashboardJSON(w, 200, object{"ok": true})
	return nil
}

func (h *handler) listPasskeys(w http.ResponseWriter, r *http.Request, userID string) error {
	ctx := r.Context()
	rows, err := h.pool.Query(ctx, `SELECT coalesce(p.created,u.created),p.display_id::text,p.label,p.last_used FROM overline.app_passkeys p JOIN overline.app_users u ON u.id=p.user_id WHERE p.user_id=$1 ORDER BY 1`, userID)
	if err != nil {
		return err
	}

	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (object, error) {
		var display, label string
		var last *int64
		var at int64
		if e := row.Scan(&at, &display, &label, &last); e != nil {
			return nil, e
		}
		item := object{"createdAt": at, "id": display, "label": label}
		if last != nil {
			item["lastUsed"] = *last
		}
		return item, nil
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, object{"passkeys": keys})
	return nil
}

func (h *handler) beginBackup(w http.ResponseWriter, r *http.Request, user account, binding backupBinding, upgrade bool) error {
	ctx := r.Context()
	// Read after the proof so even a previously unclassified key has its
	// verified scope. The account limit still counts keys from both sites.
	rows, err := h.pool.Query(ctx, "SELECT id,coalesce(rp_scope,'') FROM overline.app_passkeys WHERE user_id=$1", user.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	target := passkeyScope(h.web)
	var exclude []protocol.CredentialDescriptor
	count := 0
	for rows.Next() {
		count++
		var id, scope string
		if err := rows.Scan(&id, &scope); err != nil {
			return err
		}
		// Saving a native key ends automatic offers, even before its first
		// sign-in. Explicit backup requests still run the duplicate check.
		if upgrade && target == "native" && scope == "native" {
			h.setCookie(w, h.challengeName, "", 0)
			apihttp.DashboardJSON(w, http.StatusOK, object{"ok": true})
			return nil
		}
		// Keep unknown and self-hosted credentials in the duplicate check.
		if (target == "native" && scope == "legacy") || (target == "legacy" && scope == "native") {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(id)
		if err != nil {
			return err
		}
		exclude = append(exclude, protocol.CredentialDescriptor{Type: protocol.PublicKeyCredentialType, CredentialID: raw})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count >= 8 {
		return fail(409, "Eight passkeys already saved.")
	}
	opts, sd, err := h.web.BeginRegistration(user, webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired), webauthn.WithCredentialParameters(algorithms()), webauthn.WithExclusions(exclude))
	if err != nil {
		return err
	}
	var options any = opts.Response
	if upgrade {
		options = object{"ok": true, "upgrade": opts.Response}
	}
	return h.issueChallenge(w, r, "backup_create", sd.Challenge, options, binding)
}

func (h *handler) saveBackup(w http.ResponseWriter, r *http.Request, user account, session string, data []byte, challenge string, prompt *webauthn.WebAuthn) error {
	ctx := r.Context()
	invalid := fail(400, "Backup passkey could not be verified. Start again.")
	parsed, err := protocol.ParseCredentialCreationResponseBytes(data)
	if err != nil {
		return invalid
	}
	sd := webauthn.SessionData{Challenge: challenge, UserID: user.WebAuthnID(), UserVerification: protocol.VerificationRequired, RelyingPartyID: prompt.Config.RPID, CredParams: algorithms()}
	cred, err := prompt.CreateCredential(user, sd, parsed)
	if err != nil || !bytes.Equal(cred.ID, parsed.RawID) || base64.RawURLEncoding.EncodeToString(cred.ID) != parsed.ID {
		return invalid
	}
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var id string
		e := tx.QueryRow(ctx, `SELECT u.id FROM overline.app_users u JOIN overline.app_sessions s ON s.user_id=u.id WHERE u.id=$1 AND NOT u.suspended AND s.token_hash=$2 AND s.expires>$3 FOR UPDATE OF u,s`, user.ID, session, time.Now().UnixMilli()).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return signedOut
		}
		if e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO overline.app_passkeys(id,user_id,public_key,counter,created,rp_scope)
 SELECT $1,$2,$3,$4,$5,NULLIF($6,'') WHERE (SELECT count(*) FROM overline.app_passkeys WHERE user_id=$2)<8 ON CONFLICT DO NOTHING`, parsed.ID, user.ID, cred.PublicKey, int64(cred.Authenticator.SignCount), time.Now().UnixMilli(), passkeyScope(prompt))
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return fail(409, "Already registered or eight passkeys saved.")
		}
		_, e = tx.Exec(ctx, `INSERT INTO overline.admin_audit(id,actor,action,target,detail,created) VALUES($1,$2,'add passkey',$2,'Backup credential added',$3)`, uuid.NewString(), user.ID, time.Now().UnixMilli())
		return e
	})
	if err != nil {
		return err
	}
	h.setCookie(w, h.challengeName, "", 0)
	apihttp.DashboardJSON(w, 200, object{"ok": true})
	return nil
}
