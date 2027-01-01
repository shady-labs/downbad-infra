package worker

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/regional"
)

const autoCooldown = 30 * time.Minute

// At longer intervals compare manually selected locations only. Cap each
// temporary reservation to about one hour, including all sample windows.
const maxAutoTrialPeriod = 15 * time.Minute

type regionSample struct {
	Duration int
	Healthy  bool
	Time     int64
}

// Require three fresh consecutive operational samples from each source.
// Compare medians with both an absolute and relative improvement.
func regionMedian(readings []regionSample, maxInterval int64) (int, bool) {
	if len(readings) != 3 {
		return 0, false
	}
	durations := make([]int, 0, len(readings))
	for i, r := range readings {
		if !r.Healthy || r.Duration <= 0 || i > 0 && readings[i-1].Time-r.Time > maxInterval {
			return 0, false
		}
		durations = append(durations, r.Duration)
	}
	slices.Sort(durations)
	return durations[1], true
}

func improvesPrimary(primary, candidate int) bool {
	return candidate > 0 && primary-candidate >= max(30, (primary+4)/5)
}

type regionCandidate struct {
	Region    string
	Trial     bool
	Checked   int64
	Available bool
}

func (w *Worker) reconcileAutoRegion(ctx context.Context, snapshot monitor, now int64) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		return selectAutoRegion(ctx, tx, snapshot, now)
	}); err != nil {
		slog.Warn("Automatic probe selection deferred")
	}
}

