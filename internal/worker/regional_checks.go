package worker

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/network"
)

func regionalJobKey(m monitor) string {
	return m.Region + ":" + m.ID
}

func (w *Worker) scheduleRegional(ctx context.Context, tenants []string, now time.Time) {
	for i := range tenants {
		workspace := tenants[(w.cursor+i)%len(tenants)]
		slots, _, active := w.capacity(workspace)
		if slots <= 0 {
			continue
		}
		due, err := w.claimRegional(ctx, workspace, now, slots, active...)
		if err != nil {
			slog.Warn("Regional comparison claims deferred")
			continue
		}
		for _, m := range due {
			w.start(workspace, regionalJobKey(m), 0, func() error {
				if err := w.runRegional(ctx, m); err != nil {
					slog.Warn("Regional comparison deferred")
				}
				return nil
			})
		}
	}
}

func (w *Worker) runRegional(ctx context.Context, m monitor) error {
	allowed, err := w.reserve(ctx, m)
	if err != nil {
		return err
	}
	var result network.Result
	if allowed {
		result = w.probe(ctx, m, w.now())
	}
	return w.recordRegional(ctx, m, result, w.now().UnixMilli())
}

func (w *Worker) claimRegional(ctx context.Context, workspace string, now time.Time, limit int, active ...string) ([]monitor, error) {
	rows, err := w.pool.Query(ctx, `WITH ready AS (
  SELECT r.monitor,r.region FROM overline.monitor_regions r
  JOIN overline.monitors m ON m.workspace=r.workspace AND m.id=r.monitor
  WHERE r.workspace=$1 AND m.kind='http' AND m.target IS NOT NULL AND NOT m.paused
    AND m.region<>r.region AND r.due<=$2 AND (r.lease_until IS NULL OR r.lease_until<=$2)
    AND (NOT r.auto_candidate OR (m.region_mode='auto' AND r.candidate_expires>$2))
    AND NOT (r.region||':'||r.monitor=ANY(COALESCE($6::text[],'{}'::text[])))
  ORDER BY r.due,r.monitor,r.region LIMIT $3 FOR UPDATE OF r SKIP LOCKED
 ) UPDATE overline.monitor_regions r SET lease=$4,lease_until=$5
 FROM ready JOIN overline.monitors m ON m.workspace=$1 AND m.id=ready.monitor
 WHERE r.workspace=$1 AND r.monitor=ready.monitor AND r.region=ready.region
 RETURNING `+monitorIdentity+`r.due,m.heartbeat,m.failures,m.state,r.lease,r.region,r.lease_until,`+monitorWebsiteFields,
		workspace, now.UnixMilli(), limit, rand.Text(), now.Add(90*time.Second).UnixMilli(), active)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[monitor])
}

// Secondary results use an independent lease and history. An edit to the
// monitor or location invalidates the lease before the result can commit.
func (w *Worker) recordRegional(ctx context.Context, m monitor, r network.Result, now int64) error {
	return pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		var current bool
		err := tx.QueryRow(ctx, `SELECT kind='http' AND NOT paused AND region<>$3
    AND target IS NOT DISTINCT FROM $4 AND period=$5 AND timeout=$6 AND slow=$7 AND region_mode=$8
 FROM overline.monitors WHERE workspace=$1 AND id=$2 FOR SHARE`,
			m.Workspace, m.ID, m.Region, m.Target, m.Period, m.Timeout, m.Slow, m.RegionMode).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !current {
			return nil
		}
		if err != nil {
			return err
		}
		var lease string
		err = tx.QueryRow(ctx, `SELECT lease FROM overline.monitor_regions
 WHERE workspace=$1 AND monitor=$2 AND region=$3 AND lease=$4 AND lease_until>$5 AND due=$6
  AND (NOT auto_candidate OR candidate_expires>$5)
 FOR UPDATE`, m.Workspace, m.ID, m.Region, m.Lease, now, m.Due).Scan(&lease)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		period := int64(m.Period) * 1000
		due := now + period
		if r.State == "" || r.Region != m.Region {
			_, err = tx.Exec(ctx, `INSERT INTO overline.regional_checks(workspace,monitor,region,time,state)
 VALUES($1,$2,$3,$4,'gap')`, m.Workspace, m.ID, m.Region, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE overline.monitor_regions SET due=$4,coverage_gap=$5,lease=NULL,lease_until=NULL
 WHERE workspace=$1 AND monitor=$2 AND region=$3`, m.Workspace, m.ID, m.Region, due, now)
			return err
		}

		var dns, connect, tls, firstByte any
		if p := r.Phases; p != nil {
			dns, connect, tls, firstByte = p.DNSMs, p.ConnectMs, p.TLSMs, p.FirstByteMs
		}
		_, err = tx.Exec(ctx, `INSERT INTO overline.regional_checks
 (workspace,monitor,region,time,state,latency,detail,slow_ms,http_status,duration_ms,dns_ms,connect_ms,tls_ms,first_byte_ms)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,0),$10,$11,$12,$13,$14)`,
			m.Workspace, m.ID, m.Region, now, r.State, r.Latency, r.Detail, m.Slow, r.Code, r.Duration, dns, connect, tls, firstByte)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE overline.monitor_regions SET due=$4,checked=$5,coverage_gap=NULL,lease=NULL,lease_until=NULL
 WHERE workspace=$1 AND monitor=$2 AND region=$3`, m.Workspace, m.ID, m.Region, due, now)
		return err
	})
}
