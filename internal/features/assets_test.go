package features

import (
	"slices"
	"testing"
)

func TestInventoryCoverage(t *testing.T) {
	const now int64 = 100000
	stamp := func(n int64) *int64 { return &n }
	enabled := func(n *int64) assetCheck {
		return assetCheck{Supported: true, Enabled: true, FreshForSeconds: 60, LastResultAt: n}
	}
	items := []inventoryAsset{{Checks: []assetCheck{
		{Supported: false, Enabled: false, LastResultAt: stamp(now)},
		{Supported: true, Enabled: false, LastResultAt: stamp(now)},
	}}}
	if c := inventoryCoverage(items, now); c != (assetCoverage{Unsupported: 1, Disabled: 1}) {
		t.Fatalf("zero denominator: %+v", c)
	}
	items = append(items, inventoryAsset{Checks: []assetCheck{enabled(stamp(now - 59999))}},
		inventoryAsset{Checks: []assetCheck{enabled(stamp(now - 60000)), enabled(nil), enabled(stamp(now + 2))}})
	c := inventoryCoverage(items, now)
	if c.Ratio == nil || *c.Ratio != 0.25 || c.ApplicableEnabled != 4 || c.Fresh != 1 || c.Stale != 1 || c.Pending != 2 || c.Disabled != 1 || c.Unsupported != 1 {
		t.Fatalf("mixed coverage: %+v", c)
	}
	var states []string
	for _, item := range items {
		for _, check := range item.Checks {
			states = append(states, check.State)
		}
	}
	if !slices.Equal(states, []string{"unsupported", "disabled", "fresh", "stale", "pending", "pending"}) {
		t.Fatal(states)
	}
	if c := inventoryCoverage(items, now+1); c.Ratio == nil || *c.Ratio != 0 || c.Stale != 2 || c.Pending != 2 {
		t.Fatalf("expiry without another write: %+v", c)
	}
}

func TestInventoryInput(t *testing.T) {
	fixture := func() (object, object) {
		c := object{"name": "tls", "enabled": true, "supported": true, "freshForSeconds": float64(60), "lastResultAt": float64(10)}
		return object{"kind": "host", "owner": "ops", "environment": "prod", "source": "manual", "sourceId": "1", "name": "example.invalid", "checks": []any{c}}, c
	}
	for _, kind := range []string{"domain", "service", "host", "identity"} {
		a, _ := fixture()
		a["kind"] = kind
		got, err := parseAsset(a, 11)
		if err != nil || got.Kind != kind || got.LastObservedAt == nil || *got.LastObservedAt != 10 {
			t.Fatal(kind, err)
		}
	}
	for _, tc := range []struct {
		check bool
		key   string
		value any
	}{
		{false, "workspace", "other"}, {false, "kind", "unknown"}, {false, "owner", ""}, {false, "sourceId", "/bad"}, {false, "name", "https://example.invalid?token=private"},
		{false, "lastObservedAt", float64(9)}, {false, "lastObservedAt", float64(12)}, {false, "checks", make([]any, 33)},
		{true, "payload", "private"}, {true, "enabled", nil}, {true, "supported", "yes"}, {true, "lastResultAt", float64(12)},
		{true, "freshForSeconds", float64(0)}, {true, "freshForSeconds", 1.5}, {true, "state", "fresh"},
	} {
		a, c := fixture()
		if tc.check {
			c[tc.key] = tc.value
		} else {
			a[tc.key] = tc.value
		}
		if _, err := parseAsset(a, 11); err == nil {
			t.Errorf("accepted invalid %s", tc.key)
		}
	}
}
