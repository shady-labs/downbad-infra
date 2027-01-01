package worker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/network"
	"github.com/shady-labs/cockblock-api/internal/regional"
)

type monitor struct {
	Workspace, ID, Name, Kind        string
	Target                           *string
	Period, Timeout, Slow, Threshold int
	Published, Paused                bool
	Created, Due                     int64
	Heartbeat                        *int64
	Failures                         int
	State, Lease, Region             string
	LeaseUntil                       int64
	WebsiteID, WebsiteSalt           string
	WebsiteEnabled                   bool
	WebsiteStart                     int64
	RegionMode                       string
	RegionReselectAfter              int64
}

const monitorIdentity = `m.workspace,m.id,m.name,m.kind,m.target,m.period,m.timeout,m.slow,m.threshold,m.published,m.paused,m.created,`

const monitorWebsiteFields = `COALESCE(m.website_revision,''),COALESCE(m.website_salt::text,''),m.website_enabled,
coalesce((SELECT value FROM overline.runtime WHERE key='website_security_start'),-1),m.region_mode,m.region_reselect_after`

const monitorFields = monitorIdentity + `m.due,m.heartbeat,m.failures,m.state,COALESCE(m.lease,''),m.region,COALESCE(m.lease_until,0),` + monitorWebsiteFields

func (w *Worker) claimMonitors(ctx context.Context, workspace string, now time.Time, limit int, active ...string) ([]monitor, error) {
	rows, err := w.pool.Query(ctx, `WITH ready AS (
  SELECT id FROM overline.monitors
  WHERE workspace=$1 AND NOT paused AND due<=$2 AND (lease_until IS NULL OR lease_until<=$2)
  AND NOT (id=ANY(COALESCE($6::text[], '{}'::text[])))
  ORDER BY due,id LIMIT $3 FOR UPDATE SKIP LOCKED
 ) UPDATE overline.monitors m SET lease=$4,lease_until=$5,
  website_revision=CASE WHEN m.kind='http' AND m.website_enabled THEN coalesce(m.website_revision,gen_random_uuid()::text) ELSE m.website_revision END,
  website_salt=CASE WHEN m.kind='http' AND m.website_enabled THEN coalesce(m.website_salt,gen_random_uuid()) ELSE m.website_salt END
 FROM ready
 WHERE m.workspace=$1 AND m.id=ready.id RETURNING `+monitorFields,
		workspace, now.UnixMilli(), limit, rand.Text(), now.Add(90*time.Second).UnixMilli(), active)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[monitor])
}

func (m monitor) deadline() int64 {
	last := m.Created
	if m.Heartbeat != nil {
		last = *m.Heartbeat
	}
	return last + (int64(m.Period)+int64(m.Timeout))*1000
}

func probe(ctx context.Context, m monitor, now time.Time) network.Result {
	if m.Kind == "heartbeat" {
		switch {
		case now.UnixMilli() > m.deadline():
			return network.Result{State: "down", Detail: "Heartbeat missed"}
		case m.Heartbeat != nil:
			return network.Result{State: "operational", Detail: "Heartbeat received"}
		default:
			return network.Result{State: "pending", Detail: "Waiting for a heartbeat"}
		}
	}
	if m.Target == nil {
		if m.Kind == "http" {
			return network.Result{}
		}
		return network.Result{State: "down", Detail: "Invalid URL"}
	}
	if m.Kind == "http" && m.Region != regional.Default {
		return regional.Check(ctx, m.Region, *m.Target, m.Timeout, m.Slow)
	}
	actual := os.Getenv("VERCEL_REGION")
	if m.Kind == "http" && (actual != "" || os.Getenv("VERCEL") != "") && actual != m.Region {
		return network.Result{}
	}
	result := network.ProbeMonitor(ctx, m.Workspace, m.ID, m.Kind, *m.Target, time.Duration(m.Timeout)*time.Second, m.Slow)
	if ctx.Err() != nil {
		return network.Result{}
	}
	if m.Kind == "http" {
		result.Region = actual
		if actual == "" {
			result.Region = "local"
		}
	}
	return result
}

