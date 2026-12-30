package identity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

const oauthFamilyLife = 7 * 24 * time.Hour
const oauthAccessLife = 15 * time.Minute

var oauthVerifier = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)

// Consent is one-shot even if the user denies the request or the code expires.
func consumeOAuthDecision(ctx context.Context, tx pgx.Tx, nonce string, now int64) error {
	if nonce == "" {
		return fail(400, "Missing consent request.")
	}
	if _, err := tx.Exec(ctx, "DELETE FROM overline.oauth_decisions WHERE expires <= $1", now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM overline.oauth_tickets WHERE expires <= $1", now); err != nil {
		return err
	}
	inserted, err := tx.Exec(ctx, `INSERT INTO overline.oauth_decisions(nonce_hash,expires) VALUES($1,$2) ON CONFLICT DO NOTHING`, digest(nonce), now+(10*time.Minute).Milliseconds())
	if err != nil {
		return err
	}
	if inserted.RowsAffected() != 1 {
		return fail(409, "This request was already answered.")
	}
	return nil
}

func DenyOAuthCode(ctx context.Context, tx pgx.Tx, nonce string) error {
	return consumeOAuthDecision(ctx, tx, nonce, time.Now().UnixMilli())
}

func validOAuthScopes(requested, allowed []string) bool {
	if len(requested) == 0 || len(requested) > len(allowed) {
		return false
	}
	for i, scope := range requested {
		if !slices.Contains(allowed, scope) || slices.Contains(requested[:i], scope) {
			return false
		}
	}
	return true
}

