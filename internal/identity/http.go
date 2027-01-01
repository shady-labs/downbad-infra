// Package identity serves the browser-facing passkey, workspace and administrator API.
package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/brand"
	"github.com/shady-labs/cockblock-api/internal/features"
	"github.com/shady-labs/cockblock-api/internal/githubimport"
)

const sessionLife = 7 * 24 * time.Hour
const challengeLife = 5 * time.Minute

var validToken = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)
var signedOut = fail(401, "Sign in to continue.")
var missing = fail(404, "Resource not found.")

type object = map[string]any
type failure struct {
	status  int
	message string
}

func (e *failure) Error() string         { return e.message }
func fail(code int, msg string) *failure { return &failure{code, msg} }

type handler struct {
	pool                               *pgxpool.Pool
	origin, sessionName, challengeName string
	secure, vercel, scheduled          bool
	web, original, related             *webauthn.WebAuthn
	github                             githubLogin
	dashboard                          func(http.ResponseWriter, *http.Request, string)
}

func New(pool *pgxpool.Pool, origin string, dashboard func(http.ResponseWriter, *http.Request, string)) (http.Handler, error) {
	vercel := os.Getenv("VERCEL") != ""
	if origin == "" && !vercel {
		origin = "http://localhost:3000"
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "localhost")) {
		return nil, errors.New("set OVERLINE_APP_ORIGIN to an HTTPS origin or local development origin")
	}
	origin = u.Scheme + "://" + strings.ToLower(u.Host)
	web, err := passkeyServer(strings.ToLower(u.Hostname()), origin)
	if err != nil {
		return nil, err
	}
	prefix := "overline-"
	if u.Scheme == "https" {
		prefix = "__Host-overline-"
	}
	primary := &handler{
		pool: pool, origin: origin, web: web, dashboard: dashboard,
		sessionName: prefix + "session", challengeName: prefix + "challenge",
		secure: u.Scheme == "https", vercel: vercel, scheduled: os.Getenv("OVERLINE_TICK_SECRET") != "",
		github: githubLoginProvider(),
	}
	if origin != brand.Pilot {
		return primary, nil
	}
	// New credentials use the public RP. Keep both old-RP prompt origins explicit.
	// The original RP publishes the related-origin opt-in at /.well-known/webauthn.
	public := *primary
	public.origin = brand.Public
	public.original = primary.web
	public.related, err = passkeyServer(primary.web.Config.RPID, brand.Public)
	if err != nil {
		return nil, err
	}
	public.web, err = passkeyServer(strings.TrimPrefix(brand.Public, "https://"), brand.Public)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == brand.Public {
			public.ServeHTTP(w, r)
			return
		}
		primary.ServeHTTP(w, r)
	}), nil
}

func opaque() string {
	var data [32]byte
	rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func cookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || !validToken.MatchString(c.Value) {
		return ""
	}
	return c.Value
}

func (h *handler) setCookie(w http.ResponseWriter, name, token string, life time.Duration) {
	c := &http.Cookie{Name: name, Value: token, Path: "/", Secure: h.secure, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(life / time.Second)}
	if token == "" {
		c.MaxAge = -1
		c.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, c)
}

