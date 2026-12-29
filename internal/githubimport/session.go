package githubimport

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
	"github.com/shady-labs/cockblock-api/internal/network"
)

type config struct {
	Provider
	cipher        cipher.AEAD
	webhook, slug string
	allowed       []string
	check         func(context.Context, string) (bool, string, string)
}

func configured() config {
	env := func(k string) string { return strings.TrimSpace(os.Getenv("PNINEFIVE_GITHUB_" + k)) }
	if env("IMPORT") != "1" || len(env("WEBHOOK_SECRET")) < 32 || !regexp.MustCompile("^[a-z0-9-]{1,100}$").MatchString(env("APP_SLUG")) {
		return config{}
	}
	key, err := base64.StdEncoding.DecodeString(env("TOKEN_KEY"))
	if err != nil || len(key) != 32 {
		return config{}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return config{}
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return config{}
	}
	provider, err := NewProvider(env("APP_ID"), env("CLIENT_ID"), env("CLIENT_SECRET"), env("PRIVATE_KEY"), "https://pninefive.xyz/app")
	if err != nil {
		return config{}
	}
	return config{provider, seal, env("WEBHOOK_SECRET"), env("APP_SLUG"), strings.Split(env("WORKSPACES"), ","), network.TemplateHealth}
}

// Only an explicit, standalone wildcard opts into all member workspaces.
func (c config) allWorkspaces() bool {
	return len(c.allowed) == 1 && c.allowed[0] == "*"
}
func (c config) enabled(workspace string) bool {
	return c.Provider != nil && workspace != "" && (c.allWorkspaces() || slices.Contains(c.allowed, workspace))
}

type input struct {
	Action, Code, State, SHA, Root, Target, ID, Name, Branch string
	Installation, Repo                                       int64
	Manual                                                   bool
}
type object = map[string]any

var invalid = errors.New("invalid")
var conflict = errors.New("conflict")
var disabled = errors.New("disabled")

func reason(e error) string {
	for _, err := range []error{invalid, conflict, disabled, ErrExpired, ErrAccess, ErrChanged, ErrRate, ErrLarge} {
		if errors.Is(e, err) {
			return err.Error()
		}
	}
	return "unavailable"
}

type session struct {
	revoked bool
	config
	ctx                       context.Context
	tx                        pgx.Tx
	workspace, actor, browser string
	cred                      Credentials
	installation              int64
	outcome                   string
	first                     *int64
}

func (s *session) seal(purpose string, v any) []byte {
	raw, _ := json.Marshal(v)
	return s.cipher.Seal(nil, nil, raw, []byte(s.workspace+"\x00"+s.actor+"\x00"+purpose))
}
func (s *session) open(purpose string, b []byte, v any) bool {
	raw, err := s.cipher.Open(nil, nil, b, []byte(s.workspace+"\x00"+s.actor+"\x00"+purpose))
	return err == nil && json.Unmarshal(raw, v) == nil
}
func opaque() string {
	var raw [32]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func Serve(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, workspace, actor, browser string) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in input
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if r.Method != "POST" || strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" || err != nil || len(raw) > 8192 || dec.Decode(&in) != nil || in.Action == "tick" || dec.Decode(new(any)) != io.EOF {
		apihttp.DashboardJSON(w, 400, object{"error": "Check the request.", "kind": "invalid"})
		return
	}
	out, err := configured().run(r.Context(), pool, workspace, actor, browser, in)
	if err != nil {
		apihttp.DashboardJSON(w, 422, object{"error": "GitHub setup could not continue.", "kind": reason(err)})
		return
	}
	apihttp.DashboardJSON(w, 200, out)
}

