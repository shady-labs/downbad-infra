package postgres

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// Run only inside TestRadarVisibility's disposable loopback fixture.
func checkRadarCutover(t *testing.T, ctx context.Context, db *Store) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	script := func(file string, wantSuccess bool) {
		t.Helper()
		sql, err := os.ReadFile("../../scripts/radar/" + file + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.pool.Exec(ctx, string(sql)); (err == nil) != wantSuccess {
			t.Fatalf("%s expected success=%v: %v", file, wantSuccess, err)
		}
	}
	read := func(n int) []RadarItem {
		t.Helper()
		items, err := db.Radar(ctx)
		if err != nil || len(items) != n {
			t.Fatalf("expected %d got %d: %v", n, len(items), err)
		}
		return items
	}
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created,page_enabled) VALUES ('other-radar','fixture-other-radar','Other',0,true)")
	defer exec("DELETE FROM overline.workspaces WHERE slug='other-radar'")
	defer exec("DELETE FROM overline.monitors WHERE workspace IN ('pilot','other-radar')")
	defer exec("DELETE FROM overline.runtime WHERE key='radar_apex_since'")
	exec("UPDATE overline.workspaces SET monitor_limit=100 WHERE slug='pilot'")
	const insert = `INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,state)
 VALUES($1,$2,$3,'http',$4,120,8,500,2,$5,0,123456,'operational')`
	for _, item := range original {
		exec(insert, "pilot", item.id, item.label, item.url, item.slug != "status")
		exec("INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail) VALUES('pilot',$1,$2,'operational',900,'legacy')", item.id, time.Now().UnixMilli()-3600000)
	}
	third := catalog[1]
	exec(insert, "pilot", third.id, third.label, third.url, true)
	exec("UPDATE overline.monitors SET created=1000 WHERE workspace='pilot' AND id=$1", third.id)
	checkExternal := func(want bool) {
		t.Helper()
		page, err := db.PublicStatus(ctx, "pilot", time.Now().UnixMilli(), false)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Components {
			if c.ID == third.id {
				if c.External != want || c.MonitoringSince == nil || *c.MonitoringSince != 1000 {
					t.Fatal("incorrect external reference or monitor history origin")
				}
				return
			}
			if c.External {
				t.Fatal("classified first-party service as external")
			}
		}
		t.Fatal("missing published reference")
	}
	checkExternal(true)
	exec("UPDATE overline.monitors SET target='https://example.invalid/' WHERE workspace='pilot' AND id=$1", third.id)
	checkExternal(false)
	exec("UPDATE overline.monitors SET target=$1,published=false WHERE workspace='pilot' AND id=$2", third.url, third.id)
	exec(insert, "other-radar", catalog[0].id, catalog[0].label, catalog[0].url, false)
	exec(insert, "pilot", "wrong-id", catalog[0].label, catalog[0].url, false)
	exec(insert, "pilot", "unrelated", "private", "https://example.invalid/", false)
	script("inspect", true)
	script("stage", false) // Existing matching target must not be adopted.
	exec("DELETE FROM overline.monitors WHERE workspace='pilot' AND id='wrong-id'")
	exec(`INSERT INTO overline.subscriptions (workspace,id,name,url,event,created) VALUES ('pilot','all','All','https://example.invalid/','both',0)`)
	script("stage", false)
	exec("DELETE FROM overline.subscriptions WHERE workspace='pilot' AND id='all'")
	script("stage", true)
	script("stage", false)
	script("activate", false)
	exec(insert, "pilot", "wrong-id", catalog[0].label, catalog[0].url, false)
	if read(4)[0].MeasuredPath != "" {
		t.Fatal("cutover before activation")
	}
	stamp := time.Now().UnixMilli() - 500
	for _, item := range catalog {
		if _, ok := original[item.slug]; !ok {
			continue
		}
		exec("UPDATE overline.monitors SET checked=$2,state='operational' WHERE workspace='pilot' AND id=$1", item.id, stamp)
		exec(`INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,http_status,probe_region)
     SELECT 'pilot',$1,$2::bigint-offset_ms,'operational',20,'HTTP 200',200,'iad1' FROM (VALUES (120000),(0)) v(offset_ms)`, item.id, stamp)
	}
	script("activate", false) // Unverified 200s don't qualify.
	exec("UPDATE overline.checks SET detail='HTTP 200 (radar verified)' WHERE workspace='pilot' AND detail='HTTP 200'")
	script("activate", true)
	script("activate", false)
	script("inspect", true)
	rows := read(4)
	if rows[1].Slug != third.slug || rows[1].MeasuredPath != "" {
		t.Fatal("unrelated service changed")
	}
	for i, path := range map[int]string{0: "/", 2: "/health", 3: "/status/pilot"} {
		var windows []struct{ Total int }
		if rows[i].MeasuredPath != path || json.Unmarshal(rows[i].Windows, &windows) != nil || len(windows) != 4 {
			t.Fatal(rows[i].Slug, path)
		}
		for _, w := range windows {
			if w.Total != 2 {
				t.Fatal("mixed histories")
			}
		}
	}
	id := catalog[0].id
	for _, change := range []string{"name='other'", "target='https://example.invalid/'", "paused=true", "kind='tcp'"} {
		exec("UPDATE overline.monitors SET "+change+" WHERE workspace='pilot' AND id=$1", id)
		if read(3)[0].Slug != third.slug {
			t.Fatal("unexpected fallback", change)
		}
		exec("UPDATE overline.monitors SET name=$2,target=$3,paused=false,kind='http' WHERE workspace='pilot' AND id=$1", id, catalog[0].label, catalog[0].url)
	}
	state := func(id, state string) {
		exec("UPDATE overline.monitors SET state=$2 WHERE workspace='pilot' AND id=$1", id, state)
	}
	state(id, "down")
	if read(4)[0].State != "down" {
		t.Fatal("legacy masked apex outage")
	}
	state(original["down-bad"].id, "down")
	state(id, "operational")
	if read(4)[0].State != "operational" {
		t.Fatal("legacy masked recovery")
	}
	exec("DELETE FROM overline.checks WHERE workspace='pilot' AND monitor=$1", id)
	exec("UPDATE overline.monitors SET state='pending',checked=NULL WHERE workspace='pilot' AND id=$1", id)
	if row := read(4)[0]; row.Checked != nil || row.State != "pending" || len(row.Windows) != 0 || len(row.Samples) != 0 {
		t.Fatal("empty apex fabricated readings", row)
	}
	script("rollback", true)
	if row := read(4)[0]; row.State != "down" || row.MeasuredPath != "" || len(row.Windows) == 0 {
		t.Fatal("missing original history")
	}
}
