package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shady-labs/cockblock-api/internal/publicapi"
)

const statusWindow = 90 * 24 * time.Hour

func (s *Store) WorkerLastSeen(ctx context.Context) (*int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var last int64
	err := s.pool.QueryRow(ctx, "SELECT value FROM overline.runtime WHERE key='worker'").Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &last, nil
}

func (s *Store) ReceiveHeartbeat(ctx context.Context, key string, now int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	result, err := s.pool.Exec(ctx, `UPDATE overline.monitors
		SET heartbeat=$2,due=$2,lease=NULL,lease_until=NULL
		WHERE heartbeat_hash=$1 AND NOT paused`, hashCredential(key), now)
	return result.RowsAffected() == 1, err
}

// Preserve customer content, the stored radar allowlist and incident history.
// Only the original published pilot labels are product copy.
func pilotLabel(slug, id, label string) string {
	if slug == "pilot" {
		for _, entry := range original {
			if id == entry.id && label == entry.label {
				return strings.Replace(label, "down bad ", "pninefive ", 1)
			}
		}
	}
	return label
}

func pilotPage(slug string, page *publicapi.Snapshot) {
	if slug != "pilot" {
		return
	}
	if page.Title == "down bad pilot" {
		page.Title = "pninefive pilot"
	}
	if page.Description == "Live availability for down bad and its public endpoints." {
		page.Description = "Live availability for pninefive and its public endpoints."
	}
}