// Serialize each user's token rotation and disconnect with actions. The worker
// uses this same gate and never obtains authority from a webhook payload.
func (c config) run(ctx context.Context, pool *pgxpool.Pool, workspace, actor, browser string, in input) (any, error) {
	switch in.Action {
	case "status", "disconnect":
	case "connect", "callback", "accounts", "repos", "discover", "plan", "commit", "refresh", "retry", "verify", "cancel", "tick":
		if !c.enabled(workspace) {
			return nil, disabled
		}
	default:
		return nil, invalid
	}
	if in.ID != "" && uuid.Validate(in.ID) != nil {
		return nil, invalid
	}
	start := time.Now()
	ctx, count := CountRequests(ctx)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	s := session{config: c, tx: tx, ctx: ctx, workspace: workspace, actor: actor, browser: browser, outcome: "ok"}
	var ok bool
	err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,122)) FROM overline.app_members m JOIN overline.app_users u ON u.id=m.user_id
 WHERE m.workspace=$2 AND u.id=$3 AND NOT u.suspended FOR SHARE OF m,u`, workspace+":"+actor, workspace, actor).Scan(&ok)
	if err != nil || !ok {
		return nil, conflict
	}
	if in.Action != "status" && in.Action != "disconnect" && in.Action != "cancel" {
		var n int
		err = tx.QueryRow(ctx, "SELECT count(*) FROM overline.github_audit WHERE workspace=$1 AND actor=$2 AND created>$3", workspace, actor, start.Add(-time.Minute).UnixMilli()).Scan(&n)
		if err != nil {
			return nil, err
		}
		if n >= 40 {
			return nil, ErrRate
		}
	}
	out, problem := s.authorize(in)
	if tx.Conn().PgConn().TxStatus() == 'E' && problem != nil {
		return nil, problem
	}
	// Failed challenges and expired plan reviews are local, not token loss.
	if s.revoked || (errors.Is(problem, ErrExpired) && in.Action != "callback" && in.Action != "connect") {
		if _, e := tx.Exec(ctx, "DELETE FROM overline.github_connections WHERE workspace=$1 AND actor=$2", workspace, actor); e != nil {
			return nil, e
		}
	}
	if problem != nil {
		s.outcome = reason(problem)
	}
	if in.Action != "status" || problem != nil {
		_, err = tx.Exec(ctx, `INSERT INTO overline.github_audit(workspace,actor,job,action,outcome,requests,elapsed_ms,first_ms,created)
 VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9)`, workspace, actor, in.ID, in.Action, s.outcome, count(), time.Since(start).Milliseconds(), s.first, start.UnixMilli())
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, problem
}

type authorization struct{ State, Verifier string }

func (s *session) authorize(in input) (any, error) {
	var credentials, challenge []byte
	var expires int64
	ctx, tx, w, a := s.ctx, s.tx, s.workspace, s.actor
	err := tx.QueryRow(ctx, `SELECT credentials,challenge,expires,installation FROM overline.github_connections WHERE workspace=$1 AND actor=$2 FOR UPDATE`, w, a).Scan(&credentials, &challenge, &expires, &s.installation)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	status := func(connected bool) object {
		o := object{"enabled": s.enabled(w), "connected": connected, "jobs": []any{}}
		if s.enabled(w) {
			o["manage"] = "https://github.com/apps/" + s.slug + "/installations/new"
		}
		if connected && s.installation > 0 {
			o["installation"] = s.installation
		}
		return o
	}
	switch in.Action {
	case "status":
		return status(credentials != nil), nil
	case "disconnect":
		_, err = tx.Exec(ctx, "DELETE FROM overline.github_connections WHERE workspace=$1 AND actor=$2", w, a)
		return status(false), err
	case "connect":
		auth := authorization{opaque(), opaque()}
		hash := sha256.Sum256([]byte(auth.Verifier))
		_, err = tx.Exec(ctx, `INSERT INTO overline.github_connections(workspace,actor,challenge,expires) VALUES($1,$2,$3,$4)
 ON CONFLICT(workspace,actor) DO UPDATE SET challenge=excluded.challenge,expires=excluded.expires`, w, a, s.seal("oauth:"+s.browser, auth), time.Now().Add(10*time.Minute).UnixMilli())
		return object{"url": s.AuthURL(auth.State, base64.RawURLEncoding.EncodeToString(hash[:]))}, err
	case "callback":
		var auth authorization
		if expires <= time.Now().UnixMilli() || !s.open("oauth:"+s.browser, challenge, &auth) || subtle.ConstantTimeCompare([]byte(auth.State), []byte(in.State)) != 1 || len(in.Code) == 0 || len(in.Code) > 256 {
			return nil, ErrExpired
		}
		if _, err = tx.Exec(ctx, "UPDATE overline.github_connections SET challenge=NULL,expires=0 WHERE workspace=$1 AND actor=$2", w, a); err != nil {
			return nil, err
		}
		s.cred, err = s.Exchange(ctx, in.Code, auth.Verifier)
		if err != nil {
			return nil, err
		}
		var prev Credentials
		if credentials != nil && (!s.open("token", credentials, &prev) || prev.UserID != s.cred.UserID) {
			return nil, conflict
		}
		return status(true), s.saveToken()
	}
	if !s.open("token", credentials, &s.cred) {
		return nil, ErrExpired
	}
	if s.cred.Expires.Before(time.Now().Add(time.Minute)) {
		next, e := s.Refresh(ctx, s.cred)
		s.revoked = errors.Is(e, ErrAccess)
		if e != nil {
			return nil, e
		}
		if next.UserID != s.cred.UserID {
			return nil, ErrAccess
		}
		s.cred = next
		if err = s.saveToken(); err != nil {
			return nil, err
		}
	}
	return s.dispatch(in)
}
func (s *session) saveToken() error {
	_, err := s.tx.Exec(s.ctx, "UPDATE overline.github_connections SET credentials=$3 WHERE workspace=$1 AND actor=$2", s.workspace, s.actor, s.seal("token", s.cred))
	return err
}
