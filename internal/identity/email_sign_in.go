package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

// An emailed link proves control of one inbox for a short time. It signs in
// the account that verified the address, creates an account for a new address,
// or confirms an address a signed-in user added. The worker sends the link.
const (
	emailLinkLife   = 15 * time.Minute
	emailPerAddress = 3
	emailPerClient  = 10
	emailQueued     = 100
	// A first passkey needs a session this recent, since no older key can prove it.
	firstPasskeyWindow = 15 * time.Minute
)

var invalidLink = fail(400, "This link is invalid or no longer available. Request a new one.")

func (h *handler) emailAuth(w http.ResponseWriter, r *http.Request, token, step string, data []byte) error {
	switch step {
	case "request":
		return h.requestEmailLink(w, r, data)
	case "preview":
		return h.previewEmailLink(w, r, data)
	case "use":
		return h.useEmailLink(w, r, data, token)
	case "add":
		return h.addEmail(w, r, token, data)
	case "remove":
		return h.removeEmail(w, r, token)
	default:
		return missing
	}
}

func signInAddress(data []byte) (string, error) {
	var input struct{ Email string }
	invalid := fail(400, "Enter a valid email address.")
	if json.Unmarshal(data, &input) != nil {
		return "", invalid
	}
	raw := strings.TrimSpace(input.Email)
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Name != "" || addr.Address != raw || len(raw) > 254 || strings.ContainsAny(raw, "\r\n") {
		return "", invalid
	}
	return strings.ToLower(raw), nil
}

func maskAddress(address string) string {
	local, domain, _ := strings.Cut(address, "@")
	prefix := ""
	if len(local) > 1 {
		prefix = local[:1]
	}
	return prefix + "•••@" + domain
}

// Every request answers the same way so the form never reveals which
// addresses have accounts. Only a client over its own limit is told so.
func (h *handler) requestEmailLink(w http.ResponseWriter, r *http.Request, data []byte) error {
	address, err := signInAddress(data)
	if err != nil {
		return err
	}
	ctx := r.Context()
	client := digest(h.clientID(r))
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		send, err := admitEmailLink(ctx, tx, address, client)
		if err != nil || !send {
			return err
		}
		var user string
		var suspended bool
		err = tx.QueryRow(ctx, `SELECT e.user_id,u.suspended FROM overline.app_emails e JOIN overline.app_users u ON u.id=e.user_id
   WHERE e.email=$1`, address).Scan(&user, &suspended)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return queueEmailLink(ctx, tx, "sign-up", address, "", client)
		case err != nil:
			return err
		case suspended:
			return nil
		}
		return queueEmailLink(ctx, tx, "sign-in", address, user, client)
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 202, object{"ok": true})
	return nil
}

func (h *handler) addEmail(w http.ResponseWriter, r *http.Request, token string, data []byte) error {
	address, err := signInAddress(data)
	if err != nil {
		return err
	}
	ctx := r.Context()
	client := digest(h.clientID(r))
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		user, err := sessionUser(ctx, tx, token)
		if err != nil {
			return err
		}
		var owner string
		err = tx.QueryRow(ctx, `SELECT user_id FROM overline.app_emails WHERE email=$1`, address).Scan(&owner)
		switch {
		case err == nil && owner == user:
			return fail(409, "That is already your sign-in email.")
		case err == nil:
			// Another account's address: answer as if sent, and send nothing.
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		send, err := admitEmailLink(ctx, tx, address, client)
		if err != nil || !send {
			return err
		}
		return queueEmailLink(ctx, tx, "add-email", address, user, client)
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 202, object{"ok": true})
	return nil
}

