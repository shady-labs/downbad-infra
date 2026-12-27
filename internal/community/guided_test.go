package community

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func (f *fixture) manage(t *testing.T, c adminCommand, want error) map[string]any {
	t.Helper()
	var raw []byte
	if c.Action != "" {
		raw, _ = json.Marshal(c)
	}
	var data map[string]any
	err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		var err error
		data, _, err = f.Admin(t.Context(), tx, raw)
		return err
	})
	if err != want {
		t.Fatalf("admin %s: %v, want %v", c.Action, err, want)
	}
	return data
}
func TestGuided(t *testing.T) {
	f := setup(t)
	read := func() map[string]any { return f.manage(t, adminCommand{}, nil) }
	change := func(action string) map[string]any {
		return f.manage(t, adminCommand{Action: action, Revision: read()["revision"].(string)}, nil)
	}
	c := adminCommand{Action: "invite", Revision: "empty", Stop: f.clock.Add(time.Hour).Unix()}
	f.manage(t, c, ErrInput)
	c.Confirmed = true
	v := f.manage(t, c, nil)
	f.manage(t, c, ErrTransition)
	code := v["invite"].(string)
	if read()["invite"] != nil {
		t.Fatal("secret on reread")
	}
	f.browserStep(t, "redeem", consent{Invite: code}, 200)
	f.browserStep(t, "redeem", consent{Invite: code}, 403)
	if read()["state"] != "review" {
		t.Fatal("used link still eligible for sharing")
	}
	f.browserStep(t, "approve", consent{Consent: true, Device: "unbound", Policy: Policy}, 403)
	f.browserStep(t, "connect", consent{Locator: token(32)}, 403)
	f.browserStep(t, "accept", consent{Policy: Policy}, 403)
	f.browserStep(t, "accept", consent{Consent: true, Policy: "unknown"}, 403)
	if s := f.browserStep(t, "accept", consent{Policy: Policy, Consent: true}, 200); s.State != "setup" || !s.Guided {
		t.Fatal("setup")
	}
	nonce := token(16)
	pair := func(n string, want int) {
		t.Helper()
		e := f.sign(request{Type: "pair", Version: 1, Device: f.device, Nonce: n, reading: reading{At: f.clock.Unix()}})
		if w := f.call("pair", e); w.Code != want {
			t.Fatalf("pair %d want %d", w.Code, want)
		}
	}
	pair(nonce, 204)
	connect := consent{Locator: locator(f.device, nonce)}
	if f.browserStep(t, "connect", connect, 200).State != "pairing" {
		t.Fatal("premature pairing")
	}
	pair(token(16), 204)
	f.clock = f.clock.Add(301 * time.Second)
	pair(nonce, 204)
	if f.browserStep(t, "status", consent{}, 200).State != "setup" {
		t.Fatal("expired locator")
	}
	f.browserStep(t, "connect", connect, 200)
	pair(nonce, 200)
	pair(nonce, 200)
	f.browserStep(t, "connect", connect, 403)
	if read()["state"] != "waiting" {
		t.Fatal("paired without readings")
	}
	j := f.job(t, f.call("poll", f.poll()))
	if change("pause")["state"] != "held" {
		t.Fatal("hold")
	}
	f.browserStep(t, "resume", consent{}, 409)
	if f.call("result", f.result(j.ID)).Code != 409 {
		t.Fatal("accepted after hold")
	}
	f.manage(t, adminCommand{Revision: v["revision"].(string), Action: "resume"}, ErrTransition)
	change("resume")
	f.browserStep(t, "pause", consent{}, 200)
	change("pause")
	if change("resume")["state"] != "paused" {
		t.Fatal("lost host pause")
	}
	f.browserStep(t, "resume", consent{}, 200)
	f.clock = f.clock.Add(301 * time.Second)
	j = f.job(t, f.call("poll", f.poll()))
	e := f.sign(request{Type: "result", ID: j.ID, Device: f.device, Version: 1, Limit: 128, Reserved: 320, reading: reading{At: f.clock.Unix(), Status: 503, First: 1, Total: 2}})
	if f.call("result", e).Code != 204 {
		t.Fatal("failed observation not recorded")
	}
	s := f.browserStep(t, "status", consent{}, 200)
	if s.Accepted != 1 || s.Reserved != 320 || s.Limit != 128 || s.LastSuccess != 0 || read()["failed"] != 1 {
		t.Fatal("wrong observation summary")
	}
	change("quarantine")
	pair(nonce, 410)
	change("revoke")
	if change("delete")["state"] != "empty" {
		t.Fatal("cleanup")
	}
	f.browserStep(t, "status", consent{}, 401)
}
