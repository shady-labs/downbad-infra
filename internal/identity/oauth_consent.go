package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/brand"
)

//go:embed oauth_consent.html
var consentHTML string

//go:embed oauth.css
var consentCSS string

var consentPage = template.Must(template.New("oauth").Parse(consentHTML))

func parseConsentQuery(raw string) (url.Values, []string, error) {
	invalid := fail(400, "Invalid connection request. Restart from ChatGPT.")
	if len(raw) > 8192 {
		return nil, nil, invalid
	}
	q, err := url.ParseQuery(raw)
	if err != nil || q.Get("client_id") != oauthClientID || q.Get("redirect_uri") != oauthRedirect ||
		q.Get("resource") != oauthResource || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || !validToken.MatchString(q.Get("code_challenge")) ||
		len(q.Get("state")) == 0 || len(q.Get("state")) > 2048 {
		return nil, nil, invalid
	}
	for _, v := range q {
		if len(v) != 1 || strings.ContainsAny(v[0], "\x00\r\n") {
			return nil, nil, invalid
		}
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(q.Get("code_challenge")); err != nil {
		return nil, nil, invalid
	}
	scopes := strings.Split(q.Get("scope"), " ")
	if !q.Has("scope") {
		scopes = []string{"monitors:read"}
	}
	if !validOAuthScopes(scopes, oauthScopes) {
		return q, nil, fail(400, "Only read access is available.")
	}
	return q, scopes, nil
}

// Bind each decision to this session, project and exact OAuth request. A fresh
// session or project switch requires a new review even in another open tab.
func consentProof(token, user, slug, query, nonce, expiry string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte(strings.Join([]string{"pninefive.openai.v1", user, slug, query, nonce, expiry}, "\x00")))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func renderConsent(w http.ResponseWriter, data object) error {
	return consentResponse(w, http.StatusOK, data)
}

func consentResponse(w http.ResponseWriter, status int, data object) error {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	return consentPage.Execute(w, data)
}

func (h *handler) oauthConsent(w http.ResponseWriter, r *http.Request, token string) error {
	if h.origin != brand.Public || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("X-Downbad-Workspace")) != 0 {
		return missing
	}
	if r.URL.EscapedPath() == "/app/auth/oauth/style.css" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, err := io.WriteString(w, consentCSS)
		return err
	}
	if r.URL.EscapedPath() != oauthAuthorizePath || (r.Method != "GET" && r.Method != "POST") {
		return missing
	}
	q, scopes, err := parseConsentQuery(r.URL.RawQuery)
	if err != nil && q != nil && r.Method == "GET" {
		result := url.Values{"error": {"invalid_scope"}, "iss": {oauthIssuer}, "state": {q.Get("state")}}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, oauthRedirect+"?"+result.Encode(), http.StatusFound)
		return nil
	}
	if err != nil {
		return err
	}
	ctx := r.Context()
	project, err := h.workspace(ctx, token)
	if errors.Is(err, signedOut) && r.Method == "GET" {
		return renderConsent(w, nil)
	}
	if err != nil {
		return err
	}
	user, slug := project["userId"].(string), project["slug"].(string)
	if r.Method == "GET" {
		nonce, expiry := opaque(), strconv.FormatInt(time.Now().Add(5*time.Minute).Unix(), 10)
		var labels []string
		for _, scope := range scopes {
			labels = append(labels, strings.TrimSuffix(scope, ":read"))
		}
		return renderConsent(w, object{"Project": project, "Scopes": strings.Join(labels, ", "), "Nonce": nonce, "Expiry": expiry, "Proof": consentProof(token, user, slug, q.Encode(), nonce, expiry)})
	}
	form, err := consentDecision(w, r)
	if err != nil {
		return err
	}
	nonce := form.Get("nonce")
	proof := consentProof(token, user, slug, q.Encode(), nonce, form.Get("expiry"))
	if !hmac.Equal([]byte(form.Get("proof")), []byte(proof)) {
		return fail(403, "Session or project changed. Restart from ChatGPT.")
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var ok bool
	err = tx.QueryRow(ctx, `SELECT true FROM overline.app_sessions WHERE token_hash=$1 AND workspace=$2 AND user_id=$3 AND expires>$4 FOR SHARE`, digest(token), slug, user, time.Now().UnixMilli()).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return signedOut
	}
	if err != nil {
		return err
	}
	result := url.Values{"state": {q.Get("state")}, "iss": {oauthIssuer}}
	if form.Get("decision") == "allow" {
		code, err := IssueOAuthCode(ctx, tx, slug, user, oauthClientID, oauthRedirect, oauthResource, q.Get("code_challenge"), scopes, nonce)
		if err != nil {
			return err
		}
		result.Set("code", code)
	} else {
		if err := DenyOAuthCode(ctx, tx, nonce); err != nil {
			return err
		}
		result.Set("error", "access_denied")
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// The dashboard limits form-action to self, including POST redirects.
	// Complete with a separate navigation to the single registered callback.
	return renderConsent(w, object{"Callback": oauthRedirect + "?" + result.Encode()})
}

func consentDecision(w http.ResponseWriter, r *http.Request) (url.Values, error) {
	invalid := fail(400, "Invalid or expired decision. Restart from ChatGPT.")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		return nil, invalid
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil {
		return nil, invalid
	}
	form, err := url.ParseQuery(string(data))
	if err != nil || len(form) != 4 || !validToken.MatchString(form.Get("nonce")) || (form.Get("decision") != "allow" && form.Get("decision") != "deny") {
		return nil, invalid
	}
	for _, v := range form {
		if len(v) != 1 {
			return nil, invalid
		}
	}
	expires, err := strconv.ParseInt(form.Get("expiry"), 10, 64)
	if err != nil || expires <= time.Now().Unix() {
		return nil, invalid
	}
	return form, nil
}
