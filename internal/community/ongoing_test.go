package community

import (
	"crypto/ed25519"
	"testing"
	"time"
)

func (f *fixture) change(t *testing.T, action string, want error) map[string]any {
	t.Helper()
	snap := f.manage(t, adminCommand{}, nil)
	return f.manage(t, adminCommand{Action: action, Revision: snap["revision"].(string), Confirmed: action == "promote"}, want)
}

func (f *fixture) enroll(t *testing.T, skip bool) {
	t.Helper()
	data := f.manage(t, adminCommand{Action: "invite", Revision: "empty", Confirmed: true, SkipTrial: skip}, nil)
	stop := f.clock.Unix() + 86400
	policy := Policy
	if skip {
		stop = 0
		policy = ongoingPolicy
	}
	if data["ongoing"] != skip || data["stop"] != stop || data["expires"] != f.clock.Unix()+900 {
		t.Fatal("incorrect invitation")
	}
	f.change(t, "promote", ErrTransition)
	v := f.browserStep(t, "redeem", consent{Invite: data["invite"].(string)}, 200)
	if v.Ongoing != skip || v.Stop != stop {
		t.Fatal("missing terms")
	}
	bad := Policy
	if !skip {
		bad = ongoingPolicy
	}
	f.browserStep(t, "accept", consent{Policy: bad, Consent: true}, 403)
	f.browserStep(t, "accept", consent{Policy: policy}, 403)
	f.browserStep(t, "accept", consent{Policy: policy, Consent: true}, 200)
	n := token(16)
	f.browserStep(t, "connect", consent{Locator: locator(f.device, n)}, 200)
	req := f.sign(request{Type: "pair", Version: 1, Device: f.device, Nonce: n, reading: reading{At: f.clock.Unix()}})
	if f.call("pair", req).Code != 200 {
		t.Fatal("failed to bind")
	}
}

func (f *fixture) mode(t *testing.T, expected bool) {
	t.Helper()
	req := request{Type: "mode", Version: 1, Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}}
	w := f.call("mode", f.sign(req))
	var env envelope
	if w.Code != 200 || !strict(w.Body.Bytes(), &env) {
		t.Fatal("mode unavailable", w.Code)
	}
	data, _ := b64.DecodeString(env.Payload)
	sig, _ := b64.DecodeString(env.Signature)
	var m hostingMode
	if !ed25519.Verify(f.key.Public().(ed25519.PublicKey), data, sig) || !strict(data, &m) || m.Nonce != req.Nonce || m.Device != f.device || m.Version != 1 || m.Type != "mode" || m.Ongoing != expected || m.Issued != f.clock.Unix() {
		t.Fatal("invalid signed grant")
	}
	req.At -= 31
	if f.call("mode", f.sign(req)).Code != 409 || f.call("mode", f.poll()).Code != 403 {
		t.Fatal("accepted expired or wrong proof")
	}
}

func TestSkipTrial(t *testing.T) {
	f := setup(t)
	f.manage(t, adminCommand{Action: "invite", Revision: "empty", SkipTrial: true, Stop: f.clock.Unix() + 3600, Confirmed: true}, ErrInput)
	f.manage(t, adminCommand{Action: "invite", Revision: "empty", SkipTrial: true}, ErrInput)
	f.enroll(t, true)
	f.mode(t, true)
	f.change(t, "promote", ErrTransition)
	j := f.job(t, f.call("poll", f.poll()))
	if f.call("result", f.result(j.ID)).Code != 204 {
		t.Fatal("first receipt")
	}
	// Simulate a stale job using database time so this does not depend on the fixture clock.
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO overline.community_jobs(id,device,issued) VALUES ($1,$2,0)", token(16), f.device); err != nil {
		t.Fatal(err)
	}
	f.clock = f.clock.Add(49 * time.Hour)
	if err := f.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := f.manage(t, adminCommand{}, nil)["issued"]; count != 1 {
		t.Fatal("bad rolling retention", count)
	}
	f.browserStep(t, "status", consent{}, 401)
	f.mode(t, true)
	f.job(t, f.call("poll", f.poll()))
	f.change(t, "revoke", nil)
	if f.call("poll", f.poll()).Code != 410 {
		t.Fatal("revocation")
	}
	f.clock = f.clock.Add(24 * time.Hour)
	if err := f.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.manage(t, adminCommand{}, nil)["state"] != "empty" {
		t.Fatal("revoked data not cleared")
	}
}

func TestPromoteTrial(t *testing.T) {
	f := setup(t)
	f.enroll(t, false)
	yes := consent{Consent: true, Policy: ongoingPolicy}
	f.browserStep(t, "promote", yes, 409)
	f.browserStep(t, "pause", consent{}, 200)
	f.change(t, "pause", nil)
	offered := f.change(t, "promote", nil)
	if offered["promotionPending"] != true || offered["ongoing"] != false || offered["stop"] != f.clock.Unix()+86400 {
		t.Fatal("offer changed grant")
	}
	f.change(t, "promote", ErrTransition)
	f.mode(t, false)
	f.browserStep(t, "promote", consent{Session: token(16), Consent: true, Policy: ongoingPolicy}, 403)
	f.browserStep(t, "promote", consent{Consent: true, Policy: Policy}, 403)
	f.browserStep(t, "promote", consent{Policy: ongoingPolicy}, 403)
	if f.browserStep(t, "decline-promotion", consent{}, 200).PromotionPending {
		t.Fatal("decline failed")
	}
	f.browserStep(t, "promote", yes, 409)
	f.change(t, "promote", nil)
	grant := f.browserStep(t, "promote", yes, 200)
	if !grant.Ongoing || grant.State != "held" || grant.Stop != 0 || grant.PromotionPending {
		t.Fatal("wrong consent outcome")
	}
	f.mode(t, true)
	f.browserStep(t, "promote", yes, 409)
	if f.change(t, "resume", nil)["state"] != "paused" {
		t.Fatal("lost host pause")
	}
	f.browserStep(t, "resume", consent{}, 200)
	f.clock = f.clock.Add(25 * time.Hour)
	f.job(t, f.call("poll", f.poll()))
	f.browserStep(t, "revoke", consent{}, 200)
	if f.call("poll", f.poll()).Code != 410 {
		t.Fatal("host withdrawal")
	}
	f.browserStep(t, "delete", consent{}, 200)
}

func TestUnacceptedPromotionExpires(t *testing.T) {
	f := setup(t)
	f.enroll(t, false)
	f.change(t, "promote", nil)
	f.clock = f.clock.Add(24 * time.Hour)
	f.browserStep(t, "promote", consent{Consent: true, Policy: ongoingPolicy}, 409)
	if f.call("poll", f.poll()).Code != 410 {
		t.Fatal("offer extended trial")
	}
	if f.manage(t, adminCommand{}, nil)["promotionPending"] != false {
		t.Fatal("expired offer")
	}
}

func TestPromotionRequiresHostSession(t *testing.T) {
	f := setup(t)
	f.enroll(t, false)
	if f.manage(t, adminCommand{}, nil)["canPromote"] != true {
		t.Fatal("live trial not eligible")
	}
	f.change(t, "promote", nil)
	f.browserStep(t, "logout", consent{}, 200)
	snap := f.manage(t, adminCommand{}, nil)
	if snap["canPromote"] != false || snap["promotionPending"] != false {
		t.Fatal("inactive session eligible")
	}
	f.change(t, "promote", ErrTransition)
	f.browserStep(t, "promote", consent{Policy: ongoingPolicy, Consent: true}, 401)
}
