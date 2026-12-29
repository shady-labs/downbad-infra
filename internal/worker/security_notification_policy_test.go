package worker

import "testing"

// Synthetic comparison only. Assume a human acknowledges each message two
// minutes after delivery and each event is replayed twice under the same ID.
func TestSecurityNotificationsPolicy(t *testing.T) {
	opened := []int{1, 4, 6, 8, 11, 32}
	for _, policy := range []struct {
		name                         string
		window, messages, withinFive int
	}{
		{"immediate", 1, 6, 6},
		{"grouped", 5, 4, 3},
		{"digest", 60, 1, 0},
	} {
		seen, messages := map[int]bool{}, map[int]bool{}
		var duplicates, acknowledged int
		for range 3 {
			for id, minute := range opened {
				if seen[id] {
					duplicates++
					continue
				}
				seen[id] = true
				delivered := ((minute + policy.window - 1) / policy.window) * policy.window
				messages[delivered] = true
				if delivered+2-minute <= 5 {
					acknowledged++
				}
			}
		}
		t.Logf("%s: %d messages, %d/18 duplicates suppressed, %d/6 acknowledged within 5 min", policy.name, len(messages), duplicates, acknowledged)
		if duplicates != 12 || len(messages) != policy.messages || acknowledged != policy.withinFive {
			t.Errorf("%s assumptions changed, review docs/security-notifications.md", policy.name)
		}
	}
}
