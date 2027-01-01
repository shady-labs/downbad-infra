package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

// Historical values are computed only for the requested monitor and interval.
var monitorRanges = map[string][2]int64{
	"1h": {3600000, 30}, "6h": {21600000, 36}, "24h": {86400000, 24},
	"7d": {604800000, 28}, "30d": {2592000000, 30}, "90d": {7776000000, 90},
}

func (r reader) Analytics(ctx context.Context, id, span string) (any, error) {
	return r.checkAnalytics(ctx, id, span, "", time.Now().UnixMilli())
}

func (r reader) checkAnalytics(ctx context.Context, id, span, region string, now int64) (json.RawMessage, error) {
	cfg, ok := monitorRanges[span]
	if !ok {
		return nil, monitorapi.ErrNotFound
	}
	origin := `SELECT time,latency,state FROM overline.checks
 WHERE workspace=$1 AND monitor=$2 AND time BETWEEN $6 AND $3 AND state!='pending'`
	args := []any{r.workspace, id, now, int(cfg[1]), cfg[0] / cfg[1], now - cfg[0]}
	if region == "del1" {
		origin = "SELECT time,latency,state FROM (" + delhiReadings + ") samples WHERE time BETWEEN $6 AND $3"
	} else if region != "" {
		origin = "SELECT time,latency,state FROM (" + regionalReadings("$7") + ") samples WHERE time BETWEEN $6 AND $3"
		args = append(args, region)
	}
	var raw json.RawMessage
	err := r.tx.QueryRow(ctx, `WITH observed AS (`+origin+`), readings AS (
 SELECT time,latency,state, $4::int-1-least($4::int-1,($3::bigint-time)/$5::bigint) AS slot
 FROM observed
 ), bins AS (
 SELECT slot,count(*) AS total,count(*) FILTER (WHERE state!='down') AS passing,
 round(avg(latency)) AS latency,CASE WHEN bool_or(state='down') THEN 'down'
 WHEN bool_or(state='degraded') THEN 'degraded' ELSE 'operational' END AS state
 FROM readings GROUP BY slot)
 SELECT json_build_object('until',$3::bigint,'since',min(time),'observed',max(time),'width',$5::bigint,'slots',$4::int,'total',count(*),
 'passing',count(*) FILTER (WHERE state!='down'),'average',round(avg(latency)),
 'min',min(latency),'max',max(latency),'p95',percentile_disc(0.95) WITHIN GROUP(ORDER BY latency),
 'p99',percentile_disc(0.99) WITHIN GROUP(ORDER BY latency),
 'buckets',coalesce((SELECT json_agg(b ORDER BY slot) FROM bins b),'[]'::json)) FROM readings`,
		args...).Scan(&raw)
	return raw, err
}
