package community

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestInvitedContributorIntake(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	clock := now
	id, other := uuid.NewString(), uuid.NewString()
	expires := now.Add(time.Hour)
	_, key, _ := ed25519.GenerateKey(nil)
	p := Pilot{key: key, now: func() time.Time { return clock }}
	if p.ApplicationStatus(id).ApplicationsOpen || p.mayStartPairing(now.Unix()) {
		t.Fatal("intake must default to closed")
	}
	p.invited = readInvitedTrial(id, expires.Format(time.RFC3339), now)
	if !p.ApplicationStatus(id).ApplicationsOpen || !p.mayStartPairing(now.Unix()) ||
		p.ApplicationStatus("").ApplicationsOpen || p.ApplicationStatus(other).ApplicationsOpen {
		t.Fatal("the invited lane must enable only the exact signed-in user")
	}
	p.contributorsDisabled = true
	if p.ApplicationStatus(id).ApplicationsOpen || p.mayStartPairing(now.Unix()) {
		t.Fatal("emergency stop must close invited intake")
	}
	p.contributorsDisabled = false
	clock = expires
	if p.ApplicationStatus(id).ApplicationsOpen || p.mayStartPairing(clock.Unix()) {
		t.Fatal("the invitation must expire on the configured boundary")
	}
	for _, invalid := range []struct{ ids, until string }{
		{id, "next hour"},
		{id + ",not-a-uuid", expires.Format(time.RFC3339)},
		{id + "," + id, expires.Format(time.RFC3339)},
		{id, now.Add(49 * time.Hour).Format(time.RFC3339)},
	} {
		trial := readInvitedTrial(invalid.ids, invalid.until, now)
		if trial.until != 0 || len(trial.accounts) != 0 {
			t.Fatal("invalid invitation must fail closed")
		}
	}
}

