package features

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/features/endpoint"
	"github.com/shady-labs/cockblock-api/internal/regional"
)

// GitHubCoverage uses the same canonical match, capacity lock and private monitor
// constructor as server enrollment. Reuse never resets history or scheduling.
func GitHubCoverage(ctx context.Context, tx pgx.Tx, slug, target string, create bool) (id, region string, interval, alerts int, err error) {
	q := request{ctx: ctx, tx: tx, slug: slug}
	v, valid := endpoint.Parse(target)
	if !valid || v.Kind != "http" || !strings.HasPrefix(target, "https://") {
		err = invalidTarget
		return
	}
	id, err = q.coverageMatch(v)
	if err != nil {
		return
	}
	interval, region = 120, regional.Default
	if id != "" {
		err = q.row("SELECT period,region FROM overline.monitors WHERE workspace=$1 AND id=$2 FOR SHARE", id).Scan(&interval, &region)
		if err != nil {
			return
		}
	}
	err = q.row(`SELECT (SELECT count(*) FROM overline.subscriptions WHERE workspace=$1 AND enabled AND event!='infrastructure' AND (monitor IS NULL OR monitor=$2))+
 (SELECT count(*) FROM overline.email_rules WHERE workspace=$1 AND source='monitors' AND enabled AND (monitor IS NULL OR monitor=$2))`, id).Scan(&alerts)
	if err != nil || !create || id != "" {
		return
	}
	id, err = q.createCoverageMonitor(v, interval)
	return
}
