package features

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/website"
)

// Inventory contains check timing metadata only. A result may have failed.
// No check outcome, target credentials or optional telemetry belongs here.
type assetCheck struct {
	expired         bool   // Read-time evidence expiry, never part of an inventory write.
	Name            string `json:"name"`
	Supported       bool   `json:"supported"`
	Enabled         bool   `json:"enabled"`
	FreshForSeconds int    `json:"freshForSeconds"`
	LastResultAt    *int64 `json:"lastResultAt"`
	State           string `json:"state,omitempty"`
}

type inventoryAsset struct {
	ID             string       `json:"id"`
	Kind           string       `json:"kind"`
	Name           string       `json:"name"`
	Environment    string       `json:"environment"`
	Source         string       `json:"source"`
	SourceID       string       `json:"sourceId"`
	Owner          string       `json:"owner"`
	LastObservedAt *int64       `json:"lastObservedAt"`
	Checks         []assetCheck `json:"checks"`
}

type assetCoverage struct {
	Fresh             int      `json:"fresh"`
	ApplicableEnabled int      `json:"applicableEnabled"`
	Disabled          int      `json:"disabled"`
	Unsupported       int      `json:"unsupported"`
	Stale             int      `json:"stale"`
	Pending           int      `json:"pending"`
	Ratio             *float64 `json:"ratio"`
}

// Classify once per snapshot so every row uses the same clock and the
// workspace ratio is weighted by checks, even when assets differ in size.
func inventoryCoverage(items []inventoryAsset, now int64) assetCoverage {
	var out assetCoverage
	for _, item := range items {
		for i := range item.Checks {
			c := &item.Checks[i]
			switch {
			case !c.Supported:
				c.State = "unsupported"
				out.Unsupported++
			case !c.Enabled:
				c.State = "disabled"
				out.Disabled++
			case c.LastResultAt == nil || *c.LastResultAt > now:
				c.State = "pending"
				out.Pending++
			case c.expired || now-*c.LastResultAt >= int64(c.FreshForSeconds)*1000:
				c.State = "stale"
				out.Stale++
			default:
				c.State = "fresh"
				out.Fresh++
			}
		}
	}
	out.ApplicableEnabled = out.Fresh + out.Pending + out.Stale
	if out.ApplicableEnabled > 0 {
		ratio := float64(out.Fresh) / float64(out.ApplicableEnabled)
		out.Ratio = &ratio
	}
	return out
}

func inventoryTime(v *input, field string, now int64) *int64 {
	if v.values[field] == nil {
		return nil
	}
	n, ok := v.values[field].(float64)
	if !ok || n < 1 || n > float64(now) || float64(int64(n)) != n {
		v.check(bad("Use a past or current Unix timestamp in milliseconds."))
		return nil
	}
	stamp := int64(n)
	return &stamp
}

func inventoryFields(values object, fields ...string) bool {
	for k := range values {
		if !slices.Contains(fields, k) {
			return false
		}
	}
	return true
}

func parseAsset(values object, now int64) (inventoryAsset, error) {
	var a inventoryAsset
	if !inventoryFields(values, "kind", "name", "environment", "source", "sourceId", "owner", "lastObservedAt", "checks") {
		return a, bad("Send only inventory metadata.")
	}
	v := input{values: values}
	a.Kind = v.choice("kind", values["kind"], "domain", "service", "host", "identity")
	a.Name = v.text("name", 253, nil)
	a.Owner = v.text("owner", 80, nil)
	a.Environment = v.text("environment", 64, nil)
	a.Source = v.text("source", 64, nil)
	a.SourceID = v.text("sourceId", 64, nil)
	a.LastObservedAt = inventoryTime(&v, "lastObservedAt", now)
	if v.err != nil {
		return a, v.err
	}
	if !website.ValidLabel(a.Name) || !website.ValidLabel(a.Owner) || !environmentName.MatchString(a.Environment) || !environmentName.MatchString(a.Source) || !environmentName.MatchString(a.SourceID) {
		return a, bad("Use simple asset and owner labels and stable environment, source and source ID identifiers.")
	}
	raw, ok := values["checks"].([]any)
	if !ok || len(raw) > 32 {
		return a, bad("Send an array of up to 32 checks.")
	}
	a.Checks = make([]assetCheck, 0, len(raw))
	var latest *int64
	seen := map[string]bool{}
	for _, row := range raw {
		data, ok := row.(object)
		if !ok || !inventoryFields(data, "name", "supported", "enabled", "freshForSeconds", "lastResultAt") {
			return a, bad("Send only check timing and capability metadata.")
		}
		fields := input{values: data}
		c := assetCheck{
			Name:            fields.text("name", 64, nil),
			Supported:       fields.boolean("supported", nil),
			Enabled:         fields.boolean("enabled", nil),
			FreshForSeconds: fields.integer("freshForSeconds", nil, 1, 30*24*60*60),
			LastResultAt:    inventoryTime(&fields, "lastResultAt", now),
		}
		if fields.err != nil {
			return a, fields.err
		}
		if !environmentName.MatchString(c.Name) || seen[c.Name] {
			return a, bad("Choose a unique identifier for each check.")
		}
		seen[c.Name] = true
		if c.LastResultAt != nil && (latest == nil || *c.LastResultAt > *latest) {
			latest = c.LastResultAt
		}
		a.Checks = append(a.Checks, c)
	}
	if a.LastObservedAt == nil {
		a.LastObservedAt = latest
	} else if latest != nil && *latest > *a.LastObservedAt {
		return a, bad("A result cannot follow the asset observation.")
	}
	return a, nil
}

