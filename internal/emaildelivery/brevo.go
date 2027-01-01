// Package emaildelivery sends transactional alerts through the configured Brevo
// account. Only the worker can select a transport or destination.
package emaildelivery

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/shady-labs/cockblock-api/internal/brand"
)

type Settings struct {
	Offline    bool `json:"offline"`
	CPU        int  `json:"cpu"`
	Memory     int  `json:"memory"`
	Disk       int  `json:"disk"`
	Checks     bool `json:"checks"`
	Containers bool `json:"containers"`
	Recovery   bool `json:"recovery"`
	Sustain    int  `json:"sustain"`
	Cooldown   int  `json:"cooldown"`
}

type Payload struct {
	Resource       string   `json:"resource"`
	Name           string   `json:"name"`
	Measurements   []string `json:"measurements,omitempty"`
	Problems       []string `json:"problems,omitempty"`
	Since          int64    `json:"since,omitempty"`
	LastReport     int64    `json:"lastReport,omitempty"`
	ReportsResumed bool     `json:"reportsResumed,omitempty"`
	HTTPStatus     int      `json:"httpStatus,omitempty"`
	TimedOut       bool     `json:"timedOut,omitempty"`
}

type delivery struct {
	id, recipient, address, event, lease string
	created                              int64
	expires                              int64 // sign-in links only
	attempts                             int
	data                                 Payload
	invite                               invitation
	offer                                string // authenticated community offer locator
}

// Set only for an organization invitation. The organization slug keys the
// emailed proof; names are display text and pass through label().
type invitation struct {
	organization, inviter, role string
	expires                     int64
}

type Sender struct {
	key, from, origin string
	client            *http.Client
}

