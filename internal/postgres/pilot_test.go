package postgres

import (
	"testing"

	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

func TestPilotLabelsAreDisplayOnly(t *testing.T) {
	original := publicapi.Snapshot{Title: "down bad pilot", Description: "Live availability for down bad and its public endpoints."}
	page := original
	pilotPage("another", &page)
	if page.Title != original.Title || page.Description != original.Description {
		t.Fatal("other page changed")
	}
	pilotPage("pilot", &page)
	if page.Title != "pninefive pilot" || page.Description != "Live availability for pninefive and its public endpoints." {
		t.Fatal(page)
	}
	page.Title = "custom"
	pilotPage("pilot", &page)
	if page.Title != "custom" {
		t.Fatal("custom page changed")
	}
	const id = "b45b2937-b6df-40b1-bbb0-cf9bd0bd71df"
	const name = "down bad gateway"
	if pilotLabel("pilot", id, name) != "pninefive gateway" || pilotLabel("other", id, name) != name || pilotLabel("pilot", "not-the-monitor", name) != name || pilotLabel("pilot", id, "custom") != "custom" {
		t.Fatal("unexpected component mapping")
	}
}