func requestBody(r *http.Request, limit int64) ([]byte, error) {
	if strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]) != "application/json" {
		return []byte("{}"), nil
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, fail(400, "Enter valid data.")
	}
	if int64(len(data)) > limit {
		return nil, fail(413, "The request is too large.")
	}
	if len(data) == 0 {
		return []byte("{}"), nil
	}
	data = bytes.TrimSpace(data)
	if !json.Valid(data) || (data[0] != '{' && data[0] != '[') {
		return nil, fail(400, "Enter valid data.")
	}
	return data, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method != "GET" && r.Method != "HEAD" && (len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != h.origin) {
		apihttp.DashboardJSON(w, 403, object{"error": "Open the pninefive interface to make this request."})
		return
	}
	timeout := 15 * time.Second
	if r.URL.Path == "/app/api/github" {
		timeout = 40 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	r = r.WithContext(ctx)
	path := strings.TrimSuffix(r.URL.EscapedPath(), "/")
	token := cookie(r, h.sessionName)
	var err error
	switch {
	case strings.HasPrefix(r.URL.EscapedPath(), "/app/auth/oauth/"):
		err = h.oauthConsent(w, r, token)
		var problem *failure
		if errors.As(err, &problem) && problem.status != 404 {
			err = consentResponse(w, problem.status, object{"Problem": problem.message})
		}
	case path == "/app/api/email-verification":
		err = h.confirmEmail(w, r)
	case path == invitationPath:
		err = h.invitation(w, r, token)
	case path == "/app/api/community-probes":
		err = h.communityApplication(w, r, token)
	case path == "/app/api/community-offers":
		err = h.communityOffer(w, r, token)
	case strings.HasPrefix(path, "/app/api/") || path == "/app/api":
		var workspace object
		workspace, err = h.workspace(ctx, token)
		if err == nil {
			// A tab can outlive a change to the workspace selected by its cookie.
			// Always derive scope from the session. Older clients omit the assertion.
			if expected := r.Header.Values("X-Downbad-Workspace"); len(expected) != 0 && (len(expected) != 1 || expected[0] != workspace["slug"]) {
				err = fail(403, "Workspace changed. Reload before continuing.")
				break
			}
			if strings.HasPrefix(path, "/app/api/email-alerts") && len(r.Header.Values("X-Downbad-Workspace")) != 1 {
				err = fail(403, "Reload the workspace before managing email alerts.")
				break
			}
			if path == "/app/api/github" {
				if len(r.Header.Values("X-Downbad-Workspace")) != 1 || len(r.Header.Values("Authorization")) != 0 || r.Method != "POST" || r.Header.Get("Origin") != brand.Public {
					err = fail(403, "Use the pninefive dashboard.")
					break
				}
				githubimport.Serve(w, r, h.pool, workspace["slug"].(string), workspace["userId"].(string), digest(token))
				return
			}
			if path == "/app/api/monitors" || strings.HasPrefix(path, "/app/api/monitors/") {
				features.ServeDashboardMonitors(w, r, h.pool, workspace["slug"].(string), workspace["userId"].(string))
				return
			}
			if path == "/app/api/findings" || strings.HasPrefix(path, "/app/api/findings/") ||
				path == "/app/api/baselines" || path == "/app/api/security-notifications" || path == "/app/api/monitor-security" || path == "/app/api/community-opt-in" {
				if len(r.Header.Values("X-Downbad-Workspace")) != 1 || len(r.Header.Values("Authorization")) != 0 {
					err = fail(403, "Use the current workspace session for findings.")
					break
				}
				features.ServeFindings(w, r, h.pool, workspace["slug"].(string), "user:"+workspace["userId"].(string))
				return
			}
			if path == "/app/api/assets" && (len(r.Header.Values("X-Downbad-Workspace")) != 1 || len(r.Header.Values("Authorization")) != 0) {
				err = fail(403, "Use the current workspace session for inventory.")
				break
			}
			if path == "/app/api/links" && r.Method == http.MethodPost && len(r.Header.Values("X-Downbad-Workspace")) != 1 {
				err = fail(403, "Reload the workspace before updating links.")
				break
			}
			if path == organizationsPath {
				if err = sessionWrite(r, workspace["slug"].(string)); err == nil {
					err = h.createOrganization(w, r, workspace["userId"].(string))
				}
				break
			}
			if path == organizationPath || strings.HasPrefix(path, organizationPath+"/") {
				err = h.organization(w, r, path, workspace["slug"].(string), workspace["userId"].(string))
				break
			}
			if path == developerPath || strings.HasPrefix(path, developerPath+"/") {
				err = h.developers(w, r, path, workspace["slug"].(string), workspace["userId"].(string))
				break
			}
			if r.Method == "GET" && path == "/app/api/workspace" {
				apihttp.JSON(w, 200, workspace)
				return
			}
			h.dashboard(w, r, workspace["slug"].(string))
			return
		}
		if errors.Is(err, signedOut) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="overline"`)
			apihttp.JSON(w, 401, object{"error": err.Error()})
			return
		}
	case strings.HasPrefix(path, "/app/auth/"):
		err = h.auth(w, r, token, path)
	case path == "/admin" || strings.HasPrefix(path, "/admin/"):
		err = h.admin(w, r, token, path)
	default:
		err = missing
	}
	if err == nil {
		return
	}
	var problem *failure
	if !errors.As(err, &problem) {
		problem = fail(500, "The account service is unavailable. Try again.")
	}
	if strings.HasPrefix(path, "/admin/workspace/") && (problem.status == 401 || problem.status == 403) {
		w.Header().Set("X-Visit-Ended", "1")
	}
	if path == "/admin" && (r.Method == "GET" || r.Method == "HEAD") && problem.status == 401 {
		w.Header().Set("Location", "/app?admin-login")
		w.Header().Set("Vary", "Accept")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; object-src 'none'")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		body := "Found. Redirecting to /app?admin-login"
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			body = `<p>Found. Redirecting to <a href="/app?admin-login">/app?admin-login</a></p>`
		}
		w.WriteHeader(http.StatusFound)
		if r.Method != "HEAD" {
			_, _ = io.WriteString(w, body)
		}
		return
	}
	apihttp.DashboardJSON(w, problem.status, object{"error": problem.message})
}

func (h *handler) auth(w http.ResponseWriter, r *http.Request, token, path string) error {
	ctx := r.Context()
	if path == "/app/auth/session" && (r.Method == "GET" || r.Method == "HEAD") {
		session, err := h.session(ctx, token)
		if err != nil {
			return err
		}
		apihttp.DashboardJSON(w, 200, session)
		return nil
	}
	if r.Method != "POST" {
		return missing
	}
	data, err := requestBody(r, 32768)
	if err != nil {
		return err
	}
	switch path {
	case "/app/auth/github/start", "/app/auth/github/finish", "/app/auth/github/create", "/app/auth/github/unlink":
		return h.githubAuth(w, r, token, strings.TrimPrefix(path, "/app/auth/github/"), data)
	case "/app/auth/email/request", "/app/auth/email/preview", "/app/auth/email/use", "/app/auth/email/add", "/app/auth/email/remove":
		return h.emailAuth(w, r, token, strings.TrimPrefix(path, "/app/auth/email/"), data)
	case "/app/auth/passkeys/first", "/app/auth/passkeys/window-options", "/app/auth/passkeys/label", "/app/auth/passkeys/list", "/app/auth/passkeys/options", "/app/auth/passkeys/register", "/app/auth/passkeys/verify":
		return h.backup(w, r, token, strings.TrimPrefix(path, "/app/auth/passkeys/"), data)
	case "/app/auth/sign-out":
		if token != "" {
			if _, err = h.pool.Exec(ctx, "DELETE FROM overline.app_sessions WHERE token_hash=$1", digest(token)); err != nil {
				return err
			}
		}
		h.setCookie(w, h.sessionName, "", 0)
		h.setCookie(w, h.challengeName, "", 0)
		apihttp.DashboardJSON(w, 204, nil)
	case "/app/auth/workspace/link", "/app/auth/workspace/select":
		slug, err := h.changeWorkspace(ctx, token, data, path == "/app/auth/workspace/link")
		if err != nil {
			return err
		}
		apihttp.DashboardJSON(w, 200, object{"slug": slug})
	case "/app/auth/register/options":
		return h.registrationOptions(w, r, data)
	case "/app/auth/login/options":
		return h.loginOptions(w, r, h.web)
	case "/app/auth/login/window-options":
		if h.original == nil {
			return missing
		}
		return h.loginOptions(w, r, h.original)
	case "/app/auth/login/original-options":
		if h.related == nil {
			return missing
		}
		return h.loginOptions(w, r, h.related)
	case "/app/auth/register/verify", "/app/auth/login/verify":
		return h.verify(w, r, data, strings.Split(path, "/")[3], token)
	default:
		return missing
	}
	return nil
}
