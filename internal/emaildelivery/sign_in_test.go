package emaildelivery

import (
	"strings"
	"testing"
)

func TestSignInEmail(t *testing.T) {
	s := fixture(t)
	for event, cta := range map[string]string{"sign-in": "Sign in", "sign-up": "Create account", "add-email": "Confirm email"} {
		d := delivery{id: "link-1", event: event, address: "ops@example.invalid", recipient: "ignored", expires: 900000}
		c, err := s.render("Team X", d)
		if err != nil {
			t.Fatal(err)
		}
		if c.CTA != cta || c.Link != "https://app.example.invalid/app#email-sign-in="+s.signInToken("link-1") ||
			c.StopLink != "" || c.Workspace != "pninefive" || c.Expiry != "00:15 UTC on 01 Jan 1970" || !strings.Contains(c.Note, "works once") {
			t.Fatal(event, c)
		}
	}
	if s.signInToken("link-1") == s.signInToken("link-2") || len(s.signInToken("link-1")) != 43 {
		t.Fatal("proof not bound to the link or not a session-shaped token")
	}
}