// Reserve a revocable, quota-counted connection for just the code lifetime.
// No usable bearer exists until the verifier is presented at the token endpoint.
func IssueOAuthCode(ctx context.Context, tx pgx.Tx, slug, user, clientID, redirectURI, resource, challenge string, scopes []string, nonce string) (string, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if clientID != oauthClientID || redirectURI != oauthRedirect || resource != oauthResource || !validToken.MatchString(challenge) || err != nil || len(raw) != sha256.Size || !validOAuthScopes(scopes, oauthScopes) {
		return "", fail(400, "Invalid authorization request.")
	}
	now := time.Now().UnixMilli()
	if err := checkIssuance(ctx, tx, slug, user, now); err != nil {
		return "", err
	}
	if err := consumeOAuthDecision(ctx, tx, nonce, now); err != nil {
		return "", err
	}
	id, code := uuid.NewString(), opaque()
	_, err = tx.Exec(ctx, `INSERT INTO overline.developer_keys(workspace,issuer,id,name,token_hash,scopes,created,expires,client,oauth_access_expires)
 VALUES($1,$2,$3,'pninefive OpenAI',$4,$5,$6,$7,'mcp',$7)`, slug, user, id, digest(opaque()), scopes, now, now+time.Minute.Milliseconds())
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.oauth_tickets(token_hash,workspace,key_id,client_id,resource,redirect_uri,challenge,generation,expires)
 VALUES($1,$2,$3,$4,$5,$6,$7,0,$8)`, digest(code), slug, id, clientID, resource, redirectURI, challenge, now+oauthFamilyLife.Milliseconds())
	if err != nil {
		return "", err
	}
	if err = postgres.AuditDeveloper(ctx, tx, slug, id, "OAuth grant approved", now); err != nil {
		return "", err
	}
	return code, nil
}

func oauthTokenForm(w http.ResponseWriter, r *http.Request) url.Values {
	w.Header().Set("Pragma", "no-cache")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		apihttp.JSON(w, 405, object{"error": "invalid_request"})
		return nil
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" || r.URL.RawQuery != "" || len(r.Header.Values("Content-Type")) != 1 {
		apihttp.JSON(w, 400, object{"error": "invalid_request"})
		return nil
	}
	body, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
	form, err := url.ParseQuery(string(body))
	if readErr != nil || err != nil {
		apihttp.JSON(w, 400, object{"error": "invalid_request"})
		return nil
	}
	for _, values := range form {
		if len(values) != 1 {
			apihttp.JSON(w, 400, object{"error": "invalid_request"})
			return nil
		}
	}
	if form.Get("client_id") != oauthClientID || form.Has("client_secret") || form.Has("client_assertion") || len(r.Header.Values("Authorization")) != 0 {
		apihttp.JSON(w, 400, object{"error": "invalid_client"})
		return nil
	}
	return form
}

func OAuthToken(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	form := oauthTokenForm(w, r)
	if form == nil {
		return
	}
	invalid := func(code string) { apihttp.JSON(w, 400, object{"error": code}) }
	if (form.Has("resource") || form.Get("grant_type") == "authorization_code") && form.Get("resource") != oauthResource {
		invalid("invalid_target")
		return
	}
	if form.Has("redirect_uri") && form.Get("redirect_uri") != oauthRedirect {
		invalid("invalid_grant")
		return
	}
	var ticket string
	var challenge *string
	switch form.Get("grant_type") {
	case "authorization_code":
		ticket = form.Get("code")
		verifier := form.Get("code_verifier")
		if !validToken.MatchString(ticket) || !oauthVerifier.MatchString(verifier) || form.Has("refresh_token") {
			invalid("invalid_grant")
			return
		}
		sum := sha256.Sum256([]byte(verifier))
		encoded := base64.RawURLEncoding.EncodeToString(sum[:])
		challenge = &encoded
	case "refresh_token":
		ticket = form.Get("refresh_token")
		raw, ok := strings.CutPrefix(ticket, "dbr_")
		if !ok || !validToken.MatchString(raw) || form.Has("code") || form.Has("code_verifier") {
			invalid("invalid_grant")
			return
		}
	default:
		invalid("unsupported_grant_type")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var out object
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		out, err = exchangeOAuthTicket(ctx, tx, digest(ticket), challenge, form)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows), err == nil && out == nil:
		invalid("invalid_grant")
	case errors.Is(err, errOAuthScope):
		invalid("invalid_scope")
	case err != nil:
		apihttp.JSON(w, 500, object{"error": "server_error"})
	default:
		apihttp.JSON(w, 200, out)
	}
}

var errOAuthScope = errors.New("invalid OAuth scope")

func exchangeOAuthTicket(ctx context.Context, tx pgx.Tx, hash string, challenge *string, form url.Values) (object, error) {
	var slug, id string
	var scopes []string
	var created, expiry int64
	var generation int
	var spent bool
	// Lock the ticket and its stable connection. A code must match S256 and a
	// refresh token must have a NULL challenge. No match can consume a different type.
	err := tx.QueryRow(ctx, `SELECT k.workspace,k.id,k.scopes,k.created,LEAST(k.expires,t.expires),t.generation,t.spent
 FROM overline.oauth_tickets t JOIN overline.developer_keys k ON k.workspace=t.workspace AND k.id=t.key_id
 JOIN overline.app_users u ON u.id=k.issuer
 WHERE t.token_hash=$1 AND t.client_id=$2 AND t.resource=$3 AND t.redirect_uri=$4
 AND t.challenge IS NOT DISTINCT FROM $5 AND k.oauth_access_expires IS NOT NULL AND k.client='mcp'
 AND k.revoked IS NULL AND NOT u.suspended
 AND EXISTS (SELECT 1 FROM overline.app_members m WHERE m.workspace=k.workspace AND m.user_id=k.issuer)
 FOR UPDATE OF k,t`, hash, oauthClientID, oauthResource, oauthRedirect, challenge).Scan(&slug, &id, &scopes, &created, &expiry, &generation, &spent)
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	absolute := created + oauthFamilyLife.Milliseconds()
	if generation > 0 {
		// An administrative shortening of the grant cannot be undone by refreshing.
		absolute = min(absolute, expiry)
	}
	seconds := min(int64(oauthAccessLife/time.Second), (absolute-now)/1000)
	if now >= expiry || seconds <= 0 || !validOAuthScopes(scopes, oauthScopes) {
		return nil, pgx.ErrNoRows
	}
	if spent || generation >= 2048 {
		// Return nil so the revocation commits, then report invalid_grant.
		if _, err = tx.Exec(ctx, "UPDATE overline.developer_keys SET revoked=$3 WHERE workspace=$1 AND id=$2", slug, id, now); err != nil {
			return nil, err
		}
		return nil, postgres.AuditDeveloper(ctx, tx, slug, id, "OAuth family revoked", now)
	}
	if form.Has("scope") {
		requested := strings.Split(form.Get("scope"), " ")
		if len(requested) != len(scopes) || !validOAuthScopes(requested, scopes) {
			return nil, errOAuthScope
		}
	}
	access, refresh := "dbo_"+opaque(), "dbr_"+opaque()
	if _, err = tx.Exec(ctx, "UPDATE overline.oauth_tickets SET spent=true WHERE token_hash=$1", hash); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.oauth_tickets(token_hash,workspace,key_id,client_id,resource,redirect_uri,generation,expires)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, digest(refresh), slug, id, oauthClientID, oauthResource, oauthRedirect, generation+1, absolute)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE overline.developer_keys SET token_hash=$3,expires=$4,oauth_access_expires=$5
 WHERE workspace=$1 AND id=$2 AND revoked IS NULL`, slug, id, digest(access), absolute, now+seconds*1000)
	if err != nil {
		return nil, err
	}
	if err = postgres.AuditDeveloper(ctx, tx, slug, id, "OAuth token issued", now); err != nil {
		return nil, err
	}
	return object{"access_token": access, "token_type": "Bearer", "refresh_token": refresh, "expires_in": seconds, "scope": strings.Join(scopes, " ")}, nil
}

func OAuthRevoke(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) {
	form := oauthTokenForm(w, r)
	if form == nil {
		return
	}
	token := form.Get("token")
	if token == "" {
		apihttp.JSON(w, 400, object{"error": "invalid_request"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var slug, id string
		now := time.Now().UnixMilli()
		err := tx.QueryRow(ctx, `UPDATE overline.developer_keys k SET revoked=$1
  WHERE k.revoked IS NULL AND k.client='mcp' AND k.oauth_access_expires IS NOT NULL
  AND (k.token_hash=$2 OR EXISTS (SELECT 1 FROM overline.oauth_tickets t
   WHERE t.token_hash=$2 AND t.workspace=k.workspace AND t.key_id=k.id AND t.generation>0 AND t.client_id=$3))
  RETURNING k.workspace,k.id`, now, digest(token), oauthClientID).Scan(&slug, &id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return postgres.AuditDeveloper(ctx, tx, slug, id, "OAuth grant revoked", now)
	})
	if err != nil {
		apihttp.JSON(w, 500, object{"error": "server_error"})
		return
	}
	apihttp.JSON(w, 200, object{})
}
