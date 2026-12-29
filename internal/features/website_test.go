package features

import (
	"strings"
	"testing"
)

func TestWebsiteMeasurements(t *testing.T) {
	const now = int64(1800000000000)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		rule  string
		facts object
		want  string
	}{
		{"certificate-expiry", object{"validUntil": float64(now + 30*86400000)}, "fail"},
		{"certificate-expiry", object{"validUntil": float64(now + 31*86400000)}, "pass"},
		{"domain-expiry", object{"validUntil": float64(now - 1)}, "fail"},
		{"domain-expiry", object{"validUntil": float64(0)}, ""},
		{"dns-change", object{"expected": a, "observed": b}, "fail"},
		{"dns-change", object{"expected": a, "observed": "invalid"}, ""},
		{"content-change", object{"expected": a, "observed": a, "optIn": true, "excludedSections": float64(3)}, "pass"},
		{"content-change", object{"expected": a, "observed": a, "optIn": false, "excludedSections": float64(1)}, ""},
		{"content-change", object{"expected": a, "observed": a, "optIn": true, "excludedSections": float64(9)}, ""},
		{"response-headers", object{"hsts": true, "csp": false, "noSniff": true}, "fail"},
		{"response-headers", object{"hsts": true, "csp": true, "noSniff": true}, "pass"},
		{"response-headers", object{"hsts": true, "noSniff": false}, ""},
		{"https-settings", object{"tls": "1.3"}, "pass"},
		{"https-settings", object{"tls": "none"}, "fail"},
		{"https-settings", object{"tls": "1.3", "url": "raw"}, ""},
	} {
		in := object{"assetId": uuid(), "eventId": "web-1", "rule": tc.rule, "observedAt": float64(now), "expiresAt": float64(now + 60000), "evidenceRef": uuid(), "facts": tc.facts}
		m, err := parseWebsite(in, now)
		if (tc.want == "") != (err != nil) || err == nil && m.event["outcome"] != tc.want {
			t.Errorf("%s expected %s, err=%v", tc.rule, tc.want, err)
		}
		if m.facts["expected"] != nil || m.facts["observed"] != nil {
			t.Fatal("private comparison leaked")
		}
	}
}
