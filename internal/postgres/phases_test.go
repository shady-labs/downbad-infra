package postgres

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

func TestCheckPhasesHistory(t *testing.T) {
	connection := os.Getenv("OVERLINE_GO_TEST_DATABASE_URL")
	if connection == "" {
		t.Skip("set OVERLINE_GO_TEST_DATABASE_URL to a disposable local migrated database")
	}
	location, err := url.Parse(connection)
	if err != nil || (location.Hostname() != "127.0.0.1" && location.Hostname() != "localhost" && location.Hostname() != "::1") || !strings.HasPrefix(location.Path, "/cockblock_go_test") {
		t.Fatal("expected a disposable loopback database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	store, err := Open(ctx, connection, os.Getenv("OVERLINE_DATABASE_CA"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := store.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Never reuse a workspace, even on a disposable database.
	exec("INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES ('phases-fixture','fixture-phases','Phases',0)")
	defer func() {
		for _, query := range []string{
			"DELETE FROM overline.checks WHERE workspace='phases-fixture'",
			"DELETE FROM overline.monitors WHERE workspace='phases-fixture'",
			"DELETE FROM overline.workspaces WHERE slug='phases-fixture'",
		} {
			if _, e := store.pool.Exec(context.Background(), query); e != nil {
				t.Error(e)
			}
		}
	}()
	exec(`INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due)
 VALUES('phases-fixture','mon','API','http','https://example.invalid/',60,8,500,2,false,0,0)`)
	// One historical row without phases and one new row with DNS skipped.
	exec(`INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,slow_ms,http_status,duration_ms) VALUES
 ('phases-fixture','mon',1,'degraded',567,'HTTP 200',500,200,567)`)
	exec(`INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,slow_ms,http_status,duration_ms,connect_ms,tls_ms,first_byte_ms) VALUES
 ('phases-fixture','mon',2,'degraded',568,'HTTP 200',500,200,568,180,190,560)`)
	if _, err := store.pool.Exec(ctx, `INSERT INTO overline.checks(workspace,monitor,time,state,detail,dns_ms) VALUES ('phases-fixture','mon',3,'down','x',-1)`); err == nil {
		t.Fatal("negative phase accepted")
	}
	err = ScopedMonitorReads(store.pool, "phases-fixture")(ctx, func(r monitorapi.WorkspaceReader) error {
		checks, err := r.History(ctx, "mon", 10, 10)
		if err != nil {
			return err
		}
		if len(checks) != 2 || checks[1].Phases != nil {
			t.Fatalf("historical row should have no phases: %+v", checks)
		}
		p := checks[0].Phases
		if p == nil || p.DNSMs != nil || *p.ConnectMs != 180 || *p.TLSMs != 190 || *p.FirstByteMs != 560 || *checks[0].DurationMS != 568 {
			t.Fatalf("phases: %+v", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
