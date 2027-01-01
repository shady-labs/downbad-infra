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

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func TestCommunityReviewEmail(t *testing.T) {
	message, err := fixture(t).render("New Delhi pilot", delivery{event: communityReview})
	if err != nil {
		t.Fatal(err)
	}
	if message.Link != "https://pninefive.xyz/delhi/pilot" ||
		!strings.Contains(message.plainText(), "choose the paired machine’s operating system") ||
		strings.Contains(message.plainText(), "PowerShell") {
		t.Fatal("review email must direct hosts to recovery instructions for their paired machine")
	}
}

func TestCommunityReviewDelivery(t *testing.T) {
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
	now := time.Date(2032, 3, 8, 12, 0, 0, 0, time.UTC)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO overline.workspaces(slug,name,token_hash,created) VALUES('offer-fixture','Fixture','offer-fixture',0)`)
	defer exec("DELETE FROM overline.workspaces WHERE slug='offer-fixture'")
	defer exec("DELETE FROM overline.email_quota WHERE day IN ($1,$1||':community-review')", now.Format(time.DateOnly))
	exec(`INSERT INTO overline.community_host(slot,device,state,expires,stop_at) VALUES(true,'fixture-device','active',0,$1)`, now.Add(time.Hour).Unix())
	defer exec("DELETE FROM overline.community_host WHERE slot")
	exec("UPDATE overline.community_gate SET enabled=true WHERE slot")
	defer exec("UPDATE overline.community_gate SET enabled=false WHERE slot")
	exec(`INSERT INTO overline.community_customer_project(slot,workspace,endpoint,verified_until)
 VALUES(true,'offer-fixture','https://example.com/health',$1)`, now.Add(time.Hour).Unix())
	exec(`INSERT INTO overline.community_customer_consent(slot,device,state) VALUES(true,'fixture-device','pending')`)

	queue := func(address string, want bool) {
		t.Helper()
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			queued, err := QueueCommunityReview(ctx, tx, address, now)
			if err == nil && queued != want {
				t.Fatalf("queue=%t want %t", queued, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	s := fixture(t)
	var calls int
	var ids []string
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var message struct {
			To          []struct{ Email string }
			Headers     map[string]string
			TextContent string
		}
		err := json.NewDecoder(r.Body).Decode(&message)
		if err != nil || len(message.To) != 1 || message.To[0].Email != "host@example.invalid" ||
			!strings.Contains(message.TextContent, "https://pninefive.xyz/delhi/pilot") ||
			!strings.Contains(message.TextContent, "choose the paired machine’s operating system") ||
			strings.Contains(message.TextContent, "example.com/health") ||
			strings.Contains(message.TextContent, "#review=") || strings.Contains(message.TextContent, "fixture-device") {
			t.Fatal("review email must contain instructions and a credential-free pilot link only")
		}
		ids = append(ids, message.Headers["idempotencyKey"])
		if calls == 1 {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"messageId":"fixture"}`))}, nil
	})
	claim := func(want bool) *CommunityReviewJob {
		t.Helper()
		job, err := s.ClaimCommunityReview(ctx, db, now)
		if err != nil || (job != nil) != want {
			t.Fatalf("claim error %v, found %t want %t", err, job != nil, want)
		}
		return job
	}
	run := func(job *CommunityReviewJob) {
		t.Helper()
		if err := job.Run(ctx, func() time.Time { return now }); err != nil {
			t.Fatal(err)
		}
	}
	queue("host@example.invalid", true)
	queue("other@example.invalid", false)
	job := claim(true)
	claim(false)
	run(job)
	claim(false)
	now = now.Add(time.Minute)
	run(claim(true))
	queue("other@example.invalid", false)
	var state string
	var scrubbed bool
	if err := db.QueryRow(ctx, `SELECT state,address IS NULL FROM overline.community_review_email WHERE slot`).Scan(&state, &scrubbed); err != nil ||
		state != "accepted" || !scrubbed || len(ids) != 2 || ids[0] != ids[1] {
		t.Fatal("expected provider acceptance, recipient cleanup and the same retry key", err)
	}

	exec(`UPDATE overline.community_customer_consent SET revision=gen_random_uuid() WHERE slot`)
	queue("host@example.invalid", true)
	job = claim(true)
	exec(`UPDATE overline.community_customer_consent SET state='withdrawn' WHERE slot`)
	run(job)
	if calls != 2 {
		t.Fatal("a withdrawn scope sent a message")
	}
}
