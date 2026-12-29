package endpoint

import (
	"strings"
	"testing"
)

func TestReviewedTarget(t *testing.T) {
	host := strings.Repeat("a", 50) + "." + strings.Repeat("b", 40) + ".example"
	got, ok := Parse("https://" + host)
	if !ok || got.Name != host[:80] || got.Address != "https://"+host+"/" || !SameTarget(got.Address, "http", "https://"+host) {
		t.Fatal("canonical URL or display label changed")
	}
	if SameTarget(got.Address, "tcp", got.Address) || SameTarget(got.Address, "http", got.Address+"other") {
		t.Fatal("substituted endpoint")
	}
}