func TestCommunityContributorAdmission(t *testing.T) {
	f := setup(t)
	f.applicationsOpen = true
	prefix := "admission-" + token(8) + "-"
	now := f.clock.Unix()
	f.customerExec(t, `INSERT INTO overline.app_users(id,handle,name,created)
 SELECT $1||i,$1||i,'Admission fixture',1 FROM generate_series(1,$2::integer) AS t(i)`, prefix, applicationCapacity+tentativeCapacity+3)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := f.pool.Exec(ctx, "DELETE FROM overline.app_users WHERE starts_with(id,$1)", prefix); err != nil {
			t.Error(err)
		}
	})
	f.customerExec(t, `INSERT INTO overline.community_contributors(user_id,device,state,created,pair_until,trial_ends,review_state,trial_started)
 SELECT $1||i,$1||i,'pending',$2,$2,$2::bigint+3600,CASE WHEN i<$4 THEN 'trial' ELSE 'legacy' END,
 CASE WHEN i<$4 THEN $2 ELSE 0 END FROM generate_series(1,$3::integer) AS t(i)`,
		prefix, now, applicationCapacity-1, trialCapacity)
	f.customerExec(t, `INSERT INTO overline.community_contributors(user_id,locator_hash,state,created,pair_until,trial_ends)
 SELECT $1||i,convert_to($1||i,'UTF8'),'connecting',$2,$2::bigint+300,$2::bigint+3600
 FROM generate_series($3::integer,$4::integer) AS t(i)`,
		prefix, now, applicationCapacity, applicationCapacity+tentativeCapacity-3)
	apply := func(user, action, value string, want error) ContributorView {
		t.Helper()
		var raw []byte
		switch action {
		case "connect":
			raw, _ = json.Marshal(applicationCommand{Action: action, Locator: value})
		case "remove":
			raw, _ = json.Marshal(applicationCommand{Action: action, ID: value})
		}
		var v ContributorView
		err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
			var err error
			v, err = f.Application(t.Context(), tx, user, raw)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("%s got %v, want %v", action, err, want)
		}
		return v
	}
	users := []string{prefix + "1st", prefix + "2nd"}
	f.customerExec(t, `INSERT INTO overline.app_users(id,handle,name,created) VALUES
 ($1,$1,'First real fixture',1),($2,$2,'Second real fixture',1)`, users[0], users[1])
	pairs := make([]envelope, 2)
	keys, devices, locators, ids := make([]ed25519.PrivateKey, 2), make([]string, 2), make([]string, 2), make([]string, 2)
	for i, user := range users {
		public, key, _ := ed25519.GenerateKey(nil)
		keys[i], devices[i] = key, b64.EncodeToString(public)
		nonce := token(16)
		locators[i] = locator(devices[i], nonce)
		payload, _ := json.Marshal(request{Version: 1, Type: "pair", Device: devices[i], Nonce: nonce, reading: reading{At: now}})
		pairs[i] = signContributorFixture(key, devices[i], payload)
		v := apply(user, "connect", locators[i], nil)
		if v.State != "connecting" || v.AtCapacity {
			t.Fatal("verified review capacity wrongly counted tentative entries")
		}
		ids[i] = v.ID
	}
	other := prefix + "third"
	f.customerExec(t, "INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Third fixture',1)", other)
	apply(other, "connect", token(32), ErrApplicationsCapacity)
	if v := apply(users[0], "connect", locators[0], nil); v.ID != ids[0] {
		t.Fatal("idempotent retry failed at the tentative cap")
	}

	start, codes := make(chan struct{}), make(chan int, 2)
	for _, pair := range pairs {
		go func() {
			<-start
			codes <- f.call("pair", pair).Code
		}()
	}
	close(start)
	first, second := <-codes, <-codes
	if min(first, second) != http.StatusOK || max(first, second) != http.StatusNoContent {
		t.Fatalf("concurrent signed proofs claimed %d and %d for the last review slot", first, second)
	}
	winner, waiting := 0, 1
	if v := apply(users[0], "", "", nil); v.State == "connecting" {
		winner, waiting = 1, 0
	}
	if v := apply(users[waiting], "", "", nil); v.State != "connecting" || !v.AtCapacity {
		t.Fatal("waiting browser did not receive capacity status")
	}
	if code := f.call("pair", pairs[winner]).Code; code != 200 {
		t.Fatalf("signed retry after binding returned %d", code)
	}
	f.customerExec(t, "DELETE FROM overline.app_users WHERE id=$1||$2::integer", prefix, applicationCapacity-1)
	if code := f.call("pair", pairs[waiting]).Code; code != 204 {
		t.Fatalf("a free review slot bypassed the active trial cap: %d", code)
	}
	apply(users[winner], "remove", uuid.NewString(), ErrTransition)
	apply(users[winner], "remove", ids[winner], nil)
	payload, _ := json.Marshal(request{Version: 2, Type: "beta-poll", Device: devices[winner], Nonce: token(16), reading: reading{At: now}})
	if code := f.call("beta-poll", signContributorFixture(keys[winner], devices[winner], payload)).Code; code != 403 {
		t.Fatalf("removed key kept worker access: %d", code)
	}
	if code := f.call("pair", pairs[waiting]).Code; code != 200 {
		t.Fatalf("waiting signed proof could not use the freed trial slot: %d", code)
	}
	if v := apply(users[winner], "", "", nil); v.State != "none" || v.ID != "" {
		t.Fatal("removed applicant still has an application")
	}
}

func signContributorFixture(key ed25519.PrivateKey, device string, data []byte) envelope {
	return envelope{Device: device, Payload: b64.EncodeToString(data), Signature: b64.EncodeToString(ed25519.Sign(key, data))}
}

