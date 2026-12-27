package features

import "testing"

func TestFindingActions(t *testing.T) {
	const now int64 = 1000
	for _, data := range []object{
		{"action": "resolve"}, {"action": "reopen", "owner": "mine"}, {"action": "acknowledge", "actor": "user"},
		{"action": "assign", "owner": " "}, {"action": "assign", "owner": "team\nother"},
		{"action": "except", "reason": "", "expiresAt": 1001.0},
		{"action": "except", "reason": "defer", "expiresAt": 1000.0},
		{"action": "except", "reason": "defer", "expiresAt": 1001.5},
		{"action": "except", "reason": "defer", "expiresAt": "1002"},
		{"action": "except", "reason": "defer", "expiresAt": 1001.0, "workspace": "other"},
	} {
		if _, err := parseFindingChange(data, now); err == nil {
			t.Errorf("accepted invalid %s", data["action"])
		}
	}
	c, err := parseFindingChange(object{"action": "except", "reason": "  planned maintenance  ", "expiresAt": 1001.0}, now)
	if err != nil || c.reason != "planned maintenance" || c.until != 1001 {
		t.Fatal(c, err)
	}
}
