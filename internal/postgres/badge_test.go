package postgres

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

func TestPublicBadgeVisibility(t *testing.T) {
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
	exec(`INSERT INTO overline.workspaces(slug,token_hash,name,created,page_enabled) VALUES
 ('badge-fixture','fixture-badge','Badge',0,true),('badge-other','fixture-badge-other','Other',0,true)`)
	defer func() {
		for _, query := range []string{
			"DELETE FROM overline.status_components WHERE workspace IN ('badge-fixture','badge-other')",
			"DELETE FROM overline.monitors WHERE workspace IN ('badge-fixture','badge-other')",
			"DELETE FROM overline.workspaces WHERE slug IN ('badge-fixture','badge-other')",
		} {
			if _, e := store.pool.Exec(context.Background(), query); e != nil {
				t.Error(e)
			}
		}
	}()
	now := time.Now().UnixMilli()
	exec(`INSERT INTO overline.monitors(workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due,checked,state)
 VALUES('badge-fixture','mon-public','Public API','http','https://example.invalid/',60,8,500,2,true,0,0,$1,'operational'),
       ('badge-fixture','mon-private','Private API','http','https://example.invalid/',60,8,500,2,false,0,0,$1,'down'),
       ('badge-other','mon-other','Other API','http','https://example.invalid/',60,8,500,2,true,0,0,$1,'operational')`, now)
	exec(`INSERT INTO overline.status_components(workspace,id,name,state,created) VALUES('badge-fixture','comp-1','Billing','degraded',0)`)

	read := func(slug, id string, at int64) (publicapi.Badge, error) { return store.PublicBadge(ctx, slug, id, at) }
	hidden := func(name, slug, id string) {
		t.Helper()
		if _, err := read(slug, id, now); !errors.Is(err, publicapi.ErrPageNotFound) {
			t.Fatalf("%s: expected not found, got %v", name, err)
		}
	}
	if b, err := read("badge-fixture", "mon-public", now); err != nil || b.Name != "Public API" || b.State != "operational" || b.Freshness != "fresh" {
		t.Fatalf("published monitor: %+v %v", b, err)
	}
	if b, err := read("badge-fixture", "mon-public", now+211000); err != nil || b.Freshness != "stale" {
		t.Fatalf("stale monitor: %+v %v", b, err)
	}
	hidden("unpublished monitor", "badge-fixture", "mon-private")
	hidden("other workspace monitor", "badge-fixture", "mon-other")
	hidden("unknown id", "badge-fixture", "missing")

	exec("UPDATE overline.monitors SET paused=true WHERE workspace='badge-fixture' AND id='mon-public'")
	if b, err := read("badge-fixture", "mon-public", now); err != nil || b.Freshness != "paused" {
		t.Fatalf("paused monitor: %+v %v", b, err)
	}
	if b, err := read("badge-fixture", "comp-1", now); err != nil || b.Name != "Billing" || b.State != "degraded" || b.Freshness != "manual" {
		t.Fatalf("manual component: %+v %v", b, err)
	}
	exec("UPDATE overline.status_components SET name='Payments' WHERE workspace='badge-fixture' AND id='comp-1'")
	if b, err := read("badge-fixture", "comp-1", now); err != nil || b.Name != "Payments" {
		t.Fatalf("renamed component: %+v %v", b, err)
	}
	exec("UPDATE overline.workspaces SET page_enabled=false WHERE slug='badge-fixture'")
	hidden("unpublished page monitor", "badge-fixture", "mon-public")
	hidden("unpublished page component", "badge-fixture", "comp-1")
	exec("UPDATE overline.workspaces SET page_enabled=true WHERE slug='badge-fixture'")
	exec("DELETE FROM overline.status_components WHERE workspace='badge-fixture' AND id='comp-1'")
	hidden("removed component", "badge-fixture", "comp-1")
}
