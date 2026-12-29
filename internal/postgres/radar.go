package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/shady-labs/cockblock-api/internal/radar"
)

// Radar has its own explicit publication list, independent of status-page
// membership. Edits to the name or destination stop sharing the monitor.
type catalogEntry struct{ slug, label, url, id string }

// An explicit switch selects the identity BEFORE looking up monitors. A
// missing, paused or failing apex row must never fall back to a pilot sample.
var original = map[string]catalogEntry{
	"down-bad": {"down-bad", "down bad gateway", "https://overline-pilot.vercel.app/", "b45b2937-b6df-40b1-bbb0-cf9bd0bd71df"},
	"api":      {"api", "down bad API", "https://overline-pilot.vercel.app/health", "58f6cecf-d2ac-4b04-9d24-1164c565fd47"},
	"status":   {"status", "down bad status", "https://overline-pilot.vercel.app/status/pilot", "8768465d-6e42-411c-92c9-798c789300a3"},
}
var githubHomepage = catalogEntry{"github", "GitHub Homepage", "https://github.com/", "f5b4e195-f486-4d72-9d27-ffd024d83a89"}
var catalog = []catalogEntry{
	{"down-bad", "pninefive gateway", radar.Home.URL, radar.Home.ID},
	githubHomepage,
	{"cloudflare", "Cloudflare", "https://www.cloudflare.com/", "2455e219-7a84-495c-9de0-9968bb96392f"},
	{"npm", "npm Registry", "https://registry.npmjs.org/", "84f9aaf5-112b-48f4-951b-2a97e116f575"},
	{"api", "pninefive API", radar.Health.URL, radar.Health.ID},
	{"status", "pninefive status", radar.Status.URL, radar.Status.ID},
	{"github-status", "GitHub Status API", "https://www.githubstatus.com/api/v2/status.json", "c65f0e48-d39b-4b79-8afa-410fc20fb4be"},
	{"supabase", "Supabase", "https://supabase.com/", "13b31adf-5d36-4704-8cb8-5be2b93b1747"},
	{"vercel", "Vercel", "https://vercel.com/", "9f59d319-8a3a-4eb1-8d44-f335f0c33ba3"},
	{"docker", "Docker Hub", "https://hub.docker.com/", "9c81f8a0-6a0a-4d7d-a8c0-a655504f7267"},
}

type RadarItem struct {
	Region       string          `json:"region,omitempty"`
	MeasuredPath string          `json:"measuredPath,omitempty"`
	Slug         string          `json:"slug"`
	Name         string          `json:"name"`
	State        string          `json:"state"`
	Period       int             `json:"period"`
	NextDue      int64           `json:"nextDue"`
	Checked      *int64          `json:"checked"`
	Samples      json.RawMessage `json:"samples"`
	Incidents    json.RawMessage `json:"incidents"`
	Windows      json.RawMessage `json:"windows"`
}

const radarCatalog = `WITH catalog AS (
 SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[])
 WITH ORDINALITY AS c(slug,id,label,url,position)
 WHERE c.slug NOT IN ('down-bad','api','status')
    OR (c.url LIKE 'https://pninefive.xyz/%') = EXISTS (
      SELECT 1 FROM overline.runtime WHERE key='radar_apex_since' AND value>0
    )
)`

const radarMatch = `m.workspace='pilot' AND m.id=c.id
AND m.target=c.url AND m.name=c.label AND m.kind='http' AND NOT m.paused
AND (c.url NOT LIKE 'https://pninefive.xyz/%' OR m.region='iad1')`

// Rolling slots are numbered oldest first. Include the exact window cutoff
// in slot zero. Omit empty slots and derive totals from the same observations.
const radarSQL = radarCatalog + `
SELECT c.slug,c.label,CASE c.url
 WHEN 'https://pninefive.xyz/' THEN '/'
 WHEN 'https://pninefive.xyz/health' THEN '/health'
 WHEN 'https://pninefive.xyz/status/pilot' THEN '/status/pilot'
 ELSE '' END,m.state,m.period,m.checked,m.due,m.region,
 (SELECT json_agg(s ORDER BY s.time) FROM (
   SELECT time,state,latency FROM overline.checks WHERE workspace=m.workspace AND monitor=m.id
   ORDER BY time DESC LIMIT 24
 ) s),
 (SELECT json_agg(i ORDER BY i.opened DESC) FROM (
   SELECT opened,resolved FROM overline.incidents WHERE workspace=m.workspace AND monitor=m.id
   AND automatic AND opened >= $5::bigint-7776000000 ORDER BY opened DESC LIMIT 12
 ) i),
 (SELECT json_agg(h ORDER BY h.days) FROM (
   SELECT days, $5::bigint AS until, min(first_check) AS since,
     sum(total) AS total, sum(passing) AS passing,
     json_agg(json_build_object('slot',slot,'total',total,'passing',passing,
       'latency',latency,'state',state) ORDER BY slot) AS buckets
   FROM (
     SELECT days, slots-1-least(slots-1,($5::bigint-x.time)/width_ms) AS slot,
       min(x.time) AS first_check, count(*) AS total,
       count(*) FILTER (WHERE x.state!='down') AS passing,
       round(avg(x.latency)) AS latency,
       CASE WHEN bool_or(x.state='down') THEN 'down'
            WHEN bool_or(x.state='degraded') THEN 'degraded'
            ELSE 'operational' END AS state
     FROM overline.checks x
     JOIN (VALUES (1,24,3600000),(7,28,21600000),(30,30,86400000),(90,90,86400000))
       d(days,slots,width_ms) ON x.time >= $5::bigint-days::bigint*86400000
     WHERE x.workspace=m.workspace AND x.monitor=m.id AND x.time BETWEEN $5::bigint-7776000000 AND $5
       AND x.state!='pending'
     GROUP BY days,slot
   ) AS bins GROUP BY days
 ) h)
FROM catalog c JOIN overline.monitors m ON ` + radarMatch + `
JOIN overline.workspaces w ON w.slug=m.workspace AND w.page_enabled
ORDER BY c.position`

func catalogArgs() []any {
	var slugs, ids, labels, urls []string
	add := func(c catalogEntry) {
		slugs = append(slugs, c.slug)
		ids = append(ids, c.id)
		labels = append(labels, c.label)
		urls = append(urls, c.url)
	}
	for _, c := range catalog {
		add(c)
		if old, ok := original[c.slug]; ok {
			add(old)
		}
	}
	return []any{slugs, ids, labels, urls}
}
func (db *Store) Radar(ctx context.Context) ([]RadarItem, error) {
	return db.radarAt(ctx, time.Now().UnixMilli())
}

func (db *Store) radarAt(ctx context.Context, until int64) ([]RadarItem, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	rows, err := db.Pool().Query(ctx, radarSQL, append(catalogArgs(), until)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RadarItem, 0, len(catalog))
	for rows.Next() {
		var item RadarItem
		if err := rows.Scan(&item.Slug, &item.Name, &item.MeasuredPath, &item.State, &item.Period, &item.Checked, &item.NextDue, &item.Region, &item.Samples, &item.Incidents, &item.Windows); err != nil {
			return nil, err
		}
		// Rebrand only the public label after the exact stored name and target match.
		if suffix, ok := strings.CutPrefix(item.Name, "down bad "); ok {
			item.Name = "pninefive " + suffix
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
