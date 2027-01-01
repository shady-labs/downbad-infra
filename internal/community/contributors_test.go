package community

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestCommunityContributorLifecycle(t *testing.T) {
	f := setup(t)
	owner, other := token(16), token(16)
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
	app, _ := json.Marshal(applicationCommand{Action: "connect", Locator: locator(f.device, pair.Nonce)})
	apply(owner, string(app), "none", ErrApplicationsClosed)
	f.applicationsOpen = true
	if f.call("pair", f.sign(pair)).Code != 204 {
		t.Fatal("unbound worker should open the browser without creating an application")
	}
	apply(owner, "", "none", nil)
	v := apply(owner, string(app), "connecting", nil)
	if v.ID == "" || v.TrialEnds != f.clock.Unix()+trialWindow-pairWindow {
		t.Fatal("browser received no bound trial deadline")
	}
	apply(other, string(app), "", ErrTransition)
	admin(v.ID, "approve", ErrTransition)
	otherPair := pair
	otherPair.Nonce = token(16)
	if f.call("pair", f.sign(otherPair)).Code != 204 {
		t.Fatal("unmatched proof must wait")
	}
	f.applicationsOpen = false
	if f.call("pair", f.sign(pair)).Code != 200 || f.call("pair", f.sign(otherPair)).Code != 200 {
		t.Fatal("closed intake blocked a confirmed match or reconnect")
	}
	apply(other, "", "none", nil)
	pending := apply(owner, "", "pending", nil)
	if pending.ID != v.ID || pending.ApplicationsOpen || pending.Checks != 0 {
		t.Fatal("invalid pending application")
	}
	poll := func() envelope {
		return f.sign(request{Version: 2, Type: "beta-poll", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}})
	}
	if f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("unapproved worker received work")
	}
	admin(v.ID, "approve", nil)
	admin(v.ID, "promote", ErrTransition)
	job := f.job(t, f.call("beta-poll", poll()))
	if job.Version != 1 || job.Policy != Policy {
		t.Fatal("contributor received a customer assignment")
	}
	betaReview := f.sign(request{Version: 2, Type: "beta-review", Device: f.device, Nonce: token(16), reading: reading{At: f.clock.Unix()}})
	if f.call("beta-review", betaReview).Code != 403 {
		t.Fatal("community contributor reached customer review")
	}
	done := f.result(job.ID)
	if f.call("result", done).Code != 204 || f.call("result", done).Code != 409 || f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("accepted result is not one-shot or cadence was bypassed")
	}
	live := apply(owner, "", "running", nil)
	if live.Checks != 1 || live.LastCheck != f.clock.Unix() {
		t.Fatal("first-party result did not appear in contributor status")
	}
	update := func(action string) string {
		raw, _ := json.Marshal(applicationCommand{Action: action, ID: v.ID})
		return string(raw)
	}
	apply(owner, `{"action":"pause","id":"stale"}`, "", ErrTransition)
	apply(other, update("pause"), "", ErrTransition)
	f.clock = f.clock.Add(5 * time.Minute)
	inFlight := f.job(t, f.call("beta-poll", poll()))
	apply(owner, update("pause"), "paused", nil)
	apply(owner, update("resume"), "running", nil)
	if f.call("result", f.result(inFlight.ID)).Code != 409 || f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("pause/resume restored an outstanding job or bypassed cadence")
	}
	apply(owner, update("request-ongoing"), "running", nil)
	admin(v.ID, "promote", nil)
	if active := apply(owner, "", "running", nil); !active.Ongoing || !active.WantsOngoing {
		t.Fatal("ongoing consent was not recorded")
	}
	f.contributorsDisabled = true
	f.clock = f.clock.Add(5 * time.Minute)
	if f.call("beta-poll", poll()).Code != 204 {
		t.Fatal("emergency stop left work available")
	}
	admin(v.ID, "revoke", nil)
	apply(owner, "", "none", nil)
	if f.call("beta-poll", poll()).Code != 403 {
		t.Fatal("revoked device was not removed")
	}
}