func (h *handler) removeEmail(w http.ResponseWriter, r *http.Request, token string) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		user, err := sessionUser(ctx, tx, token)
		if err != nil {
			return err
		}
		var other bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.app_passkeys WHERE user_id=$1) OR EXISTS(SELECT 1 FROM overline.app_github_accounts WHERE user_id=$1)`, user).Scan(&other); err != nil {
			return err
		}
		if !other {
			return fail(409, "Save a passkey before removing your sign-in email, or you won’t be able to sign in again.")
		}
		if _, err = tx.Exec(ctx, `DELETE FROM overline.app_emails WHERE user_id=$1`, user); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM overline.email_sign_in_links WHERE user_id=$1`, user)
		return err
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, object{"ok": true})
	return nil
}

// Preview never consumes the link, so a mail scanner that opens it can't use it.
func (h *handler) previewEmailLink(w http.ResponseWriter, r *http.Request, data []byte) error {
	key, err := linkDigest(data)
	if err != nil {
		return err
	}
	var purpose, address, handle string
	err = h.pool.QueryRow(r.Context(), `SELECT l.purpose,l.email,coalesce(u.handle,'') FROM overline.email_sign_in_links l
  LEFT JOIN overline.app_users u ON u.id=l.user_id WHERE l.token_hash=$1 AND l.expires>$2`, key, time.Now().UnixMilli()).
		Scan(&purpose, &address, &handle)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalidLink
	}
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, object{"purpose": purpose, "address": maskAddress(address), "handle": handle})
	return nil
}

// A failed signup (taken username, full pilot) rolls back and keeps the link.
// Success deletes every outstanding link for the address.
func (h *handler) useEmailLink(w http.ResponseWriter, r *http.Request, data []byte, prior string) error {
	key, err := linkDigest(data)
	if err != nil {
		return err
	}
	ctx := r.Context()
	token := opaque()
	status := 200
	var purpose string
	suggest := false
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var id, address, user string
		now := time.Now().UnixMilli()
		err := tx.QueryRow(ctx, `SELECT id::text,purpose,email,coalesce(user_id,'') FROM overline.email_sign_in_links
   WHERE token_hash=$1 AND expires>$2 FOR UPDATE`, key, now).Scan(&id, &purpose, &address, &user)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalidLink
		}
		if err != nil {
			return err
		}
		switch purpose {
		case "sign-in":
			var signedIn *int64
			var passkeys bool
			err = tx.QueryRow(ctx, `SELECT e.signed_in,EXISTS(SELECT 1 FROM overline.app_passkeys p WHERE p.user_id=e.user_id)
    FROM overline.app_emails e JOIN overline.app_users u ON u.id=e.user_id AND NOT u.suspended
    WHERE e.user_id=$1 AND e.email=$2 FOR UPDATE OF e,u`, user, address).Scan(&signedIn, &passkeys)
			if errors.Is(err, pgx.ErrNoRows) {
				return invalidLink
			}
			if err != nil {
				return err
			}
			suggest = !passkeys && signedIn == nil
			member, err := memberWorkspace(ctx, tx, user, prior)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE overline.app_emails SET signed_in=$2 WHERE user_id=$1`, user, now); err != nil {
				return err
			}
			if err = insertSession(ctx, tx, user, member, prior, token, "email"); err != nil {
				return err
			}
		case "sign-up":
			input, err := createInput(data)
			if err != nil {
				return err
			}
			var claimed bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.app_emails WHERE email=$1)`, address).Scan(&claimed); err != nil {
				return err
			}
			if claimed {
				return fail(409, "This email already has an account. Request a new sign-in link.")
			}
			slug, created, err := newAccount(ctx, tx, input)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO overline.app_emails(user_id,email,verified,signed_in) VALUES($1,$2,$3,$3)`, input.ID, address, created); err != nil {
				return err
			}
			if err = insertSession(ctx, tx, input.ID, slug, prior, token, "email"); err != nil {
				return err
			}
			status, suggest = 201, true
		case "add-email":
			var owner string
			err = tx.QueryRow(ctx, `SELECT user_id FROM overline.app_emails WHERE email=$1`, address).Scan(&owner)
			if err == nil && owner != user {
				return fail(409, "That email is already used by another account.")
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO overline.app_emails(user_id,email,verified)
    SELECT id,$2,$3 FROM overline.app_users WHERE id=$1 AND NOT suspended
    ON CONFLICT (user_id) DO UPDATE SET email=EXCLUDED.email,verified=EXCLUDED.verified,signed_in=NULL`, user, address, now)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return invalidLink
			}
		default:
			return invalidLink
		}
		_, err = tx.Exec(ctx, `DELETE FROM overline.email_sign_in_links WHERE id=$1 OR email=$2 OR (purpose='add-email' AND user_id=$3)`, id, address, user)
		return err
	})
	if err != nil {
		return err
	}
	if purpose != "add-email" {
		h.setCookie(w, h.sessionName, token, sessionLife)
	}
	apihttp.DashboardJSON(w, status, object{"ok": true, "purpose": purpose, "suggestPasskey": suggest})
	return nil
}