func TestCommunityContributorLifecycle(t *testing.T) {
	f := setup(t)
	owner, other := uuid.NewString(), uuid.NewString()
	f.customerExec(t, "INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Probe fixture',1),($2,$2,'Second fixture',1)", owner, other)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := f.pool.Exec(ctx, "DELETE FROM overline.app_users WHERE id IN ($1,$2)", owner, other); err != nil {
			t.Error(err)
		}
		if _, err := f.pool.Exec(ctx, "UPDATE overline.community_contributor_gate SET next_at=0 WHERE slot"); err != nil {
			t.Error(err)
		}
	})
	apply := func(user, body, state string, want error) ContributorView {
		t.Helper()
		var v ContributorView
		var raw []byte
		if body != "" {
			raw = []byte(body)
		}
		err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
			var err error
			v, err = f.Application(t.Context(), tx, user, raw)
			return err
		})
		if !errors.Is(err, want) || err == nil && v.State != state {
			t.Fatalf("application state %s, error %v, expected %s, %v", v.State, err, state, want)
		}
		return v
	}
	admin := func(id, action string, want error) {
		t.Helper()
		cmd, _ := json.Marshal(map[string]string{"id": id, "action": action})
		err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
			_, _, _, err := f.AdminApplications(t.Context(), tx, cmd)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("admin %s got %v want %v", action, err, want)
		}
	}
	pair := request{Version: 1, Type: "pair", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}}
	app, _ := json.Marshal(applicationCommand{Action: "connect", Locator: locator(f.device, pair.Nonce), WantsOngoing: true})
	apply(owner, string(app), "none", ErrApplicationsClosed)
	expires := f.clock.Add(time.Minute)
	f.invited = readInvitedTrial(owner, expires.Format(time.RFC3339), f.clock)
	apply(other, string(app), "none", ErrApplicationsClosed)
	if f.call("pair", f.sign(pair)).Code != 204 {
		t.Fatal("unbound worker should open the browser without creating an application")
	}
	apply(owner, "", "none", nil)
	v := apply(owner, string(app), "connecting", nil)
	if v.ID == "" || v.TrialEnds != f.clock.Unix()+trialWindow-pairWindow {
		t.Fatal("browser received no bound trial deadline")
	}
	var until int64
	if err := f.pool.QueryRow(t.Context(), "SELECT pair_until FROM overline.community_contributors WHERE user_id=$1", owner).Scan(&until); err != nil || until != expires.Unix() {
		t.Fatal("invited handshake outlives the allowlist", err)
	}
	f.applicationsOpen = true
	apply(other, string(app), "", ErrTransition)
	admin(v.ID, "approve", ErrTransition)
	otherPair := pair
	otherPair.Nonce = token(16)
	if f.call("pair", f.sign(otherPair)).Code != 204 {
		t.Fatal("unmatched proof must wait")
	}
	f.applicationsOpen = false
	f.invited = invitedTrial{}
	f.clock = f.clock.Add(5 * time.Second)
	if f.call("pair", f.sign(pair)).Code != 200 || f.call("pair", f.sign(otherPair)).Code != 200 {
		t.Fatal("closed intake blocked a confirmed match or reconnect")
	}
	apply(other, "", "none", nil)
	trial := apply(owner, "", "trial", nil)
	if trial.ID != v.ID || trial.ApplicationsOpen || trial.Checks != 0 || !trial.WantsOngoing || trial.TrialEnds != f.clock.Unix()+trialWindow {
		t.Fatal("verified pairing did not start a new 24-hour trial with the recorded consent")
	}
	update := func(action string) string {
		raw, _ := json.Marshal(applicationCommand{Action: action, ID: v.ID})
		return string(raw)
	}
	poll := func() envelope {
		return f.sign(request{Version: 2, Type: "beta-poll", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}})
	}
	reopen := func(wantStatus int, wantOngoing bool) {
		t.Helper()
		req := request{Version: 1, Type: "trial-reopen", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}}
		res := f.call(req.Type, f.sign(req))
		if res.Code != wantStatus {
			t.Fatalf("trial-reopen got %d want %d", res.Code, wantStatus)
		}
		if wantStatus != http.StatusOK {
			return
		}
		var e envelope
		if err := json.Unmarshal(res.Body.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		body, _ := b64.DecodeString(e.Payload)
		sig, _ := b64.DecodeString(e.Signature)
		var m hostingMode
		if !ed25519.Verify(f.key.Public().(ed25519.PublicKey), body, sig) || !strict(body, &m) ||
			m.Version != 1 || m.Type != req.Type || m.Device != req.Device || m.Nonce != req.Nonce ||
			m.Issued != req.At || m.Ongoing != wantOngoing {
			t.Fatal("reopen grant was not bound to the signed request")
		}
	}
	admin(v.ID, "approve", ErrTransition)
	admin(v.ID, "retest", ErrTransition)
	admin(v.ID, "decline", ErrTransition)
	reopen(200, false)
	job := f.job(t, f.call("beta-poll", poll()))
	if job.Version != 1 || job.Policy != Policy {
		t.Fatal("contributor received a customer assignment")
	}
	betaReview := f.sign(request{Version: 2, Type: "beta-review", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}})
	if f.call("beta-review", betaReview).Code != 403 {
		t.Fatal("community contributor reached customer review")
	}
	done := f.sign(request{Version: 1, Type: "result", ID: job.ID, Device: f.device, Limit: 1, Reserved: 64,
		reading: reading{At: f.clock.Unix(), Status: 200, First: 2, Total: 4}})
	if f.call("result", done).Code != 204 || f.call("result", done).Code != 409 || f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("accepted result is not one-shot or cadence was bypassed")
	}
	live := apply(owner, "", "trial", nil)
	if live.Checks != 1 || live.LastCheck != f.clock.Unix() {
		t.Fatal("first-party result did not appear in contributor status")
	}
	apply(owner, `{"action":"pause","id":"stale"}`, "", ErrTransition)
	apply(other, update("pause"), "", ErrTransition)
	f.clock = f.clock.Add(5 * time.Minute)
	inFlight := f.job(t, f.call("beta-poll", poll()))
	apply(owner, update("pause"), "paused", nil)
	reopen(204, false)
	apply(owner, update("resume"), "trial", nil)
	if f.call("result", f.result(inFlight.ID)).Code != 409 || f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("pause/resume restored an outstanding job or bypassed cadence")
	}
	f.clock = time.Unix(trial.TrialEnds, 0)
	apply(owner, "", "awaiting-review", nil)
	if waiting := apply(owner, update("pause"), "awaiting-review", nil); !waiting.Paused {
		t.Fatal("host could not pause while waiting for review")
	}
	if waiting := apply(owner, update("resume"), "awaiting-review", nil); waiting.Paused {
		t.Fatal("host could not clear the pause while waiting for review")
	}
	if f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("trial cutoff left assignments available")
	}
	reopen(204, false)
	if err := pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		view, _, _, err := f.AdminApplications(t.Context(), tx, nil)
		if err != nil {
			return err
		}
		all := view["probes"].([]ContributorView)
		if len(all) != 1 || all[0].TrialSummary == nil {
			t.Fatal("missing admin trial summary")
		}
		s := all[0].TrialSummary
		if s.StartedAt != trial.TrialEnds-trialWindow || s.EndsAt != trial.TrialEnds ||
			s.Expected != 288 || s.Attempted != 2 || s.Succeeded != 1 || s.Failed != 0 || s.Missing != 287 ||
			s.Latency == nil || s.Latency.Median != 4 || s.ReservedKiB == nil || *s.ReservedKiB != 64 {
			t.Fatalf("invalid trial summary: %#v", s)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	admin(v.ID, "retest", nil)
	apply(owner, "", "retest", nil)
	reopen(204, false)
	retest := apply(owner, update("start-retest"), "trial", nil)
	if retest.ID != v.ID || retest.TrialEnds != f.clock.Unix()+trialWindow {
		t.Fatal("retest did not retain the pairing and start a separate bounded window")
	}
	apply(owner, update("start-retest"), "", ErrTransition)
	reopen(200, false)
	retestJob := f.job(t, f.call("beta-poll", poll()))
	if f.call("result", f.result(retestJob.ID)).Code != 204 {
		t.Fatal("replacement trial did not accept a first-party result")
	}
	f.clock = time.Unix(retest.TrialEnds, 0)
	apply(owner, update("pause"), "awaiting-review", nil)
	admin(v.ID, "approve", nil)
	if active := apply(owner, "", "paused", nil); !active.Ongoing || !active.WantsOngoing || !active.Paused || active.LastSuccess != 0 {
		t.Fatal("approval did not carry recorded consent or counted a trial result as ongoing")
	}
	reopen(204, false)
	apply(owner, update("resume"), "running", nil)
	reopen(200, true)
	firstOngoing := f.job(t, f.call("beta-poll", poll()))
	if f.call("result", f.result(firstOngoing.ID)).Code != 204 || apply(owner, "", "running", nil).LastSuccess != f.clock.Unix() {
		t.Fatal("approved worker did not report a fresh ongoing result")
	}
	f.contributorsDisabled = true
	f.clock = f.clock.Add(5 * time.Minute)
	if f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("emergency stop left work available")
	}
	reopen(204, false)
	admin(v.ID, "revoke", nil)
	apply(owner, "", "none", nil)
	if f.call("beta-poll", poll()).Code != 403 {
		t.Fatal("revoked device was not removed")
	}

	f.contributorsDisabled = false
	newID := uuid.NewString()
	now := f.clock.Unix()
	f.customerExec(t, `INSERT INTO overline.community_contributors(id,user_id,device,state,created,pair_until,trial_ends,review_state,trial_started)
 VALUES($1,$2,$3,'pending',$4,$4,$4,'trial',$5)`, newID, other, f.device, now, now-trialWindow)
	admin(newID, "approve", nil)
	if approved := apply(other, "", "approved", nil); approved.Ongoing || approved.WantsOngoing {
		t.Fatal("approval implied ongoing consent")
	}
	if f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("ongoing work started before the host confirmed")
	}
	raw, _ := json.Marshal(applicationCommand{Action: "request-ongoing", ID: newID})
	if enabled := apply(other, string(raw), "running", nil); !enabled.Ongoing {
		t.Fatal("approved host could not confirm ongoing consent")
	}
}
