package postgres

import (
	"context"
	"time"

	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

const regionSampleColumns = "time,state,latency,detail,slow_ms,http_status,duration_ms,dns_ms,connect_ms,tls_ms,first_byte_ms"

// A regional view combines history only from the same observed region.
func regionalReadings(regionParam string) string {
	return "SELECT " + regionSampleColumns + " FROM overline.checks WHERE workspace=$1 AND monitor=$2 AND probe_region=" + regionParam + " AND state<>'pending' " +
		"UNION ALL SELECT " + regionSampleColumns + " FROM overline.regional_checks WHERE workspace=$1 AND monitor=$2 AND region=" + regionParam + " AND state<>'gap'"
}

func (r reader) Regions(ctx context.Context, monitor monitorapi.Monitor, span string, website bool) (monitorapi.RegionalHistory, error) {
	out := monitorapi.RegionalHistory{Primary: monitor.Region}
	if monitor.Type != "http" {
		return out, monitorapi.ErrNotFound
	}
	if _, ok := monitorRanges[span]; !ok && span != "" && span != "live" {
		return out, monitorapi.ErrInvalidRange
	}
	now := time.Now().UnixMilli()
	for _, region := range append([]string{monitor.Region}, monitor.SecondaryRegions...) {
		source, err := r.readRegion(ctx, monitor, region, span, now)
		if err != nil {
			return out, err
		}
		out.Sources = append(out.Sources, source)
	}
	if monitor.DelhiCommunity {
		source, err := r.readDelhi(ctx, monitor, span, now, website)
		if err != nil {
			return out, err
		}
		out.Sources = append(out.Sources, source)
	}
	return out, nil
}

func (r reader) readRegion(ctx context.Context, monitor monitorapi.Monitor, region, span string, now int64) (monitorapi.RegionSource, error) {
	source := monitorapi.RegionSource{Region: region}
	if region == monitor.Region {
		source.CoverageGap = monitor.CoverageGap
	} else if err := r.tx.QueryRow(ctx, `SELECT coverage_gap FROM overline.monitor_regions
 WHERE workspace=$1 AND monitor=$2 AND region=$3 AND NOT auto_candidate`, r.workspace, monitor.ID, region).Scan(&source.CoverageGap); err != nil {
		return source, err
	}
	rows, err := r.tx.Query(ctx, `SELECT time,state,latency,detail,$3::text,slow_ms,http_status,duration_ms,dns_ms,connect_ms,tls_ms,first_byte_ms
 FROM (`+regionalReadings("$3")+`) samples ORDER BY time DESC LIMIT 24`, r.workspace, monitor.ID, region)
	if err != nil {
		return source, err
	}
	source.Items, err = scanChecks(rows)
	if err != nil {
		return source, err
	}
	if len(source.Items) > 0 {
		source.CheckedAt = &source.Items[0].Time
	}
	if span != "" && span != "live" {
		source.Analytics, err = r.checkAnalytics(ctx, monitor.ID, span, region, now)
	}
	return source, err
}
