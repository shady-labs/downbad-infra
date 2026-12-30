package worker

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/network"
	"github.com/shady-labs/cockblock-api/internal/website"
)

// Existing checks join on their normal schedule. Spread enrollment across
// the first fifteen minutes without launching another probe or backfill job.
func (m monitor) eligible(now time.Time) bool {
	if m.Kind != "http" || m.Target == nil || m.Paused || !m.WebsiteEnabled || m.WebsiteID == "" || m.WebsiteSalt == "" ||
		m.Workspace == "demo" || m.WebsiteStart < 0 {
		return false
	}
	bucket := sha256.Sum256([]byte(m.WebsiteID))[0] % 15
	return now.UnixMilli() >= m.WebsiteStart+int64(bucket)*60000
}

func (m monitor) websiteContext(ctx context.Context) context.Context {
	key := sha256.Sum256([]byte(m.WebsiteSalt))
	return network.WithWebsite(ctx, key[:])
}

// Runs only after uptime commits. Registry access never holds a database lock.
// Failed collection does not replace the check, postpone its due time or send
// an outage. A later scheduled observation reconciles missing measurements.
func (w *Worker) observeWebsite(ctx context.Context, m monitor, facts *network.Website, at int64) {
	u, err := url.Parse(*m.Target)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var until, observed int64
	if registrationDomain(u.Hostname()) != "" {
		until, observed = w.registration(ctx, u.Hostname())
	}
	err = pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		return saveWebsite(ctx, tx, m, u, facts, at, until, observed)
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("Website measurements deferred")
	}
}

type siteCheck struct {
	Name      string `json:"name"`
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Fresh     int    `json:"freshForSeconds"`
}

type siteReading struct {
	Rule        string         `json:"rule"`
	Time        int64          `json:"at"`
	Outcome     string         `json:"outcome"`
	Facts       map[string]any `json:"facts"`
	Fingerprint string         `json:"fingerprint"`
}

func reading(rule string, at int64, pass bool, facts map[string]any) siteReading {
	outcome := "fail"
	if facts == nil {
		outcome = "gap"
		facts = map[string]any{}
	} else if pass {
		outcome = "pass"
	}
	return siteReading{Rule: rule, Time: at, Outcome: outcome, Facts: facts}
}

func websiteChecks(u *url.URL, period int) []siteCheck {
	fresh := max(3600, 3*period)
	return []siteCheck{
		{"certificate-expiry", u.Scheme == "https", true, fresh},
		{"https-settings", true, true, fresh},
		{"response-headers", true, true, fresh},
		{"dns-change", net.ParseIP(u.Hostname()) == nil, true, fresh},
		{"domain-expiry", registrationDomain(u.Hostname()) != "", true, 93600},
	}
}

// Compare DNS only against a human-approved fingerprint. Two consecutive
// matches for a new set are required before opening a drift finding.
func siteReadings(checks []siteCheck, site *network.Website, at, until, observed int64, approved, candidate string) ([]siteReading, string) {
	var out []siteReading
	var next string
	for _, c := range checks {
		if !c.Supported {
			continue
		}
		r := reading(c.Name, at, false, nil)
		switch {
		case c.Name == "domain-expiry":
			if observed == 0 {
				continue
			}
			r.Time = observed
			if until > 0 {
				r = reading(c.Name, observed, website.Validity(observed, until), map[string]any{"validUntil": until})
			}
		case site == nil:
		case c.Name == "certificate-expiry" && site.ValidUntil > 0:
			r = reading(c.Name, at, website.Validity(at, site.ValidUntil), map[string]any{"validUntil": site.ValidUntil})
		case c.Name == "https-settings":
			r = reading(c.Name, at, website.SecureTLS(site.TLS), map[string]any{"tls": site.TLS})
		case c.Name == "response-headers":
			r = reading(c.Name, at, website.HeadersPresent(site.HSTS, site.CSP, site.NoSniff), map[string]any{"hsts": site.HSTS, "csp": site.CSP, "noSniff": site.NoSniff})
		case c.Name == "dns-change" && site.DNS != "":
			changed := approved != "" && site.DNS != approved
			if changed {
				next = site.DNS
				if candidate != next {
					continue
				}
			}
			r = reading(c.Name, at, !changed, map[string]any{"changed": changed})
			r.Fingerprint = site.DNS
		}
		out = append(out, r)
	}
	return out, next
}
