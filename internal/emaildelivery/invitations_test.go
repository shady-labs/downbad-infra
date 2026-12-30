package emaildelivery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shady-labs/cockblock-api/internal/postgres"
)

func TestInvitationEmail(t *testing.T) {
	s := fixture(t)
	d := delivery{id: "delivery", event: "invite", created: 0, address: "new@example.invalid",
		invite: invitation{organization: "team-x", inviter: "Ada <script>", role: "admin", expires: 86400000}}
	c, err := s.render("Team X", d)
	if err != nil {
		t.Fatal(err)
	}
	if c.Link != "https://app.example.invalid/app#invite="+s.inviteToken("team-x", "delivery") || c.StopLink != "" ||
		!strings.Contains(c.Body, "Ada script invited you to the Team X organization as an admin.") || strings.Contains(c.CTA, "sign-in") {
		t.Fatal("invitation content", c)
	}
	if s.inviteToken("team-x", "other") == s.inviteToken("team-x", "delivery") || s.inviteToken("team-y", "delivery") == s.inviteToken("team-x", "delivery") {
		t.Fatal("proof not bound to organization and delivery")
	}
}

func TestInvitationDelivery(t *testing.T) {
	dsn := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable local PostgreSQL required")
	}
	u, err := url.Parse(dsn)
	if err != nil || !strings.HasPrefix(u.Path, "/cockblock_go_test") || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") {
		t.Fatal("local fixture required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store, err := postgres.Open(ctx, dsn, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Pool()
	w := "go-invite-" + strings.ToLower(rand.Text()[:10])
	now := time.Date(2032, 3, 7, 12, 0, 0, 0, time.UTC)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, query, append([]any{w}, args...)...); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO overline.app_users(id,handle,name,created) VALUES($1,$1,'Inviter',0)`)
	defer exec("DELETE FROM overline.app_users WHERE id=$1")
	exec(`INSERT INTO overline.workspaces(slug,name,token_hash,created) VALUES($1,'Invite Org',$1,0)`)
	defer exec("DELETE FROM overline.workspaces WHERE slug=$1")
	defer exec("DELETE FROM overline.email_quota WHERE day=$2||':org:'||$1", now.Format(time.DateOnly))
	exec(`INSERT INTO overline.app_members(user_id,workspace,joined) VALUES($1,$1,0)`)
	invite, delivery := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO overline.organization_invitations(id,organization,email,role,projects,inviter,created,sent,expires,link_hash,delivery,delivery_state,delivery_due)
 VALUES($2,$1,'new@example.invalid','member',ARRAY[$1],$1,$3,$3,$4,'link-'||$1,$5,'queued',$3)`, invite, now.UnixMilli(), now.Add(time.Hour).UnixMilli(), delivery)
	var bodies []string
	s := fixture(t)
	s.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader(`{"messageId":"accepted"}`))}, nil
	})
	claim := func() []InviteJob {
		t.Helper()
		jobs, e := s.ClaimInvitations(ctx, db, now, 3)
		if e != nil {
			t.Fatal(e)
		}
		var mine []InviteJob
		for _, j := range jobs {
			if j.delivery.invite.organization == w {
				mine = append(mine, j)
			}
		}
		return mine
	}
	run := func(j InviteJob) {
		t.Helper()
		if e := j.Run(ctx, func() time.Time { return now }); e != nil {
			t.Fatal(e)
		}
	}
	state := func(want string) {
		t.Helper()
		var got, emailHash string
		if e := db.QueryRow(ctx, "SELECT delivery_state,coalesce(email_hash,'') FROM overline.organization_invitations WHERE id=$1", invite).Scan(&got, &emailHash); e != nil || got != want {
			t.Fatalf("delivery %s want %s %v", got, want, e)
		}
	}

	jobs := claim()
	if len(jobs) != 1 || len(claim()) != 0 {
		t.Fatal("claim not leased")
	}
	expected := sha256.Sum256([]byte(s.inviteToken(w, delivery)))
	var emailHash string
	if e := db.QueryRow(ctx, "SELECT email_hash FROM overline.organization_invitations WHERE id=$1", invite).Scan(&emailHash); e != nil || emailHash != hex.EncodeToString(expected[:]) {
		t.Fatal("emailed proof digest", e)
	}
	run(jobs[0])
	state("accepted")
	var sent struct {
		To          []map[string]string `json:"to"`
		TextContent string              `json:"textContent"`
	}
	if len(bodies) != 1 || json.Unmarshal([]byte(bodies[0]), &sent) != nil || sent.To[0]["email"] != "new@example.invalid" ||
		!strings.Contains(sent.TextContent, "#invite="+s.inviteToken(w, delivery)) || !strings.Contains(sent.TextContent, "Invite Org") {
		t.Fatal("sent message", bodies)
	}

	// A resend between claim and send rotates the delivery; the old lease sends nothing.
	exec("UPDATE overline.organization_invitations SET delivery_state='queued',delivery_due=$2,attempts=0 WHERE organization=$1", now.UnixMilli())
	stale := claim()
	exec("UPDATE overline.organization_invitations SET delivery=$2,email_hash=NULL WHERE organization=$1", uuid.NewString())
	run(stale[0])
	if len(bodies) != 1 {
		t.Fatal("superseded delivery sent")
	}
	// A revoked invitation is never claimed.
	exec("UPDATE overline.organization_invitations SET state='revoked',link_hash=NULL,email_hash=NULL,decided=1,lease=NULL,lease_until=NULL WHERE organization=$1")
	if len(claim()) != 0 {
		t.Fatal("revoked invitation claimed")
	}
	state("failed")
}