func (q *request) assets() (result, error) {
	if q.path != "/v1/assets" {
		return result{}, missing
	}
	switch q.method {
	case "GET":
		rows, err := q.tx.Query(q.ctx, `SELECT id,kind,name,environment,source,source_id,owner,last_observed_at,checks
            FROM overline.security_assets a WHERE workspace=$1 AND
  (source NOT LIKE 'uptime:%' OR EXISTS (SELECT FROM overline.monitors m WHERE m.workspace=a.workspace
    AND m.website_revision=a.id AND NOT m.paused AND m.website_enabled))
  ORDER BY environment,source,source_id`, q.slug)
		if err != nil {
			return result{}, err
		}
		items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[inventoryAsset])
		if err != nil {
			return result{}, err
		}
		now := time.Now().UnixMilli()
		if err := q.applyObservations(items, now); err != nil {
			return result{}, err
		}
		return ok(object{"items": items, "asOf": now, "coverage": inventoryCoverage(items, now)}), nil
	case "POST":
		if q.err != nil {
			return result{}, q.err
		}
		a, err := parseAsset(q.values, time.Now().UnixMilli())
		if err != nil {
			return result{}, err
		}
		return q.saveAsset(a)
	}
	return result{}, missing
}

func (q *request) saveAsset(a inventoryAsset) (result, error) {
	// Serialize the quota check and upsert per tenant. Never truncate the
	// denominator by silently limiting the read to the first page of assets.
	var slug string
	if err := q.row("SELECT slug FROM overline.workspaces WHERE slug=$1 FOR UPDATE").Scan(&slug); err != nil {
		return result{}, err
	}
	var full bool
	err := q.row(`SELECT count(*) >= 250 AND NOT coalesce(bool_or(environment=$2 AND source=$3 AND source_id=$4),false)
        FROM overline.security_assets WHERE workspace=$1 AND source NOT LIKE 'uptime:%'`, a.Environment, a.Source, a.SourceID).Scan(&full)
	if err != nil {
		return result{}, err
	}
	if full {
		return result{}, &Error{409, "This workspace has reached 250 assets."}
	}
	// QueryExecModeExec needs a text parameter for the JSONB cast.
	checks, err := json.Marshal(a.Checks)
	if err != nil {
		return result{}, err
	}
	var id string
	err = q.row(`INSERT INTO overline.security_assets AS current_asset
        (workspace,id,kind,name,environment,source,source_id,owner,last_observed_at,checks)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb)
        ON CONFLICT (workspace,environment,source,source_id) DO UPDATE SET
          owner=excluded.owner,last_observed_at=excluded.last_observed_at,checks=excluded.checks
        WHERE current_asset.kind=excluded.kind AND current_asset.name=excluded.name
          AND (current_asset.last_observed_at IS NULL OR excluded.last_observed_at >= current_asset.last_observed_at)
        RETURNING id`, uuid(), a.Kind, a.Name, a.Environment, a.Source, a.SourceID, a.Owner, a.LastObservedAt, string(checks)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return result{}, &Error{409, "This source ID already identifies a different asset or a newer observation."}
	}
	if err != nil {
		return result{}, err
	}
	return ok(object{"id": id}), nil
}
