package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	report := fmt.Sprintf(`[{"time":%d,"cpu":20,"memory":1000,"memoryUsed":250,"disk":200,"diskUsed":50,"rx":4000,"tx":2000,"hostname":"legion",`+
		`"os":"linux","arch":"arm64","cores":8,"kernel":"6.8.0-secret","uptime":12345,"interfaces":[{"slot":1,"state":"ok"}],"services":{"docker":true}}]`, now-10_000)
	const seed = "INSERT INTO overline.servers(workspace,id,name,token_hash,created,history) VALUES($1,$2,'Legion',$3,0,$4::jsonb)"
	exec(seed, owner, local, uuid.NewString(), report)
	exec(seed, other, foreign, uuid.NewString(), report)
	exec(seed, owner, removed, uuid.NewString(), "[]")
	// A report with missing and invalid spec fields. Reports are validated on
	// ingest, so invalid here means numeric but out of range; TestWidgetSpecs
	// covers wrong types.
	partial := uuid.NewString()
	exec(seed, owner, partial, uuid.NewString(), fmt.Sprintf(`[{"time":%d,"os":"plan9","arch":"","cores":2.5,"memory":0,"disk":-5,"kernel":"6.1"}]`, now-10_000))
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
		created.Created != created.Updated || created.Created < now || len(created.Metrics) != 2 || created.Origins[0] != "https://muktanshu.xyz" || created.Specs {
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
	if _, err := UpdateWidget(ctx, pool, owner, created.ID, "stale", edit, nil); !errors.Is(err, ErrWidgetStale) {
		t.Fatalf("stale edit: %v", err)
	}
	if _, err := UpdateWidget(ctx, pool, other, created.ID, created.Version, edit, nil); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("cross-workspace edit: %v", err)
	}
	if _, err := UpdateWidget(ctx, pool, owner, "aaaaaaaaaaaaaaaaaaaaaaaaaa", created.Version, edit, nil); !errors.Is(err, ErrWidgetMissing) {
		t.Fatalf("unknown edit: %v", err)
	}
	on, off := true, false
	updated, err := UpdateWidget(ctx, pool, owner, created.ID, created.Version, edit, &on)
	if err != nil || !updated.Specs || updated.Version == created.Version || updated.Name != "Laptop" || updated.Range != "24h" || !updated.AnySite ||
		len(updated.Origins) != 0 || updated.ServerID != local || updated.Created != created.Created || updated.Updated < created.Updated {
		t.Fatalf("edit: %+v %v", updated, err)
	}
	if _, err := UpdateWidget(ctx, pool, owner, created.ID, created.Version, input, nil); !errors.Is(err, ErrWidgetStale) {
		t.Fatalf("second edit with the old version: %v", err)
	}
	// An edit without specs, as from an older client, keeps the stored choice.
	if updated, err = UpdateWidget(ctx, pool, owner, created.ID, updated.Version, input, nil); err != nil || !updated.Specs {
		t.Fatalf("edit without specs: %+v %v", updated, err)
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
	specKeys := func(w publicapi.Widget) map[string]any {
		t.Helper()
		var body map[string]any
		raw, _ := json.Marshal(w)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"kernel", "uptime", "hostname", "legion", "6.8.0-secret", "interfaces", "services", "docker"} {
			if bytesContain(raw, leak) {
				t.Fatalf("public widget leaked %q: %s", leak, raw)
			}
		}
		specs, _ := body["specs"].(map[string]any)
		return specs
	}
	specs := specKeys(widget)
	if len(specs) != 5 || specs["os"] != "linux" || specs["arch"] != "arm64" || specs["cores"] != 8.0 || specs["memory"] != 1000.0 || specs["disk"] != 200.0 {
		t.Fatalf("specs: %v", specs)
	}
	// Specs come from the latest report however old it is.
	if late, err := store.PublicWidget(ctx, created.ID, now+86_400_000); err != nil || late.Specs == nil || *late.Specs.Cores != 8 {
		t.Fatalf("old report specs: %+v %v", late.Specs, err)
	}
	if updated, err = UpdateWidget(ctx, pool, owner, created.ID, updated.Version, input, &off); err != nil || updated.Specs {
		t.Fatalf("turn specs off: %+v %v", updated, err)
	}
	if w, err := store.PublicWidget(ctx, created.ID, now); err != nil || w.Specs != nil || specKeys(w) != nil {
		t.Fatalf("specs off must be null: %+v %v", w.Specs, err)
	}
	withSpecs := input
	withSpecs.Specs = true
	withSpecs.ServerID = partial
	bad, err := CreateWidget(ctx, pool, owner, withSpecs)
	if err != nil || !bad.Specs {
		t.Fatalf("create with specs: %+v %v", bad, err)
	}
	if w, err := store.PublicWidget(ctx, bad.ID, now); err != nil || w.Specs == nil {
		t.Fatalf("partial report: %+v %v", w, err)
	} else if specs := specKeys(w); len(specs) != 5 || specs["os"] != nil || specs["arch"] != nil || specs["cores"] != nil || specs["memory"] != nil || specs["disk"] != nil {
		t.Fatalf("invalid spec fields must be null: %v", specs)
	}
	if err := DeleteWidget(ctx, pool, owner, bad.ID); err != nil {
		t.Fatal(err)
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
	if updated, err = UpdateWidget(ctx, pool, owner, created.ID, updated.Version, disabled, nil); err != nil {
		t.Fatal(err)
	}
	hidden("disabled", created.ID)

	// A server that never reported still resolves, with no current reading.
	in := input
	in.ServerID = removed
	in.Specs = true
	pending, err := CreateWidget(ctx, pool, owner, in)
	if err != nil {
		t.Fatal(err)
	}
	if w, err := store.PublicWidget(ctx, pending.ID, now); err != nil || w.Current != nil || len(w.History.Items) != 0 ||
		w.Specs == nil || w.Specs.OS != nil || w.Specs.Arch != nil || w.Specs.Cores != nil || w.Specs.Memory != nil || w.Specs.Disk != nil {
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

func bytesContain(b []byte, s string) bool { return strings.Contains(string(b), s) }

// widgetSpecs reads only the five spec fields and nulls anything invalid.
func TestWidgetSpecs(t *testing.T) {
	encode := func(s *publicapi.WidgetSpecs) string {
		raw, _ := json.Marshal(s)
		return string(raw)
	}
	for raw, want := range map[string]string{
		`{"os":"windows","arch":"amd64","cores":16,"memory":34359738368,"disk":1000204886016}`: `{"os":"windows","arch":"amd64","cores":16,"memory":34359738368,"disk":1000204886016}`,
		`{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`:                       `{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`,
		`{"os":"plan9","arch":"","cores":0,"memory":-1,"disk":1.5}`:                            `{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`,
		`{"os":1,"arch":["x"],"cores":"8","memory":"8","disk":true,"kernel":"6.8"}`:            `{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`,
		`{"cores":65537,"arch":"` + strings.Repeat("x", 33) + `"}`:                             `{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`,
		`not json`: `{"os":null,"arch":null,"cores":null,"memory":null,"disk":null}`,
	} {
		if got := encode(widgetSpecs([]byte(raw))); got != want {
			t.Errorf("%s: got %s want %s", raw, got, want)
		}
	}
}
