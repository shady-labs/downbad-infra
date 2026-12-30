package postgres

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

// WidgetLimit caps the widgets one workspace may publish.
const WidgetLimit = 20

var (
	// ErrWidgetMissing covers an unknown widget and a server outside the workspace.
	ErrWidgetMissing = errors.New("widget or server not found")
	ErrWidgetStale   = errors.New("widget version changed")
	ErrWidgetLimit   = errors.New("widget limit reached")
)

// Widget is the dashboard view of one embeddable system stats widget.
type Widget struct {
	ID       string   `json:"id"`
	ServerID string   `json:"serverId"`
	Name     string   `json:"name"`
	Metrics  []string `json:"metrics"`
	Range    string   `json:"range"`
	AnySite  bool     `json:"anySite"`
	Origins  []string `json:"origins"`
	Enabled  bool     `json:"enabled"`
	Specs    bool     `json:"specs"`
	Version  string   `json:"version"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
}

var widgetEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newWidgetID returns 128 random bits as 26 lowercase base32 characters.
// It is never derived from the server or workspace.
func newWidgetID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return strings.ToLower(widgetEncoding.EncodeToString(b[:]))
}

const widgetColumns = "id,server,name,metrics,range,any_site,origins,enabled,specs,version,created,updated"

func scanWidget(row pgx.Row) (Widget, error) {
	var w Widget
	err := row.Scan(&w.ID, &w.ServerID, &w.Name, &w.Metrics, &w.Range, &w.AnySite, &w.Origins, &w.Enabled, &w.Specs, &w.Version, &w.Created, &w.Updated)
	if w.Origins == nil {
		w.Origins = []string{}
	}
	return w, err
}

func ListWidgets(ctx context.Context, pool *pgxpool.Pool, workspace string) ([]Widget, error) {
	rows, err := pool.Query(ctx, "SELECT "+widgetColumns+" FROM overline.server_widgets WHERE workspace=$1 ORDER BY created,id", workspace)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Widget, error) { return scanWidget(row) })
	if items == nil {
		items = []Widget{}
	}
	return items, err
}

// CreateWidget stores a validated widget for a server in the same workspace.
func CreateWidget(ctx context.Context, pool *pgxpool.Pool, workspace string, in Widget) (Widget, error) {
	var out Widget
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize creations per workspace so concurrent requests respect the cap.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,210))", workspace); err != nil {
			return err
		}
		var count int
		err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM overline.server_widgets WHERE workspace=$1)
 FROM overline.servers WHERE workspace=$1 AND id=$2 FOR KEY SHARE`, workspace, in.ServerID).Scan(&count)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrWidgetMissing
		}
		if err != nil {
			return err
		}
		if count >= WidgetLimit {
			return ErrWidgetLimit
		}
		now := time.Now().UnixMilli()
		out, err = scanWidget(tx.QueryRow(ctx, `INSERT INTO overline.server_widgets
 (id,workspace,server,name,metrics,range,any_site,origins,enabled,specs,version,created,updated)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12) RETURNING `+widgetColumns,
			newWidgetID(), workspace, in.ServerID, in.Name, in.Metrics, in.Range, in.AnySite, in.Origins, in.Enabled, in.Specs, uuid.NewString(), now))
		return err
	})
	return out, err
}

// UpdateWidget replaces the editable fields when expected is the current version.
// A nil specs keeps the stored choice, so a client that predates it never clears it.
func UpdateWidget(ctx context.Context, pool *pgxpool.Pool, workspace, id, expected string, in Widget, specs *bool) (Widget, error) {
	out, err := scanWidget(pool.QueryRow(ctx, `UPDATE overline.server_widgets SET
 name=$4,metrics=$5,range=$6,any_site=$7,origins=$8,enabled=$9,version=$10,updated=greatest(created,$11),
 specs=coalesce($12::boolean,specs)
 WHERE workspace=$1 AND id=$2 AND version=$3 RETURNING `+widgetColumns,
		workspace, id, expected, in.Name, in.Metrics, in.Range, in.AnySite, in.Origins, in.Enabled, uuid.NewString(), time.Now().UnixMilli(), specs))
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM overline.server_widgets WHERE workspace=$1 AND id=$2)", workspace, id).Scan(&exists); err != nil {
		return out, err
	}
	if exists {
		return out, ErrWidgetStale
	}
	return out, ErrWidgetMissing
}

func DeleteWidget(ctx context.Context, pool *pgxpool.Pool, workspace, id string) error {
	tag, err := pool.Exec(ctx, "DELETE FROM overline.server_widgets WHERE workspace=$1 AND id=$2", workspace, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrWidgetMissing
	}
	return err
}

