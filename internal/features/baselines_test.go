package features

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestBaselineSettings(t *testing.T) {
	event := object{"version": float64(1), "assetId": "229bbbaa-a39c-4c6f-9d83-c0024a48d2f5",
		"eventId": "sample-1", "rule": "access", "ruleVersion": "v1", "outcome": "pass", "observedAt": float64(400),
		"evidenceRef": "622b5c40-1679-4715-8206-668431170380", "expiresAt": float64(600)}
	for _, setting := range []string{"exposure.internal", "authentication.mfa", "encryption.both", "updates.manual", "permissions.write", "isolation.shared", "environment-boundaries.separate"} {
		event["setting"] = setting
		e, err := parseObservation(event, 500)
		if err != nil || e.Setting != setting {
			t.Fatalf("setting %q was rejected", setting)
		}
		r := baselineReading{Setting: e.Setting}
		if category := r.normalize("access"); category != strings.Split(setting, ".")[0] {
			t.Fatal("incorrect category", category)
		}
	}
	for _, raw := range []any{"", nil, false, "exposure.raw-secret", "permissions.admin.secret", object{"raw": "secret"}} {
		event["setting"] = raw
		if _, err := parseObservation(event, 500); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("accepted or reflected unsupported setting")
		}
	}
	delete(event, "evidenceRef")
	delete(event, "expiresAt")
	event["setting"] = "authentication.none"
	event["outcome"] = "gap"
	event["gapReason"] = "unavailable"
	if _, err := parseObservation(event, 500); err == nil {
		t.Fatal("accepted a setting with missing data")
	}
}

func TestBaselineWebsiteDifferences(t *testing.T) {
	for _, tc := range []struct {
		rule, category string
		before, after  object
		change         string
	}{
		{"certificate-expiry", "encryption", object{"validUntil": 10}, object{"validUntil": 11}, "validUntil"},
		{"domain-expiry", "updates", object{"validUntil": 10}, object{"validUntil": 11}, "validUntil"},
		{"response-headers", "exposure", object{"hsts": true, "noSniff": true, "csp": true}, object{"hsts": true, "noSniff": true, "csp": false}, "csp"},
		{"https-settings", "encryption", object{"tls": "1.2"}, object{"tls": "1.3"}, "tls"},
		{"dns-change", "exposure", object{"changed": false}, object{"changed": true}, "fingerprint"},
		{"content-change", "updates", object{"excludedSections": 1}, object{"excludedSections": 2}, "excludedSections"},
	} {
		before := baselineReading{Facts: tc.before}
		now := baselineReading{Facts: tc.after}
		if tc.rule == "dns-change" || tc.rule == "content-change" {
			before.fingerprint, now.fingerprint = "private-value", "private-value"
			if tc.rule == "dns-change" {
				now.fingerprint = "private-change"
			}
		}
		now.Facts["raw"] = "private-data"
		if before.normalize(tc.rule) != tc.category || now.normalize(tc.rule) != tc.category {
			t.Fatal("wrong category", tc.rule)
		}
		if got := now.differences(before, "website", tc.rule); !slices.Equal(got, []string{tc.change}) {
			t.Fatal(tc.rule, got)
		}
		if b, err := json.Marshal(now); err != nil || strings.Contains(string(b), "private") {
			t.Fatal("sensitive field in baseline")
		}
	}
	for _, r := range []baselineReading{{}, {Facts: object{}}, {Facts: object{"changed": false}}} {
		if r.normalize("dns-change") != "" {
			t.Fatal("missing fingerprint")
		}
	}
}

func TestBaselineDNSVerdict(t *testing.T) {
	approved := baselineReading{Outcome: "fail", Version: "v1", fingerprint: "same"}
	next := approved
	next.Outcome = "pass"
	if got := next.differences(approved, "website", "dns-change"); !slices.Equal(got, []string{"outcome"}) {
		t.Fatal("external verdict lost", got)
	}
	next.Version = "v2"
	next.fingerprint = "different"
	if got := next.differences(approved, "uptime:iad1", "dns-change"); !slices.Equal(got, []string{"ruleVersion", "fingerprint"}) {
		t.Fatal("managed DNS drift", got)
	}
}
