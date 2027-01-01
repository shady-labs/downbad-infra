package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/brand"
)

// GitHub sign-in uses its own OAuth App with no scopes: it reads only the
// user's numeric ID and login. It is unrelated to the import GitHub App, whose
// installation grants no account access. Accounts are never matched by email;
// an existing account connects GitHub from its settings.
const githubRedirect = brand.Public + "/app?sign-in=github"

var githubLoginPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)

type githubIdentity struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type githubLogin interface {
	authURL(state, challenge string) string
	identify(ctx context.Context, code, verifier string) (githubIdentity, error)
}

// Replaced in tests. Returns nil unless both OAuth App values are set.
var githubLoginProvider = func() githubLogin {
	id := strings.TrimSpace(os.Getenv("PNINEFIVE_GITHUB_LOGIN_CLIENT_ID"))
	secret := strings.TrimSpace(os.Getenv("PNINEFIVE_GITHUB_LOGIN_CLIENT_SECRET"))
	if id == "" || secret == "" || strings.ContainsAny(id+secret, "\r\n&=") {
		return nil
	}
	return githubOAuth{id: id, secret: secret, client: &http.Client{Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type githubOAuth struct {
	id, secret string
	client     *http.Client
}

func (g githubOAuth) authURL(state, challenge string) string {
	q := url.Values{"client_id": {g.id}, "redirect_uri": {githubRedirect}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "allow_signup": {"true"}}
	return "https://github.com/login/oauth/authorize?" + q.Encode()
}

// The access token is used once to read the ID and then dropped.
func (g githubOAuth) identify(ctx context.Context, code, verifier string) (githubIdentity, error) {
	refused := fail(400, "GitHub didn’t confirm this sign-in. Try again.")
	form := url.Values{"client_id": {g.id}, "client_secret": {g.secret}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {githubRedirect}}
	var token struct {
		Access string `json:"access_token"`
	}
	if err := g.call(ctx, http.MethodPost, "https://github.com/login/oauth/access_token", "", form, &token); err != nil || token.Access == "" {
		return githubIdentity{}, refused
	}
	var user githubIdentity
	if err := g.call(ctx, http.MethodGet, "https://api.github.com/user", token.Access, nil, &user); err != nil {
		return githubIdentity{}, fail(503, "GitHub is unavailable. Try again.")
	}
	if user.ID <= 0 || !githubLoginPattern.MatchString(user.Login) {
		return githubIdentity{}, refused
	}
	return user, nil
}

func (g githubOAuth) call(ctx context.Context, method, target, token string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = bytes.NewReader([]byte(form.Encode()))
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "pninefive-sign-in")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	res, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("github status")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(out)
}

type githubState struct {
	Verifier string `json:"verifier"`
	// Set when a signed-in user connects GitHub; the session must still match.
	Session string `json:"session,omitempty"`
	User    string `json:"user,omitempty"`
}

// Only the canonical site can receive the registered redirect, so only it
// starts or finishes a round trip.
func (h *handler) githubAvailable() bool {
	return h.github != nil && h.origin == brand.Public
}

// A same-origin GET carries no Origin header, so on the dual-site deployment it
// reaches the legacy handler. Report the option there too; the pages hide it
// on the legacy site.
func (h *handler) githubOffered() bool {
	return h.github != nil && (h.origin == brand.Public || h.origin == brand.Pilot)
}

func (h *handler) githubAuth(w http.ResponseWriter, r *http.Request, token, step string, data []byte) error {
	if !h.githubAvailable() {
		return missing
	}
	switch step {
	case "start":
		return h.startGitHub(w, r, token, data)
	case "finish":
		return h.finishGitHub(w, r, token, data)
	case "create":
		return h.createGitHubAccount(w, r, token, data)
	case "unlink":
		return h.unlinkGitHub(w, r, token)
	default:
		return missing
	}
}

func (h *handler) startGitHub(w http.ResponseWriter, r *http.Request, token string, data []byte) error {
	var input struct{ Connect bool }
	_ = json.Unmarshal(data, &input)
	state := githubState{Verifier: opaque() + opaque()}
	if input.Connect {
		user, err := sessionUser(r.Context(), h.pool, token)
		if err != nil {
			return err
		}
		state.Session, state.User = digest(token), user
	}
	sum := sha256.Sum256([]byte(state.Verifier))
	nonce := opaque()
	return h.issueChallenge(w, r, "github", nonce,
		object{"url": h.github.authURL(nonce, base64.RawURLEncoding.EncodeToString(sum[:]))}, state)
}

// The challenge is consumed before GitHub is asked, so a code can't be replayed
// against it. A new identity becomes a short signup challenge instead.
func (h *handler) finishGitHub(w http.ResponseWriter, r *http.Request, prior string, data []byte) error {
	var input struct{ Code, State string }
	expired := fail(400, "This GitHub sign-in expired. Start again.")
	if json.Unmarshal(data, &input) != nil || !validToken.MatchString(input.State) || input.Code == "" || len(input.Code) > 256 {
		return expired
	}
	ctx := r.Context()
	var state githubState
	err := h.pool.QueryRow(ctx, `DELETE FROM overline.app_challenges WHERE token_hash=$1 AND kind='github' AND challenge=$2 AND expires>$3
  RETURNING context`, digest(cookie(r, h.challengeName)), input.State, time.Now().UnixMilli()).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return expired
	}
	if err != nil {
		return err
	}
	who, err := h.github.identify(ctx, input.Code, state.Verifier)
	if err != nil {
		return err
	}
	if state.User != "" {
		h.setCookie(w, h.challengeName, "", 0)
		return h.connectGitHub(w, r, prior, state, who)
	}
	token := opaque()
	var suggest, found bool
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var user string
		var signedIn *int64
		var suspended, passkeys bool
		err := tx.QueryRow(ctx, `SELECT g.user_id,g.signed_in,u.suspended,EXISTS(SELECT 1 FROM overline.app_passkeys p WHERE p.user_id=g.user_id)
   FROM overline.app_github_accounts g JOIN overline.app_users u ON u.id=g.user_id WHERE g.github_id=$1 FOR UPDATE OF g,u`, who.ID).
			Scan(&user, &signedIn, &suspended, &passkeys)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if suspended {
			return fail(403, "Account access is suspended.")
		}
		found, suggest = true, !passkeys && signedIn == nil
		member, err := memberWorkspace(ctx, tx, user, prior)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE overline.app_github_accounts SET signed_in=$2,login=$3 WHERE user_id=$1`, user, time.Now().UnixMilli(), who.Login); err != nil {
			return err
		}
		return insertSession(ctx, tx, user, member, prior, token, "github")
	})
	if err != nil {
		return err
	}
	if !found {
		return h.issueChallenge(w, r, "github_signup", opaque(), object{"ok": true, "purpose": "sign-up", "login": who.Login}, who)
	}
	h.setCookie(w, h.challengeName, "", 0)
	h.setCookie(w, h.sessionName, token, sessionLife)
	apihttp.DashboardJSON(w, 200, object{"ok": true, "purpose": "sign-in", "login": who.Login, "suggestPasskey": suggest})
	return nil
}

func (h *handler) connectGitHub(w http.ResponseWriter, r *http.Request, token string, state githubState, who githubIdentity) error {
	if token == "" || digest(token) != state.Session {
		return fail(401, "Sign in again to connect GitHub.")
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		user, err := sessionUser(ctx, tx, token)
		if err != nil || user != state.User {
			return signedOut
		}
		var owner string
		err = tx.QueryRow(ctx, `SELECT user_id FROM overline.app_github_accounts WHERE github_id=$1`, who.ID).Scan(&owner)
		if err == nil && owner != user {
			return fail(409, "That GitHub account is connected to another pninefive account.")
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO overline.app_github_accounts(user_id,github_id,login,linked) VALUES($1,$2,$3,$4)
   ON CONFLICT (user_id) DO UPDATE SET github_id=EXCLUDED.github_id,login=EXCLUDED.login,linked=EXCLUDED.linked,signed_in=NULL`,
			user, who.ID, who.Login, time.Now().UnixMilli())
		return err
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, object{"ok": true, "purpose": "connect", "login": who.Login})
	return nil
}

