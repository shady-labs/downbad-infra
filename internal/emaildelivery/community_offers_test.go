package emaildelivery

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func TestAccountCommunityOfferMail(t *testing.T) {
	dsn := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable local PostgreSQL required")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Path != "/cockblock_go_test" || u.Hostname() != "127.0.0.1" {
		t.Fatal("local fixture required")
	}
	ctx := t.Context()
	store, err := postgres.Open(ctx, dsn, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Pool()
	now := time.Date(2032, 3, 9, 12, 0, 0, 0, time.UTC)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	const user = "account-offer-mail-fixture"
	const address = "account-offer@example.invalid"
	const offer = "eed36000-0000-4000-8000-000000000001"
	exec("INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Fixture',0)", user)
	defer exec("DELETE FROM overline.app_users WHERE id=$1", user)
	exec("INSERT INTO overline.app_emails(user_id,email,verified) VALUES($1,$2,1)", user, address)
	exec("INSERT INTO overline.workspaces(slug,name,token_hash,created) VALUES($1,'Fixture',$1,0)", user)
	defer exec("DELETE FROM overline.workspaces WHERE slug=$1", user)
	exec("UPDATE overline.community_gate SET enabled=true WHERE slot")
	defer exec("UPDATE overline.community_gate SET enabled=false WHERE slot")
	exec(`INSERT INTO overline.community_host(slot,device,state,guided,expires,stop_at,policy,ongoing_at,offer_user_id)
 VALUES(true,'offer-fixture-device','active',true,0,253402300799,'delhi-ongoing-1',1,$1)`, user)
	defer exec("DELETE FROM overline.community_host WHERE slot")
	exec("DELETE FROM overline.email_quota WHERE day IN ($1,$1||':community-review')", now.Format(time.DateOnly))
	defer exec("DELETE FROM overline.email_quota WHERE day IN ($1,$1||':community-review')", now.Format(time.DateOnly))
	exec(`INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until)
 VALUES(true,$1,'https://example.com/health',$2)`, user, now.Add(time.Hour).Unix())
	exec(`INSERT INTO overline.community_customer_offers(id,probe,device,user_id,project_revision,
 endpoint,max_checks_per_hour,state,created,expires,delivery_state,address,queued_at,due)
 SELECT $1::uuid,'pilot','offer-fixture-device',$2,revision,endpoint,2,'pending',$3,$4,'queued',$5,$3,$3
 FROM overline.community_customer_project WHERE slot`, offer, user, now.UnixMilli(), now.Add(time.Hour).Unix(), address)

	s := fixture(t)
	var calls int
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var message struct {
			To          []struct{ Email string }
			TextContent string
		}
		err := json.NewDecoder(r.Body).Decode(&message)
		if err != nil || len(message.To) != 1 || message.To[0].Email != address ||
			!strings.Contains(message.TextContent, "https://pninefive.xyz/community-probes/offers#offer="+offer) ||
			strings.Contains(message.TextContent, "example.com/health") ||
			strings.Contains(message.TextContent, "offer-fixture-device") {
			t.Fatal("email must carry only the opaque account-bound offer link")
		}
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"messageId":"fixture"}`))}, nil
	})
	claim := func(want bool) *CommunityReviewJob {
		t.Helper()
		job, err := s.ClaimCommunityOffer(ctx, db, now)
		if err != nil || (job != nil) != want {
			t.Fatalf("claim error %v, found %t want %t", err, job != nil, want)
		}
		return job
	}
	if err := claim(true).Run(ctx, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	var state string
	var scrubbed bool
	if err := db.QueryRow(ctx, `SELECT delivery_state,address IS NULL FROM overline.community_customer_offers WHERE id=$1::uuid`,
		offer).Scan(&state, &scrubbed); err != nil || state != "accepted" || !scrubbed || calls != 1 {
		t.Fatal("provider acceptance or recipient cleanup failed", err)
	}

	exec(`UPDATE overline.community_customer_offers SET delivery_state='queued',address=$2,delivery_id=gen_random_uuid() WHERE id=$1::uuid`, offer, address)
	job := claim(true)
	exec("UPDATE overline.app_emails SET email='replacement@example.invalid' WHERE user_id=$1", user)
	if err := job.Run(ctx, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	claim(false)
	if err := db.QueryRow(ctx, `SELECT delivery_state,address IS NULL FROM overline.community_customer_offers WHERE id=$1::uuid`,
		offer).Scan(&state, &scrubbed); err != nil || state != "cancelled" || !scrubbed || calls != 1 {
		t.Fatal("address change failed to cancel delivery to the previous address", err)
	}
}
