package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

func checkRegionalMonitors(f developerFixture, owner, other, session, foreignSession, readKey string) {
	f.t.Helper()
	const origin = "http://localhost:3000"
	const path = "/app/api/monitors"
	const target = "https://regional-check.example.invalid/"
	for _, probe := range []struct{ suffix, host string }{
		{"BOM1", "bom1.probe.pninefive.xyz"},
		{"SIN1", "sin1.probe.pninefive.xyz"},
	} {
		f.t.Setenv("OVERLINE_PROBE_"+probe.suffix+"_HOST", probe.host)
		f.t.Setenv("OVERLINE_PROBE_"+probe.suffix+"_VERIFIED", probe.host)
		f.t.Setenv("OVERLINE_PROBE_"+probe.suffix+"_KEY", strings.Repeat("x", 32))
	}
	type responseMonitor struct {
		ID               string
		Region           string
		RegionMode       string
		SecondaryRegions []string
		Target           string
	}
	type regionalHistory struct {
		Primary string
		Sources []struct {
			Region      string
			CoverageGap *int64
			CheckedAt   *int64
			Items       []monitorapi.Check
			Analytics   *struct{ Total, Passing int }
		}
	}
	readMonitor := func(raw string) (m responseMonitor) {
		f.t.Helper()
		if err := json.Unmarshal([]byte(raw), &m); err != nil || m.ID == "" {
			f.t.Fatal("invalid monitor response", err)
		}
		return m
	}
	readHistory := func(raw string) (history regionalHistory) {
		f.t.Helper()
		if err := json.Unmarshal([]byte(raw), &history); err != nil {
			f.t.Fatal("invalid regional response", err)
		}
		return history
	}
	remove := func(id, workspace string) {
		f.exec("DELETE FROM overline.monitors WHERE workspace=$1 AND id=$2", workspace, id)
	}
	legacy := readMonitor(f.request("POST", path, session, "", `{"type":"http","name":"Fixture legacy pinned","target":"`+target+`","region":"sin1","intervalSeconds":300}`, origin, 201, owner))
	defer remove(legacy.ID, owner)
	if legacy.Region != "sin1" || legacy.RegionMode != "pinned" {
		f.t.Fatal("legacy explicit choice did not pin Singapore")
	}
	auto := readMonitor(f.request("POST", path, session, "", `{"type":"http","name":"Fixture automatic","target":"`+target+`","regionMode":"auto","intervalSeconds":300,"secondaryRegions":["bom1"]}`, origin, 201, owner))
	defer remove(auto.ID, owner)
	if auto.Region != "iad1" || auto.RegionMode != "auto" || !slices.Equal(auto.SecondaryRegions, []string{"bom1"}) {
		f.t.Fatal("unexpected new automatic monitor configuration")
	}
	endpoint := path + "/" + auto.ID
	for _, bad := range []string{
		`{"secondaryRegions":["iad1"]}`,
		`{"secondaryRegions":["bom1","bom1"]}`,
		`{"secondaryRegions":["delhi"]}`,
		`{"regionMode":"fastest"}`,
		`{"regionMode":"auto","region":"iad1"}`,
		`{"intervalSeconds":120}`,
		`{"timeoutSeconds":10}`,
	} {
		f.request("PATCH", endpoint, session, "", bad, origin, 400, owner)
	}

	// Primary and secondary roles compete for the same remote reservation
	// across workspaces. Neither rejected request changes the existing monitor.
	f.request("POST", path, foreignSession, "", `{"type":"http","name":"Fixture capacity","target":"`+target+`","region":"bom1","intervalSeconds":300}`, origin, 409, other)
	f.request("PATCH", endpoint, session, "", `{"secondaryRegions":["sin1"]}`, origin, 409, owner)
	detail := readMonitor(f.request("GET", endpoint, session, "", "", origin, 200, owner))
	if !slices.Equal(detail.SecondaryRegions, []string{"bom1"}) || detail.Region != "iad1" {
		f.t.Fatal("a rejected edit disturbed the admitted configuration")
	}
	historyEndpoint := endpoint + "/regions?range=live"
	f.request("GET", historyEndpoint, foreignSession, "", "", origin, 404, other)
	f.request("GET", historyEndpoint, "", "", "", origin, 401)
	keyPath := "/v1/monitors/" + auto.ID
	noSamples := readHistory(f.request("GET", keyPath+"/regions?range=live", "", readKey, "", "", 200))
	if noSamples.Primary != "iad1" || len(noSamples.Sources) != 2 {
		f.t.Fatalf("unexpected empty regional history: %#v", noSamples)
	}
	for _, source := range noSamples.Sources {
		if len(source.Items) != 0 || source.CheckedAt != nil {
			f.t.Fatal("empty source reported a check")
		}
	}
	f.request("GET", endpoint+"/regions?range=unknown", session, "", "", origin, 400, owner)

	now := time.Now().UnixMilli() - 1000
	f.exec(`INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,probe_region,http_status,duration_ms)
VALUES($1,$2,$3,'operational',42,'HTTP 200','iad1',200,42)`, owner, auto.ID, now)
	f.exec("UPDATE overline.monitors SET checked=$3,state='operational' WHERE workspace=$1 AND id=$2", owner, auto.ID, now)
	f.exec(`INSERT INTO overline.regional_checks(workspace,monitor,region,time,state,detail,http_status,duration_ms)
VALUES($1,$2,'bom1',$3,'down','HTTP 503',503,190),($1,$2,'bom1',$3::bigint+1,'gap','',NULL,NULL)`, owner, auto.ID, now)
	f.exec(`UPDATE overline.monitor_regions SET checked=$3,coverage_gap=$3::bigint+1
WHERE workspace=$1 AND monitor=$2 AND region='bom1'`, owner, auto.ID, now)

	// A Mumbai-only failure and a newer gap remain visible as Mumbai signals.
	// Existing history and monitor state still follow the primary.
	history := readHistory(f.request("GET", historyEndpoint, session, "", "", origin, 200, owner))
	if history.Primary != "iad1" || len(history.Sources) != 2 {
		f.t.Fatalf("unexpected populated regional history: %#v", history)
	}
	for _, source := range history.Sources {
		if source.CheckedAt == nil || *source.CheckedAt != now {
			f.t.Fatal("source timestamps were not retained")
		}
		checks := source.Items
		switch source.Region {
		case "iad1":
			if source.CoverageGap != nil || len(checks) != 1 || checks[0].State != "operational" {
				f.t.Fatal("secondary results entered the primary read")
			}
		case "bom1":
			if source.CoverageGap == nil || *source.CoverageGap != now+1 || !slices.ContainsFunc(checks, func(sample monitorapi.Check) bool {
				return sample.State == "down" && sample.HTTPStatus != nil && *sample.HTTPStatus == 503
			}) {
				f.t.Fatal("missing regional failure or coverage gap")
			}
		default:
			f.t.Fatalf("unexpected source: %q", source.Region)
		}
	}
	raw := f.request("GET", keyPath+"/checks", "", readKey, "", "", 200)
	var oldHistory struct{ Items []monitorapi.Check }
	if err := json.Unmarshal([]byte(raw), &oldHistory); err != nil ||
		len(oldHistory.Items) != 1 || oldHistory.Items[0].State != "operational" {
		f.t.Fatal("legacy history changed", err)
	}

	listRaw := f.request("GET", "/v1/monitors?recentChecks=1", "", readKey, "", "", 200)
	var list struct {
		Items              []monitorapi.Monitor
		RegionalMonitoring bool
	}
	if err := json.Unmarshal([]byte(listRaw), &list); err != nil || !list.RegionalMonitoring {
		f.t.Fatal("missing supported regional capability", err)
	}
	at := slices.IndexFunc(list.Items, func(m monitorapi.Monitor) bool { return m.ID == auto.ID })
	if at < 0 || list.Items[at].RecentChecks == nil || len(*list.Items[at].RecentChecks) != 1 {
		f.t.Fatal("missing current primary in monitor summary")
	}
	primary := (*list.Items[at].RecentChecks)[0]
	if primary.Region == nil || *primary.Region != "iad1" || primary.State != "operational" {
		f.t.Fatal("the summary did not use the observed primary location")
	}
	hour := readHistory(f.request("GET", endpoint+"/regions?range=1h", session, "", "", origin, 200, owner))
	if len(hour.Sources) != 2 {
		f.t.Fatal("historical range omitted a configured source")
	}
	for _, source := range hour.Sources {
		passing := 0
		if source.Region == "iad1" {
			passing = 1
		}
		if source.Analytics == nil || source.Analytics.Total != 1 || source.Analytics.Passing != passing {
			f.t.Fatal("regional analytics combined sources or counted a gap as a check")
		}
	}

	// Changing primary preserves readings for the same target and source.
	pinMumbai := readMonitor(f.request("PATCH", endpoint, session, "",
		`{"region":"bom1","regionMode":"pinned","secondaryRegions":["iad1"]}`, origin, 200, owner))
	if pinMumbai.Region != "bom1" || pinMumbai.RegionMode != "pinned" || !slices.Equal(pinMumbai.SecondaryRegions, []string{"iad1"}) {
		f.t.Fatal("changing the primary lost or duplicated a source")
	}
	pinnedHistory := readHistory(f.request("GET", historyEndpoint, session, "", "", origin, 200, owner))
	if pinnedHistory.Primary != "bom1" || len(pinnedHistory.Sources) != 2 {
		f.t.Fatal("the changed primary did not appear in regional history")
	}
	for _, source := range pinnedHistory.Sources {
		if len(source.Items) == 0 || source.Items[0].Region == nil || *source.Items[0].Region != source.Region {
			f.t.Fatal("the primary change discarded or relabeled same-target history")
		}
	}
	f.request("PATCH", endpoint, session, "", `{"region":"iad1","secondaryRegions":["bom1"]}`, origin, 200, owner)

	change := fmt.Sprintf(`{"target":"https://new-check.example.invalid/","expectedTarget":%q,"replaceTarget":true}`, target)
	result := readMonitor(f.request("PATCH", endpoint, session, "", change, origin, 200, owner))
	if result.Target == target || !slices.Equal(result.SecondaryRegions, []string{"bom1"}) {
		f.t.Fatal("retarget lost policy or did not change target")
	}
	for _, source := range readHistory(f.request("GET", historyEndpoint, session, "", "", origin, 200, owner)).Sources {
		if len(source.Items) != 0 || source.CheckedAt != nil || source.CoverageGap != nil {
			f.t.Fatal("a previous URL leaked history into the new target")
		}
	}
}