// A rejected name or username rolls back and keeps the pending identity.
func (h *handler) createGitHubAccount(w http.ResponseWriter, r *http.Request, prior string, data []byte) error {
	input, err := createInput(data)
	if err != nil {
		return err
	}
	ctx := r.Context()
	key := digest(cookie(r, h.challengeName))
	token := opaque()
	err = pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var who githubIdentity
		err := tx.QueryRow(ctx, `SELECT context FROM overline.app_challenges WHERE token_hash=$1 AND kind='github_signup' AND expires>$2 FOR UPDATE`,
			key, time.Now().UnixMilli()).Scan(&who)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(400, "This GitHub sign-in expired. Start again.")
		}
		if err != nil {
			return err
		}
		var claimed bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.app_github_accounts WHERE github_id=$1)`, who.ID).Scan(&claimed); err != nil {
			return err
		}
		if claimed {
			return fail(409, "This GitHub account already has a pninefive account. Sign in with GitHub.")
		}
		slug, created, err := newAccount(ctx, tx, input)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO overline.app_github_accounts(user_id,github_id,login,linked,signed_in) VALUES($1,$2,$3,$4,$4)`,
			input.ID, who.ID, who.Login, created); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM overline.app_challenges WHERE token_hash=$1`, key); err != nil {
			return err
		}
		return insertSession(ctx, tx, input.ID, slug, prior, token, "github")
	})
	if err != nil {
		return err
	}
	h.setCookie(w, h.challengeName, "", 0)
	h.setCookie(w, h.sessionName, token, sessionLife)
	apihttp.DashboardJSON(w, 201, object{"ok": true, "purpose": "sign-up", "suggestPasskey": true})
	return nil
}

func (h *handler) unlinkGitHub(w http.ResponseWriter, r *http.Request, token string) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		user, err := sessionUser(ctx, tx, token)
		if err != nil {
			return err
		}
		var other bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM overline.app_passkeys WHERE user_id=$1) OR EXISTS(SELECT 1 FROM overline.app_emails WHERE user_id=$1)`, user).Scan(&other)
		if err != nil {
			return err
		}
		if !other {
			return fail(409, "Save a passkey or add a sign-in email before disconnecting GitHub, or you won’t be able to sign in again.")
		}
		_, err = tx.Exec(ctx, `DELETE FROM overline.app_github_accounts WHERE user_id=$1`, user)
		return err
	})
	if err != nil {
		return err
	}
	apihttp.DashboardJSON(w, 200, object{"ok": true})
	return nil
}