func (s *Store) PublicStatus(ctx context.Context, slug string, now int64, compact bool) (page publicapi.Snapshot, err error) {
	err = s.snapshot(ctx, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT COALESCE(page_title,name),page_description,page_theme
			FROM overline.workspaces WHERE slug=$1 AND page_enabled`, slug).Scan(&page.Title, &page.Description, &page.Theme)
		if errors.Is(err, pgx.ErrNoRows) {
			return publicapi.ErrPageNotFound
		}
		if err != nil {
			return err
		}
		pilotPage(slug, &page)
		page.UpdatedAt = time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z")
		page.Components, err = publicComponents(ctx, tx, slug, now, compact)
		if err != nil {
			return err
		}
		page.Incidents, err = publicIncidents(ctx, tx, slug, page.Components)
		return err
	})
	return page, err
}

func publicComponents(ctx context.Context, tx pgx.Tx, slug string, now int64, compact bool) ([]publicapi.Component, error) {
	rows, err := tx.Query(ctx, `
		SELECT id,name,state,uptime,daily,source,checked,period,windows,created,external FROM (
			SELECT m.id,m.name,CASE WHEN m.paused THEN 'paused' ELSE m.state END AS state,
				h.uptime,h.daily,'' AS source,0 AS section,m.created,m.checked,m.period,
                (m.workspace='pilot' AND m.kind='http' AND m.id=$5 AND m.name=$6 AND m.target=$7) AS external,
                CASE WHEN $4 THEN NULL ELSE (
                   SELECT json_agg(w ORDER BY days) FROM (
                    SELECT days,$3::bigint AS until,min(first_check) AS since,max(last_check) AS observed,sum(total) AS total,sum(passing) AS passing,
                     json_agg(b ORDER BY slot) AS buckets FROM (
                     SELECT days,slots-1-least(slots-1,($3::bigint-time)/width_ms) AS slot,
                       min(time) as first_check,max(time) as last_check,count(*) AS total,count(*) FILTER(WHERE state!='down') AS passing,
                       bool_or(state='degraded') AS degraded
                     FROM overline.checks x
                     JOIN (VALUES (1,24,3600000),(7,28,21600000),(30,30,86400000),(90,90,86400000))
                     d(days,slots,width_ms) ON x.time >= $3::bigint-days::bigint*86400000
                     WHERE x.workspace=m.workspace AND x.monitor=m.id AND x.time BETWEEN $2 AND $3 AND x.state!='pending'
                     GROUP BY days,slot) b GROUP BY days
                   ) w) END AS windows
			FROM overline.monitors m
			CROSS JOIN LATERAL (
				SELECT (100.0 * sum(passing) / sum(total))::double precision AS uptime,
					CASE WHEN $4 THEN NULL ELSE json_object_agg(bucket,100.0 * passing / total) END AS daily
				FROM (
					SELECT c.time / 86400000 AS bucket,count(*) AS total,
						count(*) FILTER (WHERE c.state <> 'down') AS passing
					FROM overline.checks c
					WHERE c.workspace=m.workspace AND c.monitor=m.id
						AND c.time BETWEEN $2 AND $3 AND c.state <> 'pending'
					GROUP BY bucket
				) samples
			) h
			WHERE m.workspace=$1 AND m.published
			UNION ALL
			SELECT id,name,state,NULL,NULL,'manual',1,created,NULL,NULL,false,NULL
			FROM overline.status_components WHERE workspace=$1
		) components ORDER BY section,created,id`, slug, now-statusWindow.Milliseconds(), now, compact, githubHomepage.id, githubHomepage.label, githubHomepage.url)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	components := make([]publicapi.Component, 0)
	for rows.Next() {
		var item publicapi.Component
		var daily, windows []byte
		var created int64
		if err := rows.Scan(&item.ID, &item.Name, &item.State, &item.Uptime, &daily, &item.Source, &item.CheckedAt, &item.IntervalSeconds, &windows, &created, &item.External); err != nil {
			return nil, err
		}
		item.Name = pilotLabel(slug, item.ID, item.Name)
		item.Freshness = observation(item.State, item.CheckedAt, item.IntervalSeconds, now)
		if !compact && item.Source != "manual" {
			if daily == nil {
				daily = []byte("null")
			}
			item.Daily = daily
			item.Windows = windows
			if created > 0 && created <= now {
				item.MonitoringSince = &created
			}
		}
		components = append(components, item)
	}
	return components, rows.Err()
}

func publicIncidents(ctx context.Context, tx pgx.Tx, slug string, components []publicapi.Component) ([]publicapi.Incident, error) {
	rows, err := tx.Query(ctx, `
		SELECT i.id,i.title,i.impact,i.state,i.opened,i.resolved,COALESCE(u.updates,'[]'::json),
			COALESCE(ic.component,i.monitor)
		FROM overline.incidents i
		LEFT JOIN overline.monitors m ON m.workspace=i.workspace AND m.id=i.monitor
		LEFT JOIN overline.incident_components ic ON ic.workspace=i.workspace AND ic.incident=i.id
		LEFT JOIN LATERAL (
			SELECT json_agg(json_build_object('time',r.time,'state',r.state,'message',r.message)
				ORDER BY r.time DESC,r.ordinal DESC) AS updates
			FROM (
				SELECT time,state,message,ordinal FROM overline.incident_updates
				WHERE workspace=i.workspace AND incident=i.id ORDER BY time DESC,ordinal DESC LIMIT 30
			) r
		) u ON true
		WHERE i.workspace=$1 AND i.published AND (NOT i.automatic OR m.published)
		ORDER BY i.resolved IS NOT NULL,i.opened DESC LIMIT 100`, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	visible := make(map[string]bool, len(components))
	for _, component := range components {
		visible[component.ID] = true
	}
	incidents := make([]publicapi.Incident, 0)
	for rows.Next() {
		var item publicapi.Incident
		var linked *string
		var updates []byte
		if err := rows.Scan(&item.ID, &item.Title, &item.Impact, &item.State, &item.Opened, &item.Resolved, &updates, &linked); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(updates, &item.Updates); err != nil {
			return nil, err
		}
		if linked != nil && visible[*linked] {
			item.ComponentID = linked
		}
		incidents = append(incidents, item)
	}
	return incidents, rows.Err()
}

func observation(state string, checked *int64, cadence *int, now int64) string {
	switch {
	case cadence == nil:
		return "manual"
	case state == "paused":
		return "paused"
	case checked == nil:
		return "pending"
	case now-*checked > int64(*cadence)*1000+90000:
		return "stale"
	default:
		return "fresh"
	}
}

// PublicBadge reads one component with the same visibility as the public status page.
func (s *Store) PublicBadge(ctx context.Context, slug, id string, now int64) (badge publicapi.Badge, err error) {
	err = s.snapshot(ctx, func(ctx context.Context, tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT m.name,CASE WHEN m.paused THEN 'paused' ELSE m.state END,m.checked,m.period
			FROM overline.monitors m JOIN overline.workspaces w ON w.slug=m.workspace
			WHERE w.slug=$1 AND w.page_enabled AND m.published AND m.id=$2
			UNION ALL
			SELECT c.name,c.state,NULL,NULL
			FROM overline.status_components c JOIN overline.workspaces w ON w.slug=c.workspace
			WHERE w.slug=$1 AND w.page_enabled AND c.id=$2
			LIMIT 1`, slug, id).Scan(&badge.Name, &badge.State, &badge.CheckedAt, &badge.IntervalSeconds)
		if errors.Is(err, pgx.ErrNoRows) {
			return publicapi.ErrPageNotFound
		}
		if err != nil {
			return err
		}
		badge.Name = pilotLabel(slug, id, badge.Name)
		badge.Freshness = observation(badge.State, badge.CheckedAt, badge.IntervalSeconds, now)
		return nil
	})
	return badge, err
}