// New returns nil for incomplete or non-production Vercel environments.
func New() *Sender {
	if env := os.Getenv("VERCEL_ENV"); env != "" && env != "production" {
		return nil
	}
	key := strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	from := strings.TrimSpace(os.Getenv("BREVO_SENDER_EMAIL"))
	origin, err := url.Parse(strings.TrimSpace(os.Getenv("OVERLINE_APP_ORIGIN")))
	addr, addrErr := mail.ParseAddress(from)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") || key == "" || strings.ContainsAny(key, "\r\n") || addrErr != nil || addr.Address != from {
		return nil
	}
	return &Sender{key: key, from: from, origin: brand.PublicLink("https://" + origin.Host), client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func Configured() bool { return New() != nil }

// Derive the same one-time proof for retries without ever storing its raw value.
// Rotating the key invalidates outstanding retries. Each resend has a new ID.
func (s *Sender) verificationToken(workspace, id string) string {
	mac := hmac.New(sha256.New, []byte(s.key))
	fmt.Fprintf(mac, "downbad-email-verify-v1\x00%s\x00%s", workspace, id)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Scope a stop proof to a single subscription, independent of verification.
func (s *Sender) stopToken(workspace, recipient string) string {
	mac := hmac.New(sha256.New, []byte(s.key))
	fmt.Fprintf(mac, "downbad-email-stop-v1\x00%s\x00%s", workspace, recipient)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// The emailed invitation proof for one delivery. A resend uses a new delivery
// ID, so earlier emails stop working.
func (s *Sender) inviteToken(organization, delivery string) string {
	mac := hmac.New(sha256.New, []byte(s.key))
	fmt.Fprintf(mac, "downbad-invite-v1\x00%s\x00%s", organization, delivery)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Only display a short resource label. Exclude links, control characters,
// markup, user-authored content, endpoint paths, and probe details.
func label(input string) string {
	var b strings.Builder
	for _, r := range input {
		if b.Len() >= 96 {
			break
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune(" _-", r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

type content struct {
	Title, Body, CTA, Link, Time                      string
	Origin, Workspace, Expiry, Note, StopLink, Footer string
	Details                                           []string
}

//go:embed alert.html
var alertTemplate string

var htmlEmail = template.Must(template.New("alert").Parse(alertTemplate))

func (c content) plainText() string {
	lines := []string{c.Title, "", c.Body}
	if len(c.Details) > 0 {
		lines = append(append(lines, ""), c.Details...)
	}
	if c.Expiry != "" {
		lines = append(lines, "This link expires at "+c.Expiry+".")
	}
	if c.Note != "" {
		lines = append(lines, "", c.Note)
	}
	lines = append(lines, "", c.Workspace+" · "+c.Time, c.Footer, "", c.CTA, c.Link)
	if c.StopLink != "" {
		lines = append(lines, "", "Stop alerts from this workspace", c.StopLink)
	}
	return strings.Join(lines, "\n")
}

func alertTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("02 Jan 2006 15:04:05 UTC")
}

func (s *Sender) render(workspace string, d delivery) (content, error) {
	created := time.UnixMilli(d.created).UTC()
	c := content{
		Origin: s.origin, Workspace: label(workspace), Time: created.Format("02 Jan 2006 15:04 UTC"),
		Footer: "This inbox isn’t monitored.",
		CTA:    "Manage alerts", Link: s.origin + "/app#alerts",
	}
	switch d.event {
	case communityOffer:
		c.Title = "Review your probe offer"
		c.Body = "A coordinator sent an offer for one additional check. Sign in to review the endpoint and traffic limit, then accept or decline."
		c.CTA = "Review offer"
		c.Link = brand.Public + "/community-probes/offers#offer=" + d.offer
		c.Note = "If you didn’t expect this offer, ignore this email."
	case communityReview:
		c.Title = "Review your Delhi probe offer"
		c.Body = "A coordinator has offered an additional check for your paired pninefive probe. Open the pilot controls in the browser you used to pair it, review the endpoint and traffic limit, then accept or decline."
		c.CTA = "Open pilot controls"
		c.Link = brand.Public + "/delhi/pilot"
		c.Details = []string{
			"If you need a new review link, open the pilot controls and choose the paired machine’s operating system. Run the listed command on that machine from the account you used to pair it.",
			"Customer checks stay off. Your decision records consent for a future rollout.",
		}
		c.Note = "If you didn’t expect this offer, ignore this email."
	case "verify":
		c.Title = "Confirm email alerts"
		c.Body = "To receive alerts from the " + c.Workspace + " workspace, open the request and select “Verify email”."
		c.Expiry = created.Add(verificationLifetime).Format("15:04 UTC on 02 Jan 2006")
		c.Note = "If you didn’t expect this request, ignore this email. Verifying your address doesn’t grant workspace access."
		c.CTA = "Review request"
		c.Link = s.origin + "/app#verify-email=" + s.verificationToken(workspace, d.id)
	case "invite":
		inviter := label(d.invite.inviter)
		if inviter == "" {
			inviter = "A teammate"
		}
		role := "a member"
		if d.invite.role == "admin" {
			role = "an admin"
		}
		c.Title = "Join " + c.Workspace + " on pninefive"
		c.Body = inviter + " invited you to the " + c.Workspace + " organization as " + role + "."
		c.Expiry = time.UnixMilli(d.invite.expires).UTC().Format("15:04 UTC on 02 Jan 2006")
		c.Note = "The link works once. Accepting needs a pninefive account with a passkey, and nothing is shared with you until you accept. If you didn’t expect this, ignore this email."
		c.CTA = "Review invitation"
		c.Link = s.origin + "/app#invite=" + s.inviteToken(d.invite.organization, d.id)
	case "sign-in", "sign-up", "add-email":
		c.Workspace = "pninefive"
		c.Expiry = time.UnixMilli(d.expires).UTC().Format("15:04 UTC on 02 Jan 2006")
		c.Link = s.origin + "/app#email-sign-in=" + s.signInToken(d.id)
		switch d.event {
		case "sign-in":
			c.Title = "Sign in to pninefive"
			c.Body = "Open the link, then select “Sign in” to open your dashboard."
			c.CTA = "Sign in"
			c.Note = "The link works once. If you didn’t ask to sign in, ignore this email. Nobody can sign in without this link."
		case "sign-up":
			c.Title = "Create your pninefive account"
			c.Body = "Open the link to choose a name and username. Your account is created only when you finish."
			c.CTA = "Create account"
			c.Note = "The link works once. If you didn’t ask for an account, ignore this email and nothing is created."
		default:
			c.Title = "Confirm your sign-in email"
			c.Body = "Confirm this address to use it for signing in to your pninefive account."
			c.CTA = "Confirm email"
			c.Note = "The link works once. If you didn’t add this address, ignore this email and it won’t be added."
		}
	case "test":
		c.Title = "Test notification"
		c.Body = "This is a test from the " + c.Workspace + " workspace. No incident was opened."
	case "down", "recovery", "infrastructure", "infrastructure_recovery":
		name := label(d.data.Name)
		if name == "" {
			name = "Resource"
		}
		if d.event == "down" || d.event == "recovery" {
			c.CTA = "View monitors"
			c.Link = s.origin + "/app#monitors"
			if d.data.Resource != "" {
				c.CTA = "View monitor"
				c.Link += "?monitor=" + url.QueryEscape(d.data.Resource)
			}
		} else {
			c.CTA = "View infrastructure"
			c.Link = s.origin + "/app#infrastructure"
			if d.data.Resource != "" {
				c.CTA = "View server"
				c.Link += "?server=" + url.QueryEscape(d.data.Resource)
			}
		}
		switch d.event {
		case "down":
			c.Title = name + " is down"
			c.Body = "Availability checks detected an outage."
			switch {
			case d.data.HTTPStatus >= 100 && d.data.HTTPStatus <= 599:
				c.Body = fmt.Sprintf("The latest failing check returned HTTP %d.", d.data.HTTPStatus)
			case d.data.TimedOut:
				c.Body = "The latest check timed out."
			}
			c.Details = []string{"Detected at " + alertTime(d.created)}
		case "infrastructure":
			c.Title = name + " · Server alert"
			if len(d.data.Problems) > 0 {
				c.Title = name + " · " + d.data.Problems[0]
			}
			c.Body = strings.Join(d.data.Problems, ", ")
			c.Details = []string{"Detected at " + alertTime(d.created)}
			if d.data.LastReport > 0 && d.created > d.data.LastReport {
				c.Body = fmt.Sprintf("No agent heartbeat received for %d seconds.", (d.created-d.data.LastReport)/1000)
				c.Details = append(c.Details, "Last agent report at "+alertTime(d.data.LastReport))
			}
		case "recovery", "infrastructure_recovery":
			c.Title = name + " has recovered"
			c.Body = "The conditions that triggered the alert have cleared."
			if d.event == "recovery" {
				c.Body = "Monitoring checks are passing again."
			} else if d.data.ReportsResumed {
				c.Body = "Agent reports resumed."
			} else if len(d.data.Problems) > 0 {
				c.Body = "Cleared · " + strings.Join(d.data.Problems, ", ")
			}
			c.Details = []string{"Recovered at " + alertTime(d.created)}
			if d.data.Since > 0 && d.created >= d.data.Since {
				duration := (time.Duration(d.created-d.data.Since) * time.Millisecond).Round(time.Second)
				c.Details = []string{
					"Detected at " + alertTime(d.data.Since),
					"Recovered at " + alertTime(d.created),
					"Observed duration " + duration.String(),
				}
			}
		}
	default:
		return content{}, fmt.Errorf("invalid email event")
	}
	account := d.event == "sign-in" || d.event == "sign-up" || d.event == "add-email"
	if d.event != "verify" && d.event != "invite" && d.event != communityReview && !account {
		c.CTA += " · sign-in required"
		c.Details = append(c.Details, d.data.Measurements...)
	}
	if d.event != "verify" && !account && d.recipient != "" {
		c.StopLink = s.origin + "/app#stop-email=" + s.stopToken(workspace, d.recipient)
	}
	return c, nil
}

type result struct {
	accepted, retry bool
	detail          string
}

func (s *Sender) send(ctx context.Context, workspace string, d delivery) result {
	c, err := s.render(workspace, d)
	var html bytes.Buffer
	if err != nil || htmlEmail.Execute(&html, c) != nil {
		return result{detail: "Invalid message"}
	}
	body, err := json.Marshal(map[string]any{
		"sender":      map[string]string{"email": s.from, "name": s.senderName()},
		"to":          []map[string]string{{"email": d.address}},
		"headers":     map[string]string{"idempotencyKey": d.id},
		"subject":     "pninefive · " + c.Title,
		"textContent": c.plainText(),
		"htmlContent": html.String(),
	})
	if err != nil {
		return result{detail: "Invalid message"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if err != nil {
		return result{detail: "Invalid request"}
	}
	req.Header.Set("api-key", s.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return result{retry: true, detail: "Email provider unavailable"}
	}
	defer res.Body.Close()
	// Never echo provider errors, headers or message IDs to the dashboard or logs.
	var ack struct {
		MessageID string `json:"messageId"`
	}
	if res.StatusCode == http.StatusCreated && json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&ack) == nil && ack.MessageID != "" {
		return result{accepted: true, detail: "Accepted by Brevo"}
	}
	if res.StatusCode == 429 || res.StatusCode == 408 || res.StatusCode >= 500 {
		return result{retry: true, detail: "Email provider busy"}
	}
	return result{detail: "Email provider did not confirm acceptance"}
}

// Match the verified hosted sender while preserving self-hosted branding.
func (s *Sender) senderName() string {
	if s.from == "alerts@pninefive.xyz" {
		return "pninefive Alerts"
	}
	return "pninefive"
}