func linkDigest(data []byte) (string, error) {
	var input struct{ Token string }
	if json.Unmarshal(data, &input) != nil || !validToken.MatchString(input.Token) {
		return "", invalidLink
	}
	return digest(input.Token), nil
}

func sessionUser(ctx context.Context, q queryer, token string) (string, error) {
	if token == "" {
		return "", signedOut
	}
	var user string
	err := q.QueryRow(ctx, `SELECT s.user_id FROM overline.app_sessions s JOIN overline.app_users u ON u.id=s.user_id AND NOT u.suspended
  WHERE s.token_hash=$1 AND s.expires>$2`, digest(token), time.Now().UnixMilli()).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", signedOut
	}
	return user, err
}

// admitEmailLink sweeps expired links and applies the limits. It reports false
// when the address already has enough recent links, which callers don't reveal.
func admitEmailLink(ctx context.Context, tx pgx.Tx, address, client string) (bool, error) {
	if err := lock(ctx, tx, "app_email_gate"); err != nil {
		return false, err
	}
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(ctx, `DELETE FROM overline.email_sign_in_links WHERE expires<=$1`, now); err != nil {
		return false, err
	}
	var perClient, perAddress, queued int
	err := tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE client_hash=$1),count(*) FILTER(WHERE email=$2),
  count(*) FILTER(WHERE delivery_state='queued') FROM overline.email_sign_in_links`, client, address).Scan(&perClient, &perAddress, &queued)
	if err != nil {
		return false, err
	}
	if perClient >= emailPerClient || queued >= emailQueued {
		return false, fail(429, "Too many sign-in emails. Try again in a few minutes.")
	}
	return perAddress < emailPerAddress, nil
}

func queueEmailLink(ctx context.Context, tx pgx.Tx, purpose, address, user, client string) error {
	now := time.Now()
	_, err := tx.Exec(ctx, `INSERT INTO overline.email_sign_in_links(purpose,email,user_id,client_hash,created,expires,delivery_due)
  VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$5)`, purpose, address, user, client, now.UnixMilli(), now.Add(emailLinkLife).UnixMilli())
	return err
}

// The first passkey of an email-only account has no older key to prove it, so
// it needs a session started moments ago instead.
func (h *handler) firstPasskey(w http.ResponseWriter, r *http.Request, user account, binding backupBinding) error {
	var passkeys, fresh bool
	err := h.pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM overline.app_passkeys WHERE user_id=$1),s.expires>$3
  FROM overline.app_sessions s WHERE s.token_hash=$2 AND s.user_id=$1`, user.ID, binding.Session,
		time.Now().Add(sessionLife-firstPasskeyWindow).UnixMilli()).Scan(&passkeys, &fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return signedOut
	}
	if err != nil {
		return err
	}
	if passkeys {
		return fail(409, "This account already has a passkey. Confirm with it to add another.")
	}
	if !fresh {
		return fail(401, "Sign in again with an email link, then save your first passkey.")
	}
	return h.beginBackup(w, r, user, binding, false)
}
