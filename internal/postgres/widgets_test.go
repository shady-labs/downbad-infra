package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

func TestServerWidgets(t *testing.T) {
	ctx, store := openTestStore(t)
	pool := store.pool
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Never reuse a workspace, even on a disposable database.
	owner, other := "widget-"+uuid.NewString()[:8], "widget-"+uuid.NewString()[:8]
	exec(`INSERT INTO overline.workspaces(slug,token_hash,name,created) VALUES($1,$1,'Widgets',0),($2,$2,'Other',0)`, owner, other)
	defer func() {
		for _, query := range []string{
			"DELETE FROM overline.server_widgets WHERE workspace IN ($1,$2)",
			"DELETE FROM overline.server_metrics WHERE workspace IN ($1,$2)",
			"DELETE FROM overline.servers WHERE workspace IN ($1,$2)",
			"DELETE FROM overline.workspaces WHERE slug IN ($1,$2)",
		} {
			if _, e := pool.Exec(context.Background(), query, owner, other); e != nil {
				t.Error(e)
			}
		}
	}()
	now := time.Now().UnixMilli()
	local, foreign, removed := uuid.NewString(), uuid.NewString(), uuid.NewString()
	report := fmt.Sprintf(`[{"time":%d,"cpu":20,"memory":1000,"memoryUsed":250,"disk":200,"diskUsed":50,"rx":4000,"tx":2000,"hostname":"legion"}]`, now-10_000)
	const seed = "INSERT INTO overline.servers(workspace,id,name,token_hash,created,history) VALUES($1,$2,'Legion',$3,0,$4::jsonb)"
	exec(seed, owner, local, uuid.NewString(), report)
	exec(seed, other, foreign, uuid.NewString(), report)
	exec(seed, owner, removed, uuid.NewString(), "[]")
	// Two samples in one 2-minute bucket average to cpu 20, memory 50, rx 3.
	bucket := (now-600_000)/120_000*120_000 + 1_000
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for i, cpu := range []int64{10, 30} {
			data := map[string]any{"cpu": cpu, "memory": int64(100), "memoryUsed": int64(40 + 20*i), "disk": int64(10), "diskUsed": int64(1),
				"rx": int64(2000 + 2000*i), "tx": int64(1000)}
			if err := RecordMetrics(ctx, tx, owner, local, bucket+int64(i)*1000, data); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	input := Widget{ServerID: local, Name: "Legion", Metrics: []string{"cpu", "network"}, Range: "1h", Origins: []string{"https://muktanshu.xyz"}, Enabled: true}
	created, err := CreateWidget(ctx, pool, owner, input)
	if err != nil || !publicapi.WidgetID.MatchString(created.ID) || created.ID == local || created.ServerID != local || created.Version == "" ||
		created.Created != created.Updated || created.Created < now || len(created.Metrics) != 2 || created.Origins[0] != "https://muktanshu.xyz" {
		t.Fatalf("create: %+v %v", created, err)
	}
	for name, server := range map[string]string{"other workspace server": foreign, "unknown server": uuid.NewString()} {
		in := input
		in.ServerID = server
		if _, err := CreateWidget(ctx, pool, owner, in); !errors.Is(err, ErrWidgetMissing) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if items, err := ListWidgets(ctx, pool, owner); err != nil || len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("list: %v %v", items, err)
	}
	if items, err := ListWidgets(ctx, pool, other); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("other workspace list: %v %v", items, err)
	}

	edit := input
	edit.Name, edit.Metrics, edit.Range, edit.AnySite, edit.Origins = "Laptop", []string{"memory"}, "24h", true, []string{}
	if _, err := UpdateWidget(ctx, pool, owner, created.ID, "stale", edit); !errors.Is(err, ErrWidgetStale) {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := UpdateWidget(ctx, pool, other, created.ID, created.Version, edit); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("cross-workspace edit: %v", err)
	}
	if _, err := UpdateWidget(ctx, pool, owner, "aaaaaaaaaaaaaaaaaaaaaaaaaa", created.Version, edit); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("unknown edit: %v", err)
	}
	updated, err := UpdateWidget(ctx, pool, owner, created.ID, created.Version, edit)
	if err != nil || updated.Version == created.Version || updated.Name != "Laptop" || updated.Range != "24h" || !updated.AnySite ||
		len(updated.Origins) != 0 || updated.ServerID != local || updated.Created != created.Created || updated.Updated < created.Updated {
		t.Fatalf("edit: %+v %v", updated, err)
	}
	if _, err := UpdateWidget(ctx, pool, owner, created.ID, created.Version, input); !errors.Is(err, ErrWidgetStale) {
		t.Fatalf("second edit with the old version: %v", err)
	}
	if updated, err = UpdateWidget(ctx, pool, owner, created.ID, updated.Version, input); err != nil {
		t.Fatal(err)
	}

	widget, err := store.PublicWidget(ctx, created.ID, now)
	if err != nil || widget.Name != "Legion" || widget.Range != "1h" || len(widget.Metrics) != 2 || widget.AnySite || len(widget.Origins) != 1 {
		t.Fatalf("public widget: %+v %v", widget, err)
	}
	c := widget.Current
	if c == nil || c.Time != now-10_000 || *c.CPU != 20 || *c.Memory != 25 || *c.Disk != 25 || *c.RX != 4 || *c.TX != 2 {
		t.Fatalf("current reading: %+v", c)
	}
	h := widget.History
	if h.Width != 120_000 || h.Slots != 30 || h.Until <= now {
		t.Fatalf("history window: %+v", h)
	}
	found := false
	for _, item := range h.Items {
		if item.Time == bucket-1_000 {
			found = *item.CPU == 20 && *item.Memory == 50 && *item.Disk == 10 && *item.RX == 3 && *item.TX == 1
		}
	}
	if !found {
		t.Fatalf("history must average each bucket: %+v", h.Items)
	}
	hidden := func(name, id string) {
		t.Helper()
		if _, err := store.PublicWidget(ctx, id, now); !errors.Is(err, publicapi.ErrPageNotFound) {
			t.Fatalf("%s: expected not found, got %v", name, err)
		}
	}
	hidden("unknown", "aaaaaaaaaaaaaaaaaaaaaaaaaa")
	hidden("server id", local)
	disabled := input
	disabled.Enabled = false
	if updated, err = UpdateWidget(ctx, pool, owner, created.ID, updated.Version, disabled); err != nil {
		t.Fatal(err)
	}
	hidden("disabled", created.ID)

	// A server that never reported still resolves, with no current reading.
	in := input
	in.ServerID = removed
	pending, err := CreateWidget(ctx, pool, owner, in)
	if err != nil {
		t.Fatal(err)
	}
	if w, err := store.PublicWidget(ctx, pending.ID, now); err != nil || w.Current != nil || len(w.History.Items) != 0 {
		t.Fatalf("pending server: %+v %v", w, err)
	}
	exec("DELETE FROM overline.servers WHERE workspace=$1 AND id=$2", owner, removed)
	hidden("removed server", pending.ID)
	if items, _ := ListWidgets(ctx, pool, owner); len(items) != 1 {
		t.Fatal("removed server kept its widget")
	}

	for range WidgetLimit - 1 {
		if _, err := CreateWidget(ctx, pool, owner, input); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CreateWidget(ctx, pool, owner, input); !errors.Is(err, ErrWidgetLimit) {
		t.Fatalf("cap: %v", err)
	}
	if _, err := CreateWidget(ctx, pool, other, Widget{ServerID: foreign, Name: "x", Metrics: []string{"cpu"}, Range: "7d", Origins: []string{}}); err != nil {
		t.Fatalf("the cap is per workspace: %v", err)
	}

	if err := DeleteWidget(ctx, pool, other, created.ID); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("cross-workspace delete: %v", err)
	}
	if err := DeleteWidget(ctx, pool, owner, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := DeleteWidget(ctx, pool, owner, created.ID); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("second delete: %v", err)
	}
	hidden("deleted", created.ID)
}