// PublicWidget reads one enabled widget by its public ID. Readings are in the
// units of the dashboard history. The caller applies the metric filter and the
// stale cutoff; nothing identifying the host leaves this function.
func (s *Store) PublicWidget(ctx context.Context, id string, now int64) (widget publicapi.Widget, err error) {
	err = s.snapshot(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var workspace, server string
		var at *int64
		var current publicapi.WidgetReading
		var specs []byte
		err := tx.QueryRow(ctx, `SELECT w.workspace,w.server,w.name,w.range,w.metrics,w.any_site,w.origins,
 (h->>'time')::bigint,(h->>'cpu')::float8,
 100*(h->>'memoryUsed')::float8/NULLIF((h->>'memory')::float8,0),
 100*(h->>'diskUsed')::float8/NULLIF((h->>'disk')::float8,0),
 (h->>'rx')::float8/1000,(h->>'tx')::float8/1000,
 CASE WHEN w.specs THEN jsonb_build_object('os',h->'os','arch',h->'arch','cores',h->'cores','memory',h->'memory','disk',h->'disk') END
 FROM overline.server_widgets w
 JOIN overline.servers s ON s.workspace=w.workspace AND s.id=w.server
 CROSS JOIN LATERAL (SELECT s.history->-1 AS h) last
 WHERE w.id=$1 AND w.enabled`, id).Scan(&workspace, &server, &widget.Name, &widget.Range, &widget.Metrics, &widget.AnySite, &widget.Origins,
			&at, &current.CPU, &current.Memory, &current.Disk, &current.RX, &current.TX, &specs)
		if errors.Is(err, pgx.ErrNoRows) {
			return publicapi.ErrPageNotFound
		}
		if err != nil {
			return err
		}
		if specs != nil {
			widget.Specs = widgetSpecs(specs)
		}
		if at != nil {
			current.Time = *at
			widget.Current = &current
		}
		raw, err := serverHistory(ctx, tx, workspace, server, widget.Range, now)
		if errors.Is(err, pgx.ErrNoRows) {
			return publicapi.ErrPageNotFound
		}
		if err != nil {
			return err
		}
		widget.History, err = averageHistory(raw)
		return err
	})
	return widget, err
}

// widgetSpecs reads the five spec fields the query selected from the latest
// accepted report. Specs barely change, so the report's age does not matter.
// A missing or invalid value becomes null; no other report field is read.
func widgetSpecs(raw []byte) *publicapi.WidgetSpecs {
	const safe = 1<<53 - 1
	var in map[string]any
	out := &publicapi.WidgetSpecs{}
	if json.Unmarshal(raw, &in) != nil {
		return out
	}
	if os, ok := in["os"].(string); ok && (os == "linux" || os == "darwin" || os == "windows") {
		out.OS = &os
	}
	if arch, ok := in["arch"].(string); ok && arch != "" && utf8.RuneCountInString(arch) <= 32 {
		out.Arch = &arch
	}
	whole := func(key string, limit float64) *int64 {
		x, ok := in[key].(float64)
		if !ok || x != math.Trunc(x) || x < 1 || x > limit {
			return nil
		}
		n := int64(x)
		return &n
	}
	out.Cores = whole("cores", 65536)
	out.Memory = whole("memory", safe)
	out.Disk = whole("disk", safe)
	return out
}

// averageHistory turns ServerHistory buckets into per-bucket averages.
func averageHistory(raw json.RawMessage) (publicapi.WidgetHistory, error) {
	var in struct {
		Until int64 `json:"until"`
		Width int64 `json:"width"`
		Slots int   `json:"slots"`
		Items []struct {
			Time  int64       `json:"time"`
			Count float64     `json:"count"`
			Sums  [5]*float64 `json:"sums"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return publicapi.WidgetHistory{}, err
	}
	out := publicapi.WidgetHistory{Until: in.Until, Width: in.Width, Slots: in.Slots, Items: make([]publicapi.WidgetReading, 0, len(in.Items))}
	for _, item := range in.Items {
		var avg [5]*float64
		for i, sum := range item.Sums {
			if sum != nil && item.Count > 0 {
				v := *sum / item.Count
				avg[i] = &v
			}
		}
		out.Items = append(out.Items, publicapi.WidgetReading{Time: item.Time, CPU: avg[0], Memory: avg[1], Disk: avg[2], RX: avg[3], TX: avg[4]})
	}
	return out, nil
}
