package community

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestAccountCommunityOffer(t *testing.T) {
	t.Setenv("VERCEL_ENV", "")
	t.Setenv("BREVO_API_KEY", "fixture")
	t.Setenv("BREVO_SENDER_EMAIL", "sender@example.invalid")
	t.Setenv("OVERLINE_APP_ORIGIN", Origin)
	t.Setenv("P95_COMMUNITY_CUSTOMER_BETA", "")
	f := setup(t)
	f.enroll(t, true)
	workspace := f.customerWorkspace(t)
	const endpoint = "https://example.com/health"
	f.lookupTXT = func(context.Context, string) ([]string, error) {
		return []string{customerProof(workspace, endpoint)}, nil
	}
	f.customerAdmin(t, "admit-customer-project", workspace, endpoint, nil)
	f.customerAdmin(t, "offer-customer-scope", "", "", nil)
	before := f.customerAction(t, "status", nil, http.StatusOK)
	legacy := before["customerScope"].(map[string]any)
	f.customerAction(t, "accept-customer-scope", map[string]any{
		"policy": CustomerPolicy, "consent": true, "customerRevision": legacy["revision"],
	}, http.StatusOK)

	ctx := t.Context()
	users := []string{uuid.NewString(), uuid.NewString()}
	for _, user := range users {
		f.customerExec(t, `INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Offer fixture',0)`, user)
		f.customerExec(t, `INSERT INTO overline.app_emails(user_id,email,verified) VALUES($1,$2,1)`, user, user+"@example.invalid")
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), "DELETE FROM overline.app_users WHERE id=ANY($1)", users); err != nil {
			t.Error(err)
		}
	})
	account := func(user string, body map[string]any, want error) any {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		var result any
		err = pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			var err error
			result, err = f.AccountOffer(ctx, tx, user, data, "")
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("account action %v returned %v, want %v", body["action"], err, want)
		}
		return result
	}
	admin := func(cmd *offerAdminCommand, want error) OfferAdminView {
		t.Helper()
		var data []byte
		if cmd != nil {
			var err error
			data, err = json.Marshal(cmd)
			if err != nil {
				t.Fatal(err)
			}
		}
		var result OfferAdminView
		err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
			var err error
			result, _, _, err = f.AdminOffers(ctx, tx, data)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("offer admin returned %v, want %v", err, want)
		}
		return result
	}

	w := f.call("beta-review", f.customerPoll(t, "beta-review"))
	var env envelope
	if w.Code != http.StatusOK || !strict(w.Body.Bytes(), &env) {
		t.Fatalf("signed device review proof returned %d", w.Code)
	}
	data, _ := b64.DecodeString(env.Payload)
	var proof reviewGrant
	if !strict(data, &proof) || proof.Claim == "" {
		t.Fatal("missing signed device proof")
	}
	account(users[0], map[string]any{"action": "link", "user": users[1], "proof": proof.Claim}, ErrTransition)
	linked := account(users[0], map[string]any{"action": "link", "user": users[0], "proof": proof.Claim}, nil)
	if !linked.(map[string]bool)["linked"] {
		t.Fatal("device proof failed to link")
	}
	account(users[1], map[string]any{"action": "link", "user": users[1], "proof": proof.Claim}, ErrTransition)
	queue := admin(nil, nil)
	if len(queue.Probes) != 1 || !queue.Probes[0].LegacyAccepted || !queue.Probes[0].RecipientReady {
		t.Fatalf("account link should preserve the original accepted pilot consent: %+v", queue)
	}

	send := offerAdminCommand{Action: "send", Probe: "pilot", Endpoint: endpoint, MaxChecksPerHour: customerOfferLimit}
	admin(&send, ErrTransition)
	f.customerAdmin(t, "disable-customer-scope", "", "", nil)
	wrong := send
	wrong.MaxChecksPerHour++
	admin(&wrong, ErrTransition)
	offer := admin(&send, nil).Probes[0].Offer
	if offer == nil || offer.State != "pending" || offer.Delivery != "queued" {
		t.Fatal("sending should queue one pending account offer")
	}
	if again := admin(&send, nil).Probes[0].Offer; again.ID != offer.ID {
		t.Fatal("duplicate send replaced the offer")
	}
	f.customerAdmin(t, "offer-customer-scope", "", "", ErrTransition)
	f.customerExec(t, `UPDATE overline.community_customer_offers SET delivery_state='accepted',address=NULL WHERE id=$1::uuid`, offer.ID)
	f.clock = f.clock.Add(time.Minute)
	resend := send
	resend.Action, resend.ID = "resend", offer.ID
	if resent := admin(&resend, nil).Probes[0].Offer; resent.ID != offer.ID || resent.Delivery != "queued" {
		t.Fatal("resending should preserve the offer locator")
	}
	account(users[1], map[string]any{"action": "view", "id": offer.ID}, ErrOfferMissing)
	account(users[1], map[string]any{"action": "accept", "id": offer.ID}, ErrOfferMissing)
	post := func(action string, want error) OfferView {
		t.Helper()
		got := account(users[0], map[string]any{"action": action, "id": offer.ID}, want)
		if got == nil {
			return OfferView{}
		}
		return got.(OfferView)
	}
	if opened := post("view", nil); opened.State != "pending" || opened.Endpoint != endpoint || opened.Delivery != "" {
		t.Fatal("opening a link changed consent or exposed email delivery state")
	}
	if accepted := post("accept", nil); accepted.State != "accepted" {
		t.Fatal("explicit acceptance was not recorded")
	}
	post("accept", ErrTransition)
	var state string
	var jobs int
	if err := f.pool.QueryRow(ctx, `SELECT c.state,(SELECT count(*) FROM overline.community_customer_jobs)
 FROM overline.community_customer_consent c WHERE c.account_offer_id=$1::uuid`, offer.ID).Scan(&state, &jobs); err != nil || state != "accepted" || jobs != 0 {
		t.Fatalf("expected accepted pilot consent with no dispatch. State %s jobs %d error %v", state, jobs, err)
	}
	if revoked := post("withdraw", nil); revoked.State != "withdrawn" {
		t.Fatal("withdraw did not revoke the pilot grant")
	}

	expired := admin(&send, nil).Probes[0].Offer
	f.clock = f.clock.Add(customerOfferLifetime * time.Second)
	if got := account(users[0], map[string]any{"action": "view", "id": expired.ID}, nil).(OfferView); got.State != "expired" || got.Endpoint != "" {
		t.Fatal("expired offer exposed its scope or did not expire")
	}
	account(users[0], map[string]any{"action": "accept", "id": expired.ID}, ErrTransition)
	next := admin(&send, nil).Probes[0].Offer
	f.customerExec(t, "UPDATE overline.community_customer_project SET revision=gen_random_uuid() WHERE slot")
	if got := account(users[0], map[string]any{"action": "view", "id": next.ID}, nil).(OfferView); got.State != "superseded" {
		t.Fatal("old terms were not invalidated")
	}
	fresh := admin(&send, nil).Probes[0].Offer
	if fresh.ID == next.ID || fresh.State != "pending" {
		t.Fatal("a replacement in the same millisecond should be the current pending offer")
	}
	var ordered bool
	if err := f.pool.QueryRow(ctx, `SELECT newer.created > older.created FROM overline.community_customer_offers newer
 JOIN overline.community_customer_offers older ON older.id=$2::uuid WHERE newer.id=$1::uuid`, fresh.ID, next.ID).Scan(&ordered); err != nil || !ordered {
		t.Fatal("same-millisecond offers did not have a stable creation order", err)
	}
	f.customerAdmin(t, "disable-customer-scope", "", "", nil)
	if got := account(users[0], map[string]any{"action": "view", "id": fresh.ID}, nil).(OfferView); got.State != "withdrawn" {
		t.Fatal("pilot stop did not withdraw its pending account offer")
	}

	contributor := uuid.NewString()
	f.customerExec(t, `INSERT INTO overline.community_contributors(
 id,user_id,device,state,created,pair_until,trial_ends,want_ongoing,ongoing)
 VALUES($1::uuid,$2,$3,'running',$4,$4,$4,true,true)`, contributor, users[1], token(32), f.clock.Unix())
	send.Probe = contributor
	probes := admin(&send, nil).Probes
	for _, probe := range probes {
		if probe.ID != contributor {
			continue
		}
		got := account(users[1], map[string]any{"action": "accept", "id": probe.Offer.ID}, nil).(OfferView)
		if got.State != "accepted" || got.Endpoint != endpoint {
			t.Fatal("approved public contributor could not accept scoped offer")
		}
		if err := f.pool.QueryRow(ctx, "SELECT state FROM overline.community_customer_consent WHERE slot").Scan(&state); err != nil || state != "withdrawn" {
			t.Fatal("public contributor acceptance modified the separate pilot dispatch grant", err)
		}
		return
	}
	t.Fatal("approved contributor missing from offers")
}
