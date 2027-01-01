package worker

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/network"
	"github.com/shady-labs/cockblock-api/internal/outbox"
	"github.com/shady-labs/cockblock-api/internal/regional"
)

func TestManagedRegionalIsolation(t *testing.T) {
	f := setup(t)
	f.seed()
	f.exec(`UPDATE overline.monitors SET period=300,website_enabled=false WHERE workspace=$1`)
	f.exec(`INSERT INTO overline.monitor_regions(workspace,monitor,region,due) VALUES($1,'api','bom1',0)`)
	claim := func() monitor {
		t.Helper()
		got, err := f.claimRegional(f.ctx, f.workspace, f.now, 1)
		if err != nil || len(got) != 1 || got[0].Region != "bom1" {
			t.Fatalf("secondary claim: %v, %v", got, err)
		}
		return got[0]
	}
	record := func(m monitor, result network.Result) {
		t.Helper()
		if err := f.recordRegional(f.ctx, m, result, f.now.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	first := claim()
	record(first, network.Result{Region: "sin1", State: "operational", Latency: new(10), Code: 200})
	record(first, network.Result{Region: "bom1", State: "operational", Latency: new(10), Code: 200})
	f.count("regional_checks", 1)
	var gap bool
	if err := f.pool.QueryRow(f.ctx, `SELECT r.state='gap' AND r.latency IS NULL AND r.http_status IS NULL AND l.coverage_gap=r.time
 FROM overline.regional_checks r JOIN overline.monitor_regions l USING(workspace,monitor,region) WHERE r.workspace=$1`,
		f.workspace).Scan(&gap); err != nil || !gap {
		t.Fatal("wrong-region reply was not recorded as a coverage gap", err)
	}

	f.now = f.now.Add(5 * time.Minute)
	second := claim()
	down := network.Result{Region: "bom1", State: "down", Code: 503, Duration: new(19), Phases: &network.Timings{TLSMs: new(3)}}
	record(second, down)
	record(second, down)
	f.count("regional_checks", 2)
	var stored bool
	if err := f.pool.QueryRow(f.ctx, `SELECT r.http_status=503 AND r.tls_ms=3 AND l.coverage_gap IS NULL AND l.checked=r.time
 FROM overline.regional_checks r JOIN overline.monitor_regions l USING(workspace,monitor,region)
 WHERE r.workspace=$1 AND r.state='down'`, f.workspace).Scan(&stored); err != nil || !stored {
		t.Fatal("secondary failure or timings were lost", err)
	}
	f.count("checks", 0)
	f.count("incidents", 0)
	f.count("outbox", 0)
	if err := f.pool.QueryRow(f.ctx, `SELECT state='operational' AND checked IS NULL AND coverage_gap IS NULL
 FROM overline.monitors WHERE workspace=$1`, f.workspace).Scan(&stored); err != nil || !stored {
		t.Fatal("secondary updated the primary", err)
	}

	f.now = f.now.Add(5 * time.Minute)
	third := claim()
	f.exec(`UPDATE overline.monitors SET target='https://changed.invalid/health' WHERE workspace=$1`)
	record(third, down)
	var late int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM overline.regional_checks WHERE workspace=$1 AND time=$2`,
		f.workspace, f.now.UnixMilli()).Scan(&late); err != nil || late != 0 {
		t.Fatal("late result for previous target was accepted", err)
	}
}

func TestManagedAutoPromotion(t *testing.T) {
	t.Setenv("VERCEL_REGION", "iad1")
	f := setup(t)
	f.seed()
	now := f.now.UnixMilli()
	f.exec(`UPDATE overline.monitors SET period=300,region='bom1',region_mode='auto',website_enabled=false,slow=200,
  state='degraded',checked=$2,due=$2::bigint+300000 WHERE workspace=$1`, now)
	f.exec(`INSERT INTO overline.monitor_regions(workspace,monitor,region,due,checked) VALUES($1,'api','iad1',$2::bigint+300000,$2)`, now)
	f.exec(`INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,probe_region,http_status,duration_ms)
 SELECT $1,'api',$2::bigint-300000*n,'degraded',250,'HTTP 200','bom1',200,250 FROM generate_series(0,2) n`, now)
	f.exec(`INSERT INTO overline.regional_checks(workspace,monitor,region,time,state,latency,http_status,duration_ms)
 SELECT $1,'api','iad1',$2::bigint-300000*n,'operational',100,200,100 FROM generate_series(0,1) n`, now)
	snapshot := monitor{Workspace: f.workspace, ID: "api", Region: "bom1", Target: new("https://example.invalid"), Period: 300, Timeout: 8, Slow: 200}
	selectRegion := func() {
		t.Helper()
		if err := pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
			return selectAutoRegion(f.ctx, tx, snapshot, now)
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertRegion := func(expected string) {
		t.Helper()
		var actual string
		if err := f.pool.QueryRow(f.ctx, `SELECT region FROM overline.monitors WHERE workspace=$1`, f.workspace).Scan(&actual); err != nil || actual != expected {
			t.Fatalf("primary region = %q, want %q: %v", actual, expected, err)
		}
	}
	selectRegion()
	assertRegion("bom1")
	// A missing opportunity may not be skipped to stitch old readings into a win.
	f.exec(`INSERT INTO overline.regional_checks(workspace,monitor,region,time,state) VALUES($1,'api','iad1',$2,'gap')`, now-600000)
	selectRegion()
	assertRegion("bom1")

	f.exec(`DELETE FROM overline.regional_checks WHERE workspace=$1 AND state='gap'`)
	f.exec(`INSERT INTO overline.regional_checks(workspace,monitor,region,time,state,latency,http_status,duration_ms)
 VALUES($1,'api','iad1',$2,'operational',100,200,100)`, now-600000)
	f.exec(`INSERT INTO overline.incidents(workspace,id,monitor,title,impact,state,published,automatic,opened)
 VALUES($1,'incident','api','Demo outage','major','investigating',false,true,$2)`, now-700000)
	selectRegion()
	assertRegion("bom1")
	f.exec(`UPDATE overline.incidents SET state='resolved',resolved=$2 WHERE workspace=$1`, now)
	selectRegion()
	assertRegion("iad1")

	var selected string
	if err := f.pool.QueryRow(f.ctx, `SELECT region FROM overline.monitor_regions WHERE workspace=$1 AND NOT auto_candidate`, f.workspace).Scan(&selected); err != nil || selected != "bom1" {
		t.Fatal("promoting an explicit secondary lost the previous comparison source", selected, err)
	}
	f.count("checks", 3)
	f.count("regional_checks", 3)
	f.count("incidents", 1)
	f.count("outbox", 0)
}

func TestManagedTrialsReserveUnoccupiedCapacity(t *testing.T) {
	occupied := setup(t)
	occupied.seed()
	occupied.exec(`UPDATE overline.monitors SET region='bom1',period=300 WHERE workspace=$1`)
	f := setup(t)
	f.seed()
	f.exec(`UPDATE overline.monitors SET region_mode='auto',period=300 WHERE workspace=$1`)
	m := monitor{Workspace: f.workspace, ID: "api", Region: regional.Default, Period: 300}
	if err := pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		return scheduleRegionTrials(f.ctx, tx, m, []string{regional.Default, "bom1", "sin1"}, f.now.UnixMilli())
	}); err != nil {
		t.Fatal(err)
	}
	f.count("monitor_regions", 1)
	rows, err := f.claimRegional(f.ctx, f.workspace, f.now, 2)
	if err != nil || len(rows) != 1 || rows[0].Region != "sin1" {
		t.Fatalf("trial capacity: %v %v", rows, err)
	}
	f.now = f.now.Add(31 * time.Minute)
	rows, err = f.claimRegional(f.ctx, f.workspace, f.now, 2)
	if err != nil || len(rows) != 0 {
		t.Fatalf("expired trial was claimable: %v %v", rows, err)
	}
}

// The same cycle issues one work item per selected source. Comparison work
// adds diagnostic rows, leaving the primary sample and alert queues unchanged.
func TestManagedRegionalCost(t *testing.T) {
	f := setup(t)
	f.seed()
	f.exec(`UPDATE overline.monitors SET period=300,website_enabled=false WHERE workspace=$1`)
	// Keep the synthetic worker clock behind wall time. The subsequent
	// previous-binary rehearsal uses the same runtime heartbeat ledger.
	f.now = f.now.Add(-6 * time.Minute)
	f.Worker.now = func() time.Time { return f.now }
	f.Worker.email = nil
	f.Worker.send = func(context.Context, outbox.Delivery) outbox.Result {
		return outbox.Result{OK: true}
	}
	var calls atomic.Int64
	f.probe = func(_ context.Context, m monitor, _ time.Time) network.Result {
		if m.Workspace == f.workspace {
			calls.Add(1)
		}
		return network.Result{Region: m.Region, State: "operational", Code: 200, Duration: new(60), Latency: new(60)}
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), "DELETE FROM overline.runtime WHERE key='probe_bom1'"); err != nil {
			t.Error(err)
		}
	})
	if err := f.Tick(f.ctx); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("primary-only calls = %d, want 1", calls.Load())
	}
	f.count("checks", 1)
	f.count("regional_checks", 0)

	f.now = f.now.Add(5 * time.Minute)
	f.exec(`INSERT INTO overline.monitor_regions(workspace,monitor,region,due) VALUES($1,'api','bom1',$2)`, f.now.UnixMilli())
	if err := f.Tick(f.ctx); err != nil {
		t.Fatal(err)
	}
	if additional := calls.Load() - 1; additional != 2 {
		t.Fatalf("calls with one secondary = %d, want 2", additional)
	}
	f.count("checks", 2)
	f.count("regional_checks", 1)
	f.count("incidents", 0)
	f.count("outbox", 0)
}
