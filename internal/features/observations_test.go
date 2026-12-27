package features

import (
	"strings"
	"testing"
)

func TestObservationContract(t *testing.T) {
	const asset = "229bbbaa-a39c-4c6f-9d83-c0024a48d2f5"
	const ref = "622b5c40-1679-4715-8206-668431170380"
	valid := func() object {
		return object{
			"version": float64(1), "assetId": asset, "eventId": "event-1", "rule": "tls", "ruleVersion": "1.2.0",
			"observedAt": float64(500), "outcome": "pass", "evidenceRef": ref, "expiresAt": float64(600),
		}
	}
	// A late result retains its original expiry.
	got, err := parseObservation(valid(), 1000)
	if err != nil || got.ExpiresAt != 600 || got.ObservedAt != 500 || got.EvidenceRef != ref {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"version", float64(2)}, {"version", "1"}, {"eventId", ""}, {"assetId", "bad"},
		{"source", "injected"}, {"workspace", "other"}, {"receivedAt", float64(1)},
		{"payload", object{"secret": "sensitive"}}, {"rule", "sensitive/path"}, {"ruleVersion", ""},
		{"observedAt", nil}, {"observedAt", float64(1001)}, {"observedAt", 1.25},
		{"expiresAt", float64(500)}, {"expiresAt", float64(500 + 30*86400000 + 1)},
		{"outcome", "unknown"}, {"outcome", "gap"}, {"gapReason", "disconnected"},
		{"evidenceRef", "https://sensitive.invalid"}, {"evidenceRef", nil},
	} {
		data := valid()
		data[tc.key] = tc.value
		if _, err := parseObservation(data, 1000); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("invalid %s accepted or reflected", tc.key)
		}
	}
	gap := valid()
	delete(gap, "evidenceRef")
	delete(gap, "expiresAt")
	gap["outcome"] = "gap"
	gap["gapReason"] = "timeout"
	if e, err := parseObservation(gap, 1000); err != nil || e.GapReason != "timeout" || e.EvidenceRef != "" {
		t.Fatal(e, err)
	}
	gap["gapReason"] = "other"
	if _, err := parseObservation(gap, 1000); err == nil {
		t.Fatal("invalid reason")
	}
}
