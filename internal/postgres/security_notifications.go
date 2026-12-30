package postgres

import (
	"context"

	"github.com/shady-labs/cockblock-api/internal/outbox"
)

// Revalidate monitor ownership both at claim and immediately before send.
// Independent reporters have no monitor and keep their existing routes.
const activeSecuritySource = ` AND EXISTS (
 SELECT FROM overline.security_findings f
 JOIN overline.security_assets a ON a.workspace=f.workspace AND a.id=f.asset_id
 WHERE f.workspace=n.workspace AND f.id=n.finding_id
   AND (a.source NOT LIKE 'uptime:%' OR EXISTS (
     SELECT FROM overline.monitors m
     WHERE m.workspace=a.workspace AND m.website_revision=a.id AND m.kind='http'
       AND m.website_enabled AND NOT m.paused
       AND EXISTS (SELECT FROM overline.runtime WHERE key='website_security_start' AND value>=0)
   ))
)`

// Append to the existing batch in the same statement. A storm of findings
// cannot enlarge the delivery budget or delay scheduled availability alerts.
// Serialize by finding revision even when timestamps are equal. An escalation
// must wait for the opening notification to leave the queue.
const claimSecurityNotifications = `,
security_ready AS (
 SELECT n.id,s.url FROM overline.security_notifications n
 JOIN overline.security_notification_routes r
   ON r.workspace=n.workspace AND r.subscription=n.subscription AND r.id=n.route_id
 JOIN overline.subscriptions s ON s.workspace=n.workspace AND s.id=n.subscription
 WHERE n.workspace=$1 AND n.state='queued' AND n.due<=$2 AND s.enabled AND s.monitor IS NULL
   AND (n.lease_until IS NULL OR n.lease_until<=$2)
   ` + activeSecuritySource + `
   AND NOT EXISTS (
     SELECT FROM overline.security_notifications p WHERE p.workspace=n.workspace
       AND p.route_id=n.route_id AND p.finding_id=n.finding_id AND p.subscription=n.subscription AND p.state='queued'
       AND (p.revision<n.revision OR
         (p.revision=n.revision AND p.kind<>'escalated' AND n.kind='escalated')))
 ORDER BY n.due,n.id LIMIT ($3-(SELECT count(*) FROM claimed)) FOR UPDATE OF n SKIP LOCKED
), security_claimed AS (
 UPDATE overline.security_notifications n SET lease=$4,lease_until=$5
 FROM security_ready r WHERE n.workspace=$1 AND n.id=r.id AND n.state='queued'
 RETURNING n.*,r.url
), batch AS (
 SELECT claimed.id,s.url,claimed.event,claimed.payload,claimed.lease,claimed.attempts,claimed.due
 FROM claimed JOIN overline.subscriptions s ON s.workspace=claimed.workspace AND s.id=claimed.subscription
 UNION ALL
 SELECT n.id,n.url,'security.'||n.kind,
   jsonb_build_object('deliveryId',n.id,'event','security.'||n.kind,'severity',n.severity,
     'time',to_char(to_timestamp(n.created/1000.0) AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
     'evidencePath','/v1/findings/'||n.finding_id)::text,n.lease,n.attempts,n.due
 FROM security_claimed n
)
SELECT id,url,event,payload,lease,attempts FROM batch ORDER BY due,id`

func (s *Store) finishSecurityNotification(ctx context.Context, workspace string, d outbox.Delivery, c outbox.Completion) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE overline.security_notifications
		SET attempts=$3,state=$4,due=$5,lease=NULL,lease_until=NULL
		WHERE workspace=$1 AND id=$2 AND lease=$6 AND state='queued' AND attempts=$7`,
		workspace, d.ID, c.Attempts, c.State, c.Due.UnixMilli(), d.Lease, d.Attempts)
	return tag.RowsAffected() == 1, err
}

// Revalidate a leased delivery after it has been handed to the dispatcher.
// Revocation can stop a claim waiting for its goroutine, not HTTP already sent.
func (s *Store) canSendSecurity(workspace string, d outbox.Delivery) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		var active bool
		err := s.pool.QueryRow(ctx, `SELECT EXISTS (
      SELECT FROM overline.security_notifications n
      JOIN overline.security_notification_routes r
        ON r.workspace=n.workspace AND r.subscription=n.subscription AND r.id=n.route_id
      JOIN overline.subscriptions s ON s.workspace=r.workspace AND s.id=r.subscription
      WHERE n.workspace=$1 AND n.id=$2 AND n.lease=$3 AND n.state='queued'
        AND n.lease_until>extract(epoch FROM clock_timestamp())*1000
        AND s.enabled AND s.monitor IS NULL AND s.url=$4
        `+activeSecuritySource+`
    )`, workspace, d.ID, d.Lease, d.URL).Scan(&active)
		return active, err
	}
}
