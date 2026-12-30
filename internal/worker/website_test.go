package worker

import (
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/network"
)

func TestAutomaticWebsite(t *testing.T) {
	f := setup(t)
	f.seed()
	// The first monitor predates rollout. No real hostname or network call.
	f.now = f.now.Add(16 * time.Minute)
	site := &network.Website{TLS: "1.3", ValidUntil: f.now.Add(90 * 24 * time.Hour).UnixMilli(), HSTS: true, CSP: true, NoSniff: true, DNS: strings.Repeat("a", 64)}
	run := func(facts *network.Website) monitor {
		t.Helper()
		f.exec("UPDATE overline.monitors SET due=0 WHERE workspace=$1")
		m := f.claim()
		ms := 70
		r := network.Result{Website: facts, Code: 200, Latency: &ms, Duration: &ms, State: "operational", Region: "iad1"}
		if err := f.recordCheck(f.ctx, m, r, f.now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(30 * time.Second)
		return m
	}
	assertFinding := func(status string) {
		t.Helper()
		var got string
		if err := f.pool.QueryRow(f.ctx, "SELECT status FROM overline.security_findings WHERE workspace=$1 AND rule='certificate-expiry'", f.workspace).Scan(&got); err != nil || got != status {
			t.Fatalf("certificate status %q, want %q: %v", got, status, err)
		}
	}
	f.exec(`INSERT INTO overline.security_notification_routes(workspace,subscription,environment,minimum_severity,actor,created)
 VALUES ($1,'hook','monitored','high','user:fixture',0)`)
	m := run(site)
	f.count("security_assets", 1)
	f.count("security_observations", 4)
	f.count("security_findings", 0)
	run(site)
	f.count("security_observations", 4)
	site.ValidUntil = f.now.Add(5 * 24 * time.Hour).UnixMilli()
	run(site)
	run(site)
	f.count("security_observations", 5)
	assertFinding("open")
	f.count("security_notifications", 2)
	run(nil) // an older probe can still report a healthy 200
	assertFinding("open")
	site.ValidUntil = f.now.Add(90 * 24 * time.Hour).UnixMilli()
	run(site)
	assertFinding("resolved")
	f.count("security_notifications", 3)
	f.count("checks", 6)
	f.count("incidents", 0)
	f.count("outbox", 0)
	var state string
	if err := f.pool.QueryRow(f.ctx, "SELECT state FROM overline.monitors WHERE workspace=$1", f.workspace).Scan(&state); err != nil || state != "operational" {
		t.Fatal("uptime changed", state, err)
	}

	// Only a reviewed DNS baseline can generate a change finding.
	f.exec(`INSERT INTO overline.security_baselines(workspace,asset_id,environment,rule,category,revision,observation_id,accepted_by,accepted_at)
 SELECT workspace,asset_id,'monitored',rule,'exposure',1,id,'user:fixture',$2 FROM overline.security_observations
 WHERE workspace=$1 AND rule='dns-change' AND outcome='pass' ORDER BY observed_at DESC LIMIT 1`, f.now.UnixMilli())
	site.DNS = strings.Repeat("b", 64)
	run(site)
	f.count("security_findings", 1)
	site.DNS = strings.Repeat("c", 64)
	run(site)
	f.count("security_findings", 1)
	run(site)
	f.count("security_findings", 2)
	f.exec("UPDATE overline.monitors SET website_enabled=false WHERE workspace=$1")
	run(site)
	f.count("security_assets", 1)
	f.exec("UPDATE overline.monitors SET target='https://new.invalid',website_enabled=true WHERE workspace=$1")
	f.observeWebsite(f.ctx, m, site, f.now.UnixMilli())
	next := run(site)
	if next.WebsiteID == m.WebsiteID || next.WebsiteSalt == m.WebsiteSalt {
		t.Fatal("reused previous target")
	}
	f.count("security_assets", 2)
	f.exec("DELETE FROM overline.monitors WHERE workspace=$1")
	f.seedMonitorForWebsite()
	run(&network.Website{TLS: "none"})
	f.count("security_assets", 3)
	f.count("security_baselines", 1)
}

func (f *fixture) seedMonitorForWebsite() {
	f.exec(`INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,state,created,due)
 VALUES($1,'new','HTTP','http','http://192.0.2.1',30,8,500,2,false,'operational',0,0)`)
}

func TestWebsiteRollout(t *testing.T) {
	target := "https://example.invalid"
	m := monitor{Workspace: "tenant", Kind: "http", Target: &target, WebsiteEnabled: true, WebsiteID: "rollout", WebsiteSalt: "salt", WebsiteStart: 1}
	now := time.Unix(1000, 0)
	if !m.eligible(now) {
		t.Fatal("missing scheduled coverage")
	}
	for _, change := range []func(*monitor){
		func(m *monitor) { m.Kind = "tcp" }, func(m *monitor) { m.Kind = "heartbeat" }, func(m *monitor) { m.Paused = true },
		func(m *monitor) { m.Workspace = "demo" }, func(m *monitor) { m.WebsiteEnabled = false }, func(m *monitor) { m.WebsiteStart = -1 },
		func(m *monitor) { m.WebsiteStart = now.Add(time.Minute).UnixMilli() },
	} {
		n := m
		change(&n)
		if n.eligible(now) {
			t.Fatal("ineligible monitor selected")
		}
	}
}

// Measure the incremental database path with the same precomputed response.
// No network or registry access. Only the first unchanged sample should write.
func TestWebsiteCost(t *testing.T) {
	f := setup(t)
	f.seed()
	f.now = f.now.Add(16 * time.Minute)
	f.exec(`UPDATE overline.monitors SET name='https://example.invalid/?private=1' WHERE workspace=$1`)
	const samples = 12
	r := network.Result{Code: 200, Region: "iad1", State: "operational", Website: &network.Website{TLS: "1.3", ValidUntil: f.now.Add(90 * 24 * time.Hour).UnixMilli(), HSTS: true, CSP: true, NoSniff: true, DNS: strings.Repeat("d", 64)}}
	for _, enabled := range []bool{false, true} {
		f.exec(`UPDATE overline.monitors SET website_enabled=$2 WHERE workspace=$1`, enabled)
		var elapsed time.Duration
		for range samples {
			m := f.claim()
			start := time.Now()
			if err := f.recordCheck(f.ctx, m, r, f.now.UnixMilli()); err != nil {
				t.Fatal(err)
			}
			elapsed += time.Since(start)
			f.now = f.now.Add(30 * time.Second)
		}
		t.Logf("recordCheck enabled=%t mean=%v samples=%d", enabled, elapsed/samples, samples)
		if !enabled {
			f.count("checks", samples)
			f.count("security_assets", 0)
			f.count("security_observations", 0)
		}
	}
	f.count("checks", samples*2)
	f.count("security_assets", 1)
	f.count("security_observations", 4)
	f.count("website_observations", 4)
	var name string
	if err := f.pool.QueryRow(f.ctx, `SELECT name FROM overline.security_assets WHERE workspace=$1`, f.workspace).Scan(&name); err != nil || name != "HTTP monitor" {
		t.Fatal("unsafe asset name", err)
	}
}
