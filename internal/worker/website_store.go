package worker

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shady-labs/cockblock-api/internal/network"
	"github.com/shady-labs/cockblock-api/internal/website"
)

// One asset per target revision. A monitor edit retires its checks and keeps
// the old evidence. Neither source component can be supplied by a reporter.
func saveWebsite(ctx context.Context, tx pgx.Tx, m monitor, u *url.URL, site *network.Website, at, until, observed int64) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT website_revision FROM overline.monitors
 WHERE workspace=$1 AND id=$2 AND website_revision=$3 AND website_enabled AND NOT paused
  AND kind='http' AND target=$4 AND region=$5 AND coalesce(coverage_gap,checked)=$6
  AND EXISTS (SELECT FROM overline.runtime WHERE key='website_security_start' AND value>=0)
 FOR SHARE NOWAIT`, m.Workspace, m.ID, m.WebsiteID, *m.Target, m.Region, at).Scan(&id)
	if err != nil {
		return err
	}

	checks := websiteChecks(u, m.Period)
	config, err := json.Marshal(checks)
	if err != nil {
		return err
	}
	name := m.Name
	if !website.ValidLabel(name) {
		name = "HTTP monitor"
	}
	_, err = tx.Exec(ctx, `INSERT INTO overline.security_assets AS a
 (workspace,id,environment,source,source_id,kind,name,owner,checks)
 VALUES ($1,$2,'monitored',$3,$4,'service',$5,'workspace',$6::jsonb)
 ON CONFLICT (workspace,id) DO UPDATE SET checks=excluded.checks,name=excluded.name
 WHERE a.source=excluded.source AND a.source_id=excluded.source_id AND
  (a.checks<>excluded.checks OR a.name<>excluded.name)`,
		m.Workspace, id, "uptime:"+m.Region, m.ID+":"+id, name, string(config))
	if err != nil {
		return err
	}

	var approved, candidate string
	err = tx.QueryRow(ctx, `SELECT coalesce(a.dns_candidate,''),coalesce((
 SELECT w.fingerprint FROM overline.security_baselines b JOIN overline.website_observations w
  ON w.workspace=b.workspace AND w.observation_id=b.observation_id
 WHERE b.workspace=a.workspace AND b.asset_id=a.id AND b.rule='dns-change' AND b.environment=a.environment
 ORDER BY b.revision DESC LIMIT 1),'')
 FROM overline.security_assets a WHERE a.workspace=$1 AND a.id=$2 AND a.source=$3 AND a.source_id=$4
 FOR UPDATE OF a`, m.Workspace, id, "uptime:"+m.Region, m.ID+":"+id).Scan(&candidate, &approved)
	if err != nil {
		return err
	}
	values, next := siteReadings(checks, site, at, until, observed, approved, candidate)
	if next != candidate {
		if _, err = tx.Exec(ctx, `UPDATE overline.security_assets SET dns_candidate=nullif($3,'')
    WHERE workspace=$1 AND id=$2`, m.Workspace, id, next); err != nil {
			return err
		}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertWebsite, m.Workspace, id, string(data), max(at, observed, time.Now().UnixMilli()))
	return err
}

// Write one batch of changes. Refresh unchanged facts at most twice an hour.
// Cached registry observations keep their original timestamp and evidence age.
const insertWebsite = `WITH facts AS (
 SELECT r.*,gen_random_uuid()::text AS id FROM jsonb_to_recordset($3::jsonb)
 AS r(rule text,at bigint,outcome text,facts jsonb,fingerprint text)
 LEFT JOIN LATERAL (
  SELECT o.observed_at,o.outcome AS previous,w.facts AS previous_facts,w.fingerprint AS previous_dns
  FROM overline.security_observations o
  JOIN overline.website_observations w ON w.workspace=o.workspace AND w.observation_id=o.id
  WHERE o.workspace=$1 AND o.asset_id=$2 AND o.rule=r.rule
  ORDER BY o.observed_at DESC LIMIT 1
 ) last ON true
 WHERE last.observed_at IS NULL OR (r.at>last.observed_at AND
  (r.at-last.observed_at>=1800000 OR last.previous<>r.outcome OR last.previous_facts<>r.facts
    OR last.previous_dns IS DISTINCT FROM nullif(r.fingerprint,'')))
), inserted AS (
 INSERT INTO overline.security_observations(workspace,id,asset_id,writer_id,version,event_id,
   rule,rule_version,observed_at,received_at,outcome,gap_reason,evidence_ref,expires_at)
 SELECT $1,id,$2,'uptime',1,rule||'-'||at::text,rule,'website-v1',at,$4,outcome,
   CASE WHEN outcome='gap' THEN 'unavailable' END,
   CASE WHEN outcome<>'gap' THEN gen_random_uuid() END,
   CASE WHEN outcome<>'gap' THEN at+CASE WHEN rule='domain-expiry' THEN 93600000 ELSE 3600000 END END
 FROM facts ON CONFLICT (workspace,asset_id,event_id) DO NOTHING RETURNING id
)
INSERT INTO overline.website_observations(workspace,observation_id,facts,fingerprint)
 SELECT $1,i.id,f.facts,nullif(f.fingerprint,'') FROM inserted i JOIN facts f ON f.id=i.id`
