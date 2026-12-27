package community

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/postgres"
)

type fixture struct {
	*Pilot
	device    string
	keyClient ed25519.PrivateKey
	clock     time.Time
	auth      *http.Cookie
	session   string
}

func setup(t *testing.T) *fixture {
	dsn := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("needs isolated TLS fixture")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/cockblock_go_test" {
		t.Fatal("disposable loopback fixture required")
	}
	db, err := postgres.Open(t.Context(), dsn, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.CheckRuntime(t.Context()); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, signer, _ := ed25519.GenerateKey(nil)
	f := &fixture{Pilot: New(db.Pool()), clock: time.Now().Truncate(time.Second), keyClient: priv, device: b64.EncodeToString(pub)}
	f.key = signer
	f.now = func() time.Time { return f.clock }
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := f.Control(ctx, "delete"); err != nil {
			t.Error(err)
		}
		if _, err := f.pool.Exec(ctx, "UPDATE overline.community_gate SET next_at=0,refused=0"); err != nil {
			t.Error(err)
		}
	})
	return f
}
func (f *fixture) call(path string, data any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(data)
	r := httptest.NewRequest("POST", Origin+Prefix+path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "browser/") {
		r.Header.Set("Origin", Origin)
		if f.auth != nil {
			r.AddCookie(f.auth)
		}
	}
	w := httptest.NewRecorder()
	f.ServeHTTP(w, r)
	return w
}
func (f *fixture) browserStep(t *testing.T, path string, c consent, want int) view {
	t.Helper()
	if c.Session == "" {
		c.Session = f.session
	}
	w := f.call("browser/"+path, c)
	if w.Code != want {
		t.Fatalf("%s got %d want %d", path, w.Code, want)
	}
	var v view
	if want == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		if path == "redeem" {
			f.auth = w.Result().Cookies()[0]
			if !f.auth.HttpOnly || !f.auth.Secure || f.auth.SameSite != http.SameSiteStrictMode || f.auth.Path != "/" {
				t.Fatal("unsafe cookie")
			}
			f.session = v.Session
		}
	}
	return v
}
func (f *fixture) pair(t *testing.T) {
	code, err := f.Invite(t.Context(), f.device, f.clock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Invite(t.Context(), token(32), f.clock.Add(time.Hour)); err == nil {
		t.Fatal("second invite")
	}
	f.browserStep(t, "redeem", consent{Invite: code}, 200)
	f.browserStep(t, "redeem", consent{Invite: code}, 403)
	c := consent{Device: token(32), Consent: true, Policy: Policy}
	f.browserStep(t, "approve", c, 403)
	c.Device = f.device
	c.Consent = false
	f.browserStep(t, "approve", c, 403)
	c.Consent = true
	v := f.browserStep(t, "approve", c, 200)
	if v.State != "waiting" || v.LastSuccess != 0 {
		t.Fatal("pairing fabricated a result")
	}
	f.browserStep(t, "approve", c, 403)
}
func (f *fixture) sign(r request) envelope {
	raw, _ := json.Marshal(r)
	return envelope{f.device, b64.EncodeToString(raw), b64.EncodeToString(ed25519.Sign(f.keyClient, raw))}
}
func (f *fixture) poll() envelope {
	return f.sign(request{Version: 1, Type: "poll", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}})
}
func (f *fixture) result(id string) envelope {
	return f.sign(request{Version: 1, Type: "result", Device: f.device, ID: id, reading: reading{At: f.clock.Unix(), Status: 200, First: 2, Total: 4}})
}
func (f *fixture) job(t *testing.T, w *httptest.ResponseRecorder) assignment {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("job got %d", w.Code)
	}
	var e envelope
	var j assignment
	if !strict(w.Body.Bytes(), &e) {
		t.Fatal("envelope")
	}
	raw, _ := b64.DecodeString(e.Payload)
	sig, _ := b64.DecodeString(e.Signature)
	if !ed25519.Verify(f.key.Public().(ed25519.PublicKey), raw, sig) || !strict(raw, &j) || j.Device != f.device || j.Target != "p95-health" || j.Expires-j.Issued != 45 {
		t.Fatal("bad assignment")
	}
	return j
}
func TestClosedAndConsent(t *testing.T) {
	f := setup(t)
	f.browserStep(t, "status", consent{}, 404)
	if f.call("poll", f.poll()).Code != 403 {
		t.Fatal("uninvited")
	}
	code, _ := f.Invite(t.Context(), f.device, f.clock.Add(time.Hour))
	f.clock = f.clock.Add(16 * time.Minute)
	f.browserStep(t, "redeem", consent{Invite: code}, 403)
	if err := f.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	code, _ = f.Invite(t.Context(), f.device, f.clock.Add(time.Hour))
	f.browserStep(t, "redeem", consent{Invite: code}, 200)
	f.browserStep(t, "deny", consent{}, 200)
	f.browserStep(t, "status", consent{}, 401)
	f.pair(t)
	f.browserStep(t, "pause", consent{Session: token(16)}, 403)
	f.browserStep(t, "logout", consent{}, 200)
	f.browserStep(t, "pause", consent{}, 401)
}
func TestConcurrentAndExpired(t *testing.T) {
	f := setup(t)
	f.pair(t)
	env := f.poll()
	env.Signature = token(64)
	if f.call("poll", env).Code != 403 {
		t.Fatal("signature")
	}
	f.clock = f.clock.Add(-time.Minute)
	old := f.poll()
	f.clock = f.clock.Add(time.Minute)
	if f.call("poll", old).Code != 409 {
		t.Fatal("skew")
	}
	res := make(chan *httptest.ResponseRecorder, 8)
	for range 8 {
		go func() { res <- f.call("poll", f.poll()) }()
	}
	count := 0
	var job assignment
	for range 8 {
		w := <-res
		if w.Code != 204 {
			job = f.job(t, w)
			count++
		}
	}
	if count != 1 {
		t.Fatal("jobs", count)
	}
	r := f.result(job.ID)
	for range 8 {
		go func() { res <- f.call("result", r) }()
	}
	accepted := 0
	for range 8 {
		w := <-res
		if w.Code == 204 {
			accepted++
		} else if w.Code != 409 {
			t.Fatal(w.Code)
		}
	}
	if accepted != 1 {
		t.Fatal("accepted", accepted)
	}
	v := f.browserStep(t, "status", consent{}, 200)
	if v.State != "fresh" || len(v.Recent) != 1 || v.LastSuccess != f.clock.Unix() {
		t.Fatal("missing accepted result")
	}
	f.clock = f.clock.Add(299 * time.Second)
	if f.call("poll", f.poll()).Code != 204 {
		t.Fatal("rate")
	}
	f.clock = f.clock.Add(time.Second)
	job = f.job(t, f.call("poll", f.poll()))
	f.clock = f.clock.Add(46 * time.Second)
	if f.call("result", f.result(job.ID)).Code != 409 {
		t.Fatal("expired result")
	}
	f.clock = f.clock.Add(15 * time.Minute)
	if f.browserStep(t, "status", consent{}, 200).State != "stale" {
		t.Fatal("coverage gap")
	}
	f.job(t, f.call("poll", f.poll()))
	f.clock = f.clock.Add(time.Second)
	if f.call("poll", f.poll()).Code != 204 {
		t.Fatal("catch-up burst")
	}
	if err := f.Control(t.Context(), "quarantine"); err != nil {
		t.Fatal(err)
	}
	if f.call("poll", f.poll()).Code != 410 {
		t.Fatal("quarantined")
	}
	f.browserStep(t, "resume", consent{}, 409)
	f.browserStep(t, "delete", consent{}, 200)
	var n int
	if err := f.pool.QueryRow(t.Context(), "SELECT count(*) FROM overline.community_jobs").Scan(&n); err != nil || n != 0 {
		t.Fatal("jobs not erased")
	}
}
func TestStopControls(t *testing.T) {
	f := setup(t)
	f.pair(t)
	f.browserStep(t, "pause", consent{}, 200)
	idle := f.poll()
	if f.call("poll", idle).Code != 204 {
		t.Fatal("paused")
	}
	f.browserStep(t, "resume", consent{}, 200)
	if f.call("poll", idle).Code != 204 {
		t.Fatal("replayed idle poll")
	}
	f.clock = f.clock.Add(time.Second)
	job := f.job(t, f.call("poll", f.poll()))
	f.browserStep(t, "pause", consent{}, 200)
	f.browserStep(t, "resume", consent{}, 200)
	if f.call("result", f.result(job.ID)).Code != 409 {
		t.Fatal("cancelled")
	}
	start, end := 0, 25
	f.browserStep(t, "schedule", consent{Start: &start, End: &end}, 400)
	end = 24
	f.browserStep(t, "schedule", consent{Start: &start, End: &end}, 200)
	f.clock = f.clock.Add(5 * time.Minute)
	job = f.job(t, f.call("poll", f.poll()))
	if err := f.Control(t.Context(), "stop"); err != nil {
		t.Fatal(err)
	}
	if f.call("result", f.result(job.ID)).Code != 410 || f.call("poll", f.poll()).Code != 410 {
		t.Fatal("stop did not apply")
	}
	f.browserStep(t, "delete", consent{}, 200)
	f.pair(t)
	if f.call("poll", f.poll()).Code != 204 {
		t.Fatal("budget erased")
	}
	f.browserStep(t, "revoke", consent{}, 200)
	if f.call("poll", f.poll()).Code != 410 {
		t.Fatal("revoke")
	}
	f.clock = f.clock.Add(26 * time.Hour)
	if err := f.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.browserStep(t, "status", consent{}, 401)
}
func TestBrowserBoundary(t *testing.T) {
	for _, origin := range []string{"", "https://other.invalid"} {
		r := httptest.NewRequest("POST", Origin+Prefix+"browser/redeem", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		(&Pilot{}).ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("origin", w.Code)
		}
	}
}
