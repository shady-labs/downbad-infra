package emaildelivery

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmailLayouts(t *testing.T) {
	s := fixture(t)
	now := time.Date(2026, 12, 26, 23, 45, 0, 0, time.UTC)
	for _, event := range []string{"verify", "test", "down", "recovery", "infrastructure", "infrastructure_recovery"} {
		t.Run(event, func(t *testing.T) {
			d := delivery{recipient: "example", event: event, created: now.UnixMilli(), id: "example-only", data: Payload{
				Resource: "checkout", Name: "checkout-api", Since: now.Add(-7*time.Minute - 42*time.Second).UnixMilli(),
				Problems: []string{"CPU at or above 90%", "Private check failed"},
			}}
			var details []string
			var link string
			switch event {
			case "down":
				d.data.HTTPStatus = 503
				details = []string{"The latest failing check returned HTTP 503.", "Detected at 26 Dec 2026 23:45:00 UTC"}
				link = "/app#monitors?monitor=checkout"
			case "infrastructure":
				d.data.LastReport = now.Add(-97 * time.Second).UnixMilli()
				details = []string{"No agent heartbeat received for 97 seconds.", "Detected at 26 Dec 2026 23:45:00 UTC", "Last agent report at 26 Dec 2026 23:43:23 UTC"}
				link = "/app#infrastructure?server=checkout"
			case "recovery", "infrastructure_recovery":
				details = []string{"Detected at 26 Dec 2026 23:37:18 UTC", "Recovered at 26 Dec 2026 23:45:00 UTC", "Observed duration 7m42s"}
				if event == "recovery" {
					details = append(details, "Monitoring checks are passing again.")
					link = "/app#monitors?monitor=checkout"
				} else {
					d.data.ReportsResumed = true
					details = append(details, "Agent reports resumed.")
					link = "/app#infrastructure?server=checkout"
				}
			}
			c, err := s.render("pilot", d)
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err = htmlEmail.Execute(&buf, c); err != nil {
				t.Fatal(err)
			}
			html, plain := buf.String(), c.plainText()
			const notice = "This inbox isn’t monitored."
			if strings.Count(html, notice) != 1 || strings.Count(plain, notice) != 1 {
				t.Fatal("expected one unmonitored inbox notice in each format")
			}
			if link != "" && c.Link != s.origin+link {
				t.Fatal("unexpected resource link", c.Link)
			}
			fields := append([]string{c.Title, c.Body, c.Time, c.CTA, c.Link, c.Workspace}, details...)
			for _, field := range fields {
				if field == "" || !strings.Contains(html, field) || !strings.Contains(plain, field) {
					t.Fatal("missing message content")
				}
			}
			links := 1
			if event != "verify" {
				links++
				if c.StopLink == "" || !strings.Contains(plain, c.StopLink) || !strings.Contains(html, c.StopLink) {
					t.Fatal("missing stop link")
				}
				html = strings.ReplaceAll(html, c.StopLink, "#sample-only")
			} else if c.StopLink != "" {
				t.Fatal("stop proof in invitation")
			}
			if strings.Count(html, "href=") != links || strings.Count(html, "src=") != 2 || strings.Count(html, c.Link) != 1 || strings.Count(plain, c.Link) != 1 {
				t.Fatal("unexpected link or image count")
			}
			for _, name := range []string{"logo", "bot"} {
				if !strings.Contains(html, `src="https://app.example.invalid/assets/email-`+name+`-v1.png"`) {
					t.Fatal("unexpected artwork URL")
				}
			}
			if event == "verify" {
				if c.Expiry != "00:15 UTC on 27 Dec 2026" || c.Note == "" || !strings.Contains(html, c.Expiry) || !strings.Contains(plain, c.Expiry) || !strings.HasSuffix(plain, c.Link) {
					t.Fatal("confirmation details")
				}
				// No usable proof in the optional local design preview.
				html = strings.Replace(html, c.Link, "#sample-only", 1)
			} else if c.Expiry != "" || strings.Contains(html, "verify-email") {
				t.Fatal("unexpected confirmation")
			}
			if dir := os.Getenv("BRAND_PREVIEW_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, event+".html"), []byte(html), 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestMonitorEmailTimeout(t *testing.T) {
	s := fixture(t)
	d := delivery{event: "down", created: time.Now().UnixMilli(), data: Payload{TimedOut: true}}
	c, err := s.render("pilot", d)
	if err != nil || c.Body != "The latest check timed out." || c.Link != s.origin+"/app#monitors" {
		t.Fatal(c, err)
	}
}

func TestInfrastructureConditionAndMeasurement(t *testing.T) {
	s := fixture(t)
	d := delivery{recipient: "example", event: "infrastructure", created: 10000, data: Payload{Name: "api-mumbai", Problems: []string{"CPU at or above 75%"}, Measurements: []string{"CPU 92.0%", "Measured at 00:00:09 UTC"}}}
	for _, event := range []string{"infrastructure", "infrastructure_recovery"} {
		d.event = event
		c, err := s.render("sample", d)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err = htmlEmail.Execute(&buf, c); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"api-mumbai", "CPU at or above 75%", "CPU 92.0%", "Measured at 00:00:09 UTC", "sign-in required", c.StopLink} {
			if field == "" || !strings.Contains(c.plainText(), field) || !strings.Contains(buf.String(), field) {
				t.Fatal("missing email field", field)
			}
		}
		if event == "infrastructure" && !strings.Contains(c.Title, "CPU at or above 75%") {
			t.Fatal(c.Title)
		}
	}
}