func selectAutoRegion(ctx context.Context, tx pgx.Tx, snapshot monitor, now int64) error {
	m, err := readAutoMonitor(ctx, tx, snapshot, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || m.RegionMode != "auto" {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT region,auto_candidate,coalesce(checked,0),coverage_gap IS NULL
 FROM overline.monitor_regions WHERE workspace=$1 AND monitor=$2
  AND (NOT auto_candidate OR candidate_expires>$3)
 ORDER BY region`, m.Workspace, m.ID, now)
	if err != nil {
		return err
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[regionCandidate])
	if err != nil {
		return err
	}
	if m.RegionReselectAfter > now && !slices.ContainsFunc(candidates, func(c regionCandidate) bool { return c.Trial }) {
		return nil
	}

	period := time.Duration(m.Period) * time.Second
	since := now - (3*period + 30*time.Second).Milliseconds()
	latency, err := readRegionMedian(ctx, tx, m, m.Region, since, now, true)
	if err != nil {
		return err
	}
	available := regional.Available()
	if m.Region == regional.Default || os.Getenv("VERCEL_REGION") == regional.Default {
		available = append([]string{regional.Default}, available...)
	}
	var winner regionCandidate
	bestReading := latency
	for _, c := range candidates {
		if !c.Available || c.Checked < since || c.Region == m.Region || !slices.Contains(available, c.Region) {
			continue
		}
		reading, err := readRegionMedian(ctx, tx, m, c.Region, since, now, false)
		if err != nil {
			return err
		}
		if reading < bestReading && improvesPrimary(latency, reading) {
			winner, bestReading = c, reading
		}
	}
	if winner.Region != "" {
		return promoteRegion(ctx, tx, m, winner, now)
	}
	if period <= maxAutoTrialPeriod && m.RegionReselectAfter <= now && !slices.ContainsFunc(candidates, func(c regionCandidate) bool { return c.Trial }) {
		return scheduleRegionTrials(ctx, tx, m, available, now)
	}
	return nil
}

func readAutoMonitor(ctx context.Context, tx pgx.Tx, snapshot monitor, now int64) (monitor, error) {
	// A simultaneous edit, new lease, or incident wins over a location change.
	rows, err := tx.Query(ctx, `SELECT `+monitorFields+` FROM overline.monitors m
 WHERE m.workspace=$1 AND m.id=$2 AND m.region=$3 AND m.target IS NOT DISTINCT FROM $4
  AND m.kind='http' AND m.region_mode='auto' AND NOT m.paused AND m.checked=$5
  AND m.state IN ('operational','degraded') AND m.coverage_gap IS NULL AND m.lease IS NULL
  AND m.period=$6 AND m.timeout=$7 AND m.slow=$8
  AND m.period>=300 AND m.timeout BETWEEN 1 AND 8 AND NOT EXISTS (
    SELECT FROM overline.incidents i WHERE i.workspace=m.workspace AND i.monitor=m.id AND i.automatic AND i.resolved IS NULL
  )
 FOR UPDATE NOWAIT`, snapshot.Workspace, snapshot.ID, snapshot.Region, snapshot.Target, now, snapshot.Period, snapshot.Timeout, snapshot.Slow)
	if err != nil {
		return monitor{}, err
	}
	return pgx.CollectOneRow(rows, pgx.RowToStructByPos[monitor])
}

func readRegionMedian(ctx context.Context, tx pgx.Tx, m monitor, region string, since, now int64, primary bool) (int, error) {
	query := `SELECT coalesce(duration_ms,0),coalesce(http_status BETWEEN 200 AND 299 AND state IN ('operational','degraded'),false),time FROM overline.regional_checks
 WHERE workspace=$1 AND monitor=$2 AND region=$3 AND time BETWEEN $4 AND $5 ORDER BY time DESC LIMIT 3`
	if primary {
		query = `SELECT coalesce(duration_ms,0),coalesce(http_status BETWEEN 200 AND 299 AND state IN ('operational','degraded'),false),time FROM overline.checks
 WHERE workspace=$1 AND monitor=$2 AND probe_region=$3 AND time BETWEEN $4 AND $5 ORDER BY time DESC LIMIT 3`
	}
	rows, err := tx.Query(ctx, query, m.Workspace, m.ID, region, since, now)
	if err != nil {
		return 0, err
	}
	samples, err := pgx.CollectRows(rows, pgx.RowToStructByPos[regionSample])
	if err != nil {
		return 0, err
	}
	maxInterval := int64(m.Period)*1000 + max(30000, int64(m.Period)*250)
	median, _ := regionMedian(samples, maxInterval)
	return median, nil
}

func lockRegionCapacity(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(205,1)")
	return err
}

func promoteRegion(ctx context.Context, tx pgx.Tx, m monitor, winner regionCandidate, now int64) error {
	if err := lockRegionCapacity(ctx, tx); err != nil {
		return err
	}
	// Keep one global reservation per remote location through the swap.
	// The configured set stays intact when an explicit secondary wins.
	_, err := tx.Exec(ctx, `DELETE FROM overline.monitor_regions
 WHERE workspace=$1 AND monitor=$2 AND (region=$3 OR auto_candidate)`, m.Workspace, m.ID, winner.Region)
	if err != nil {
		return err
	}
	period := int64(m.Period) * 1000
	_, err = tx.Exec(ctx, `UPDATE overline.monitors SET region=$3,due=greatest(due,$4),region_reselect_after=$5
 WHERE workspace=$1 AND id=$2`, m.Workspace, m.ID, winner.Region, winner.Checked+period, now+autoCooldown.Milliseconds())
	if err != nil || winner.Trial {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.monitor_regions(workspace,monitor,region,due,checked)
 VALUES ($1,$2,$3,$4,$5)`, m.Workspace, m.ID, m.Region, max(m.Due, now+period), now)
	return err
}

func scheduleRegionTrials(ctx context.Context, tx pgx.Tx, m monitor, available []string, now int64) error {
	if err := lockRegionCapacity(ctx, tx); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM overline.monitor_regions WHERE workspace=$1 AND monitor=$2
  AND auto_candidate AND candidate_expires<=$3`, m.Workspace, m.ID, now)
	if err != nil {
		return err
	}
	expires := now + int64(m.Period)*4000 + time.Minute.Milliseconds()
	// Sample only configured locations with an unused reservation. The
	// normal per-region dispatch quota still applies to every trial.
	tag, err := tx.Exec(ctx, `INSERT INTO overline.monitor_regions(workspace,monitor,region,due,auto_candidate,candidate_expires)
 SELECT $1,$2,r.region,$4,true,$5 FROM unnest($3::text[]) AS r(region)
 WHERE r.region<>$6 AND (r.region='iad1' OR (
   NOT EXISTS (SELECT FROM overline.monitors m WHERE m.region=r.region)
   AND NOT EXISTS (SELECT FROM overline.monitor_regions s WHERE s.region=r.region
                   AND (NOT s.auto_candidate OR s.candidate_expires>$4))
 ))
 ON CONFLICT(workspace,monitor,region) DO NOTHING`, m.Workspace, m.ID, available, now, expires, m.Region)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE overline.monitors SET region_reselect_after=$3
 WHERE workspace=$1 AND id=$2`, m.Workspace, m.ID, expires+autoCooldown.Milliseconds())
	return err
}
