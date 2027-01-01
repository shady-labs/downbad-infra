// Package community runs a single voluntary measurement pilot. Its identities
// and observations have no relationship to a customer workspace.
package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/apihttp"
)

const (
	Prefix        = "/v1/community/"
	Origin        = "https://pninefive.xyz"
	Policy        = "delhi-1"
	ongoingPolicy = "delhi-ongoing-1"
	ongoingStop   = 253402300799 // sentinel for an open-ended grant, see migration 031
	browserTTL    = 48 * 3600
	inviteTTL     = 900
	cookie        = "__Host-p95pilot"
	reviewCookie  = "__Host-p95pilot-review"
	lifetime      = 45
)

type Pilot struct {
	pool                                   *pgxpool.Pool
	key                                    ed25519.PrivateKey
	now                                    func() time.Time
	lookupTXT                              func(context.Context, string) ([]string, error)
	applicationsOpen, contributorsDisabled bool
	invited                                invitedTrial
}

func New(pool *pgxpool.Pool) *Pilot {
	p := &Pilot{
		pool: pool, now: time.Now,
		applicationsOpen:     os.Getenv("P95_COMMUNITY_APPLICATIONS_OPEN") == "1",
		contributorsDisabled: os.Getenv("P95_COMMUNITY_APPLICATIONS_DISABLED") == "1",
		invited:              readInvitedTrial(os.Getenv("P95_COMMUNITY_INVITED_ACCOUNT_IDS"), os.Getenv("P95_COMMUNITY_INVITE_UNTIL"), time.Now()),
	}
	if seed, ok := decode(os.Getenv("P95_COMMUNITY_SIGNING_SEED"), ed25519.SeedSize); ok && os.Getenv("VERCEL_ENV") != "preview" {
		p.key = ed25519.NewKeyFromSeed(seed)
	}
	return p
}

type slot struct {
	guided, redeemed, promotionPending bool
	revokedAt, reviewSessionUntil      int64
	reviewSession                      string
	reviewOnly                         bool
	revision, locator, heldFrom        string
	pairUntil                          int64
	reserved, limit                    int
	enabled                            bool
	next                               int64
	device, state, session, policy     string
	expires, stop, lastPoll            int64
	start, end                         int
}

var b64 = base64.RawURLEncoding.Strict()

func decode(s string, n int) ([]byte, bool) {
	b, err := b64.DecodeString(s)
	return b, err == nil && len(b) == n && b64.EncodeToString(b) == s
}
func token(n int) string     { b := make([]byte, n); rand.Read(b); return b64.EncodeToString(b) }
func digest(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }

func strict(data []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

type response struct {
	code    int
	body    any
	session string
}

func status(code int) response { return response{code: code} }
func reply(w http.ResponseWriter, res response) {
	if res.session != "" {
		c := &http.Cookie{Name: cookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, Value: res.session, MaxAge: browserTTL}
		if v, ok := res.body.(view); ok && v.CustomerReviewOnly {
			c.Name, c.MaxAge = reviewCookie, 900
		}
		if res.session == "-" {
			c.Value = ""
			c.MaxAge = -1
		}
		http.SetCookie(w, c)
	}
	if res.code == 204 {
		w.WriteHeader(204)
		return
	}
	if res.body == nil {
		res.body = map[string]string{"error": http.StatusText(res.code)}
	}
	apihttp.JSON(w, res.code, res.body)
}

func (p *Pilot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	path := strings.TrimPrefix(r.URL.EscapedPath(), Prefix)
	browser := strings.HasPrefix(path, "browser/")
	// A key alone cannot open the pilot. Only the operator can create a slot.
	if !browser && (len(p.key) == 0 || !workerAction(path)) {
		reply(w, status(404))
		return
	}
	mimeType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Method != "POST" || r.URL.RawQuery != "" || mimeType != "application/json" || len(r.Header.Values("Authorization")) > 0 {
		reply(w, status(400))
		return
	}
	if browser {
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != Origin {
			reply(w, status(403))
			return
		}
	} else if len(r.Header.Values("Origin")) > 0 || len(r.Header.Values("Cookie")) > 0 {
		reply(w, status(403))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		reply(w, status(400))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var result response
	if browser {
		result, err = p.browser(ctx, r, strings.TrimPrefix(path, "browser/"), data)
	} else {
		result, err = p.worker(ctx, path, data)
	}
	if err != nil {
		reply(w, status(503))
		return
	}
	reply(w, result)
}

func workerAction(path string) bool {
	switch path {
	case "poll", "result", "pair", "mode", "trial-reopen", "beta-poll", "beta-result", "beta-review":
		return true
	default:
		return false
	}
}

// Serialize all transitions on the budget row, including deletion and
// revocation. Keep network I/O entirely outside these short transactions.
func (p *Pilot) locked(ctx context.Context, fn func(pgx.Tx, *slot, int64) (response, error)) (response, error) {
	var out response
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		s, err := lockSlot(ctx, tx)
		if err != nil {
			return err
		}
		out, err = fn(tx, &s, p.now().Unix())
		return err
	})
	return out, err
}
func lockSlot(ctx context.Context, tx pgx.Tx) (slot, error) {
	var s slot
	if err := tx.QueryRow(ctx, "SELECT enabled,next_at FROM overline.community_gate WHERE slot FOR UPDATE").Scan(&s.enabled, &s.next); err != nil {
		return s, err
	}
	err := tx.QueryRow(ctx, "SELECT device,state,session_id,policy,expires,stop_at,last_poll,start_hour,end_hour,guided,invite_hash IS NULL,revision::text,locator,pair_until,held_from,reserved_kib,limit_mib,promotion_pending,revoked_at,review_session_until,review_session_id FROM overline.community_host WHERE slot FOR UPDATE").Scan(&s.device, &s.state, &s.session, &s.policy, &s.expires, &s.stop, &s.lastPoll, &s.start, &s.end, &s.guided, &s.redeemed, &s.revision, &s.locator, &s.pairUntil, &s.heldFrom, &s.reserved, &s.limit, &s.promotionPending, &s.revokedAt, &s.reviewSessionUntil, &s.reviewSession)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return s, err
	}
	return s, nil
}
func cancelOpen(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE overline.community_jobs SET cancelled=true WHERE measured IS NULL AND NOT cancelled")
	return err
}
func (s slot) ongoing() bool { return s.guided && s.stop == ongoingStop }
func (s slot) acceptedPolicy() string {
	if s.ongoing() {
		return ongoingPolicy
	}
	return Policy
}
func (s slot) visibleStop() int64 {
	if s.ongoing() {
		return 0
	}
	return s.stop
}
func (s slot) sessionExpires() int64 {
	return min(s.stop+86400, s.expires-inviteTTL+browserTTL)
}
func (s *slot) window(t int64) bool {
	hour := time.Unix(t, 0).UTC().Add(330 * time.Minute).Hour()
	return hour >= s.start && hour < s.end && t < s.stop
}
func (s *slot) due(now int64) int64 {
	if !s.enabled || s.heldFrom != "" || s.state != "active" {
		return 0
	}
	t := max(s.next, now)
	for t+lifetime < s.stop && t <= now+86400 {
		if s.window(t) && s.window(t+lifetime) {
			return t
		}
		t = t - t%1800 + 1800
	}
	return 0
}