func (m monitor) next(result network.Result, now int64) (state string, failures int, due int64, event string) {
	state = result.State
	if state == "down" {
		failures = m.Failures + 1
		if failures < m.Threshold {
			state = m.State
		}
	}
	period := int64(m.Period) * 1000
	due = now + period
	// Keep probes on the original schedule across tick jitter and probe latency.
	// Skip missed slots instead of issuing a burst after a delayed worker.
	if m.Kind != "heartbeat" && m.Due > 0 && m.Due <= now && period > 0 {
		due -= (now - m.Due) % period
	}
	if m.Kind == "heartbeat" && m.deadline() >= now {
		due = min(due, m.deadline()+1)
	}
	switch {
	case state == "down" && m.State != "down":
		event = "down"
	case m.State == "down" && (state == "operational" || state == "degraded"):
		event = "recovery"
	}
	return
}

func same[T comparable](a, b *T) bool { return a == b || (a != nil && b != nil && *a == *b) }

// Keep the observed sample, monitor state, transition and outbox writes in one
// transaction. A heartbeat or manual edit during a probe supersedes the claim.
func (w *Worker) recordCheck(ctx context.Context, snapshot monitor, result network.Result, now int64) error {
	var accepted, reevaluatePrimary bool
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+monitorFields+` FROM overline.monitors m WHERE m.workspace=$1 AND m.id=$2 FOR UPDATE`, snapshot.Workspace, snapshot.ID)
		if err != nil {
			return err
		}
		m, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[monitor])
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if m.Lease == "" || m.Lease != snapshot.Lease || m.LeaseUntil <= now {
			return nil
		}
		if m.Paused || m.RegionMode != snapshot.RegionMode || m.Region != snapshot.Region || m.Timeout != snapshot.Timeout || m.Slow != snapshot.Slow || m.Period != snapshot.Period || m.Due != snapshot.Due || !same(m.Target, snapshot.Target) || !same(m.Heartbeat, snapshot.Heartbeat) {
			_, err = tx.Exec(ctx, "UPDATE overline.monitors SET lease=NULL,lease_until=NULL WHERE workspace=$1 AND id=$2", m.Workspace, m.ID)
			return err
		}
		accepted = m.WebsiteEnabled && m.WebsiteID != "" && m.WebsiteID == snapshot.WebsiteID && m.WebsiteStart >= 0
		state, failures, due, event := m.next(result, now)
		if m.Region != regional.Default {
			due = now + int64(m.Period)*1000
		}
		var actual, slow, code, duration, dns, connect, handshake, firstByte any
		if m.Kind == "http" {
			local := m.Region == regional.Default && result.Region == "local" && os.Getenv("VERCEL") == "" && os.Getenv("VERCEL_REGION") == ""
			if result.State == "" || (!local && result.Region != m.Region) {
				result.Website = nil
				_, err = tx.Exec(ctx, `UPDATE overline.monitors SET due=$3,coverage_gap=$4,lease=NULL,lease_until=NULL WHERE workspace=$1 AND id=$2`, m.Workspace, m.ID, due, now)
				return err
			}
			if !local {
				actual = result.Region
			}
			slow, duration = m.Slow, result.Duration
			if p := result.Phases; p != nil {
				dns, connect, handshake, firstByte = p.DNSMs, p.ConnectMs, p.TLSMs, p.FirstByteMs
			}
			if result.Code > 0 {
				code = result.Code
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO overline.checks(workspace,monitor,time,state,latency,detail,probe_region,slow_ms,http_status,duration_ms,dns_ms,connect_ms,tls_ms,first_byte_ms)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, m.Workspace, m.ID, now, result.State, result.Latency, result.Detail, actual, slow, code, duration, dns, connect, handshake, firstByte)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE overline.monitors SET state=$3,failures=$4,due=$5,checked=$6,coverage_gap=NULL,lease=NULL,lease_until=NULL
    WHERE workspace=$1 AND id=$2`, m.Workspace, m.ID, state, failures, due, now)
		if err == nil && event == "" && m.Kind == "http" && m.RegionMode == "auto" && result.Region == m.Region && result.Code >= 200 && result.Code < 300 && (state == "operational" || state == "degraded") {
			reevaluatePrimary = true
		}
		if err != nil || event == "" {
			return err
		}
		incident, incidentDurationMS, err := transition(ctx, tx, m, event, now)
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id FROM overline.subscriptions WHERE workspace=$1 AND enabled
  AND (monitor IS NULL OR monitor=$2) AND (event='both' OR event=$3) ORDER BY id FOR SHARE`, m.Workspace, m.ID, event)
		if err != nil {
			return err
		}
		hooks, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, hook := range hooks {
			data := map[string]any{
				"monitor":  map[string]string{"id": m.ID, "name": m.Name, "type": m.Kind},
				"incident": incident, "state": state, "detail": result.Detail,
			}
			// A failed probe can have a duration without a successful latency sample.
			if result.Duration != nil {
				data["checkDurationMs"] = *result.Duration
			}
			if result.Latency != nil {
				data["latencyMs"] = *result.Latency
			}
			if incidentDurationMS != nil {
				data["incidentDurationMs"] = *incidentDurationMS
			}
			if err := enqueue(ctx, tx, m.Workspace, hook, event, data, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && accepted && snapshot.eligible(time.UnixMilli(now)) {
		w.observeWebsite(ctx, snapshot, result.Website, now)
	}
	if err == nil && reevaluatePrimary {
		w.reconcileAutoRegion(ctx, snapshot, now)
	}
	return err
}

func transition(ctx context.Context, tx pgx.Tx, m monitor, event string, now int64) (*string, *int64, error) {
	var id, state, message string
	var durationMS *int64
	var err error
	if event == "down" {
		id = uuid.NewString()
		state, message = "investigating", "Monitoring checks detected an outage."
		_, err = tx.Exec(ctx, `INSERT INTO overline.incidents(workspace,id,monitor,title,impact,state,published,automatic,opened)
  VALUES($1,$2,$3,$4,'major',$5,$6,true,$7)`, m.Workspace, id, m.ID, m.Name+" is unavailable", state, m.Published, now)
	} else {
		state, message = "resolved", "Monitoring checks are passing again."
		var opened int64
		err = tx.QueryRow(ctx, `UPDATE overline.incidents SET state='resolved',resolved=$3
   WHERE workspace=$1 AND id=(SELECT id FROM overline.incidents WHERE workspace=$1 AND monitor=$2
    AND automatic AND resolved IS NULL ORDER BY opened DESC LIMIT 1 FOR UPDATE) RETURNING id,opened`, m.Workspace, m.ID, now).Scan(&id, &opened)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		if err == nil && opened >= 0 && opened <= now {
			durationMS = new(now - opened)
		}
	}
	if err != nil {
		return nil, nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.incident_updates(workspace,incident,time,state,message)
 VALUES($1,$2,$3,$4,$5)`, m.Workspace, id, now, state, message)
	return &id, durationMS, err
}

func enqueue(ctx context.Context, tx pgx.Tx, workspace, hook, event string, data map[string]any, now int64) error {
	id := uuid.NewString()
	data["deliveryId"], data["event"], data["workspace"] = id, event, workspace
	data["time"] = time.UnixMilli(now).UTC().Format("2006-01-02T15:04:05.000Z")
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.outbox(workspace,id,subscription,event,payload,due,created)
 VALUES($1,$2,$3,$4,$5,$6,$6)`, workspace, id, hook, event, string(payload), now)
	return err
}

// One durable dispatch slot per remote region across edits and concurrent ticks.
func (w *Worker) reserve(ctx context.Context, m monitor) (bool, error) {
	if m.Kind != "http" || m.Region == regional.Default {
		return true, nil
	}
	tag, err := w.pool.Exec(ctx, `INSERT INTO overline.runtime(key,value) VALUES($1,$2)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE overline.runtime.value <= excluded.value-$3`, "probe_"+m.Region, w.now().UnixMilli(), regional.Interval*1000)
	return tag.RowsAffected() == 1, err
}
