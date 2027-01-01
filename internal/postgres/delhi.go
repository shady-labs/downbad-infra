package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/monitorapi"
)

func (r reader) DelhiBeta(ctx context.Context, user string) (*monitorapi.DelhiBeta, error) {
	var out monitorapi.DelhiBeta
	err := r.tx.QueryRow(ctx, `SELECT p.enabled,p.endpoint,EXISTS(
  SELECT FROM overline.workspaces w JOIN overline.organization_members o ON o.organization=w.organization AND o.role='owner'
  JOIN overline.app_members m ON m.workspace=w.slug AND m.user_id=o.user_id
  JOIN overline.app_users u ON u.id=o.user_id AND NOT u.suspended WHERE w.slug=p.workspace AND o.user_id=$2)
 FROM overline.community_customer_project p WHERE slot AND p.workspace=$1`, r.workspace, user).Scan(&out.Enabled, &out.Endpoint, &out.CanManage)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &out, err
}

// Read only the current consent and project revisions.
const delhiJobs = ` FROM overline.community_customer_jobs j
 JOIN overline.community_customer_project p ON p.workspace=j.workspace AND p.revision=j.project_revision AND p.enabled
 JOIN overline.community_customer_consent c ON c.device=j.device AND c.revision=j.consent_revision AND c.state='accepted'
 WHERE j.workspace=$1 AND j.monitor=$2 AND j.issued>extract(epoch FROM now())-172800`

const delhiReadings = `SELECT j.measured*1000 AS time,j.duration_ms AS latency,
 CASE WHEN j.status BETWEEN 200 AND 299 THEN 'operational' ELSE 'down' END AS state` + delhiJobs + ` AND j.measured IS NOT NULL AND j.status>0`

func (r reader) readDelhi(ctx context.Context, monitor monitorapi.Monitor, span string, now int64, website bool) (monitorapi.RegionSource, error) {
	const interval = monitorapi.DelhiInterval
	out := monitorapi.RegionSource{Region: monitorapi.DelhiRegion, Items: []monitorapi.Check{}, ExpectedIntervalSeconds: interval}
	rows, err := r.tx.Query(ctx, `SELECT time,state,latency,''::text,'del1'::text,NULL::int,j.status,j.duration_ms,
 NULL::int,NULL::int,NULL::int,NULL::int FROM (
 SELECT j.measured*1000 AS time,CASE WHEN j.status BETWEEN 200 AND 299 THEN 'operational' ELSE 'down' END AS state,
 j.duration_ms AS latency,j.status,j.duration_ms`+delhiJobs+` AND j.measured IS NOT NULL AND j.status>0 ORDER BY j.measured DESC LIMIT 24
 ) j ORDER BY time DESC`, r.workspace, monitor.ID)
	if err != nil {
		return out, err
	}
	out.Items, err = scanChecks(rows)
	if err != nil {
		return out, err
	}
	if len(out.Items) > 0 {
		out.CheckedAt = &out.Items[0].Time
	}
	if span != "" && span != "live" {
		out.Analytics, err = r.checkAnalytics(ctx, monitor.ID, span, monitorapi.DelhiRegion, now)
		if err != nil {
			return out, err
		}
	}
	if monitor.Paused || !monitorapi.DelhiDispatchEnabled() {
		out.CoverageGap = &now
		return out, nil
	}
	var ready bool
	err = r.tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM overline.community_customer_project p
 JOIN overline.community_customer_consent c USING(slot)
 JOIN overline.community_gate g USING(slot)
 JOIN overline.community_host h ON h.device=c.device
 WHERE p.workspace=$1 AND p.enabled AND p.verified_until>$2 AND c.state='accepted' AND g.enabled
 AND h.state='active' AND h.held_from='' AND h.last_poll>$2-600)`, r.workspace, now/1000).Scan(&ready)
	if err != nil {
		return out, err
	}
	if !ready || out.CheckedAt == nil || now-*out.CheckedAt > (interval+600)*1000 {
		out.CoverageGap = &now
		return out, nil
	}
	err = r.delhiFacts(ctx, &out, monitor.ID, now, website)
	return out, err
}

func (r reader) delhiFacts(ctx context.Context, out *monitorapi.RegionSource, id string, now int64, website bool) error {
	var measured *int64
	var code *int
	facts := new(monitorapi.WebsiteFacts)
	err := r.tx.QueryRow(ctx, `SELECT j.measured*1000,j.status,coalesce((j.facts->>'validUntil')::bigint*1000,0),coalesce(j.facts->>'tls',''),
 coalesce((j.facts->>'hsts')::boolean,false),coalesce((j.facts->>'csp')::boolean,false),
 coalesce((j.facts->>'nosniff')::boolean,false),coalesce(j.facts->>'dnsDigest','')<>'',
 CASE WHEN j.facts ? 'dnsDigest' THEN j.facts->>'dnsDigest' <> (
   SELECT prior.facts->>'dnsDigest' FROM overline.community_customer_jobs prior
   WHERE prior.workspace=j.workspace AND prior.monitor=j.monitor
     AND prior.project_revision=j.project_revision AND prior.consent_revision=j.consent_revision
     AND prior.device=j.device AND prior.measured<j.measured AND prior.issued>extract(epoch FROM now())-172800
     AND prior.facts ? 'dnsDigest'
   ORDER BY prior.measured DESC LIMIT 1) END`+delhiJobs+`
 ORDER BY j.issued DESC LIMIT 1`, r.workspace, id).Scan(&measured, &code, &facts.ValidUntil, &facts.TLS, &facts.HSTS, &facts.CSP, &facts.NoSniff, &facts.DNSObserved, &facts.DNSChanged)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if measured == nil || code == nil || *code == 0 {
		out.CoverageGap = &now
	} else if website && facts.ValidUntil > now && facts.TLS != "" {
		facts.At = *measured
		out.Website = facts
	}
	return nil
}
