-- Security delivery requires independent, explicit consent per workspace-wide
-- webhook. Existing subscriptions and historical findings remain untouched.
CREATE TABLE overline.security_notification_routes (
  workspace text NOT NULL,
  subscription text NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  environment text NOT NULL CHECK (environment ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$'),
  minimum_severity text NOT NULL CHECK (minimum_severity IN ('medium','high')),
  actor text NOT NULL,
  created bigint NOT NULL,
  PRIMARY KEY (workspace,subscription),
  FOREIGN KEY (workspace,subscription) REFERENCES overline.subscriptions(workspace,id) ON DELETE CASCADE
);

-- Separate from the general deliveries feed. Preserve the original event and
-- its outcome after consent is withdrawn, but never retain a URL or evidence.
CREATE TABLE overline.security_notifications (
  workspace text NOT NULL,
  id text NOT NULL DEFAULT gen_random_uuid()::text,
  subscription text NOT NULL,
  route_id uuid NOT NULL,
  finding_id text NOT NULL,
  revision bigint NOT NULL,
  kind text NOT NULL CHECK (kind IN ('opened','reopened','escalated','recovered')),
  severity text NOT NULL CHECK (severity IN ('medium','high')),
  created bigint NOT NULL,
  due bigint NOT NULL,
  state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','delivered','cancelled','failed')),
  attempts integer NOT NULL DEFAULT 0,
  lease text,
  lease_until bigint,
  PRIMARY KEY (workspace,id),
  UNIQUE (workspace,subscription,finding_id,revision,kind),
  FOREIGN KEY (workspace,finding_id,revision)
    REFERENCES overline.security_finding_history(workspace,finding_id,revision) ON DELETE CASCADE
);
CREATE INDEX security_notifications_due ON overline.security_notifications(workspace,due) WHERE state='queued';
CREATE INDEX security_notifications_recent ON overline.security_notifications(workspace,created DESC,id);
CREATE INDEX security_notifications_pending ON overline.security_notifications(workspace,finding_id,revision) WHERE state='queued';
REVOKE ALL ON overline.security_notification_routes,overline.security_notifications FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,DELETE ON overline.security_notification_routes TO overline_runtime;
GRANT SELECT,INSERT,UPDATE ON overline.security_notifications TO overline_runtime;

CREATE FUNCTION overline.retire_security_notifications() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $retire$
BEGIN
  UPDATE overline.security_notifications
    SET state='cancelled',lease=NULL,lease_until=NULL
    WHERE workspace=OLD.workspace AND subscription=OLD.subscription AND route_id=OLD.id AND state='queued';
  RETURN OLD;
END
$retire$;
REVOKE ALL ON FUNCTION overline.retire_security_notifications() FROM PUBLIC,overline_runtime;
CREATE TRIGGER retire_security_notifications AFTER DELETE ON overline.security_notification_routes
  FOR EACH ROW EXECUTE FUNCTION overline.retire_security_notifications();

CREATE FUNCTION overline.retire_security_route() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $route$
BEGIN
  DELETE FROM overline.security_notification_routes
    WHERE workspace=OLD.workspace AND subscription=OLD.id;
  RETURN NEW;
END
$route$;
REVOKE ALL ON FUNCTION overline.retire_security_route() FROM PUBLIC,overline_runtime;
CREATE TRIGGER retire_security_route AFTER UPDATE OF enabled,url,monitor ON overline.subscriptions
  FOR EACH ROW WHEN (NOT NEW.enabled OR OLD.url IS DISTINCT FROM NEW.url OR OLD.monitor IS DISTINCT FROM NEW.monitor)
  EXECUTE FUNCTION overline.retire_security_route();

-- An observation replay never emits a second history entry. Assignment alone
-- does not reset the escalation clock. A changed decision retires that clock.
CREATE FUNCTION overline.queue_security_notifications() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $notify$
DECLARE
  target record;
BEGIN
  IF NEW.action='assigned' THEN RETURN NEW; END IF;

  -- Lock the same subscription as disable, replace and opt-out. The route UUID
  -- is checked again at dispatch so re-enrollment cannot revive earlier work.
  FOR target IN
    SELECT r.subscription,r.id,f.severity FROM overline.security_findings f
    JOIN overline.security_assets a ON a.workspace=f.workspace AND a.id=f.asset_id
    JOIN overline.security_notification_routes r ON r.workspace=f.workspace AND r.environment=a.environment
    JOIN overline.subscriptions s ON s.workspace=r.workspace AND s.id=r.subscription
    WHERE NEW.action IN ('opened','reopened','resolved')
      AND f.workspace=NEW.workspace AND f.id=NEW.finding_id AND s.enabled AND s.monitor IS NULL
      AND (r.minimum_severity='medium' OR f.severity='high')
    ORDER BY s.id FOR SHARE OF s
  LOOP
    -- Refresh the route snapshot if FOR SHARE waited behind an opt-out.
    IF NOT EXISTS (SELECT FROM overline.security_notification_routes
        WHERE workspace=NEW.workspace AND subscription=target.subscription AND id=target.id) THEN
      CONTINUE;
    END IF;
    INSERT INTO overline.security_notifications
      (workspace,subscription,route_id,finding_id,revision,kind,severity,created,due)
    SELECT NEW.workspace,target.subscription,target.id,NEW.finding_id,NEW.revision,
      e.kind,target.severity,NEW.created+e.delay_ms,NEW.created+e.delay_ms
    FROM (VALUES
      (CASE WHEN NEW.action='resolved' THEN 'recovered' ELSE NEW.action END,0),
      ('escalated',3600000)
    ) AS e(kind,delay_ms)
    WHERE NEW.action<>'resolved' OR e.kind='recovered'
    ON CONFLICT (workspace,subscription,finding_id,revision,kind) DO NOTHING;
  END LOOP;

  -- Match withdrawal's lock order (subscription before queue). Retire
  -- earlier timers only, never the one just scheduled for a reopening.
  IF NEW.action<>'opened' THEN
    UPDATE overline.security_notifications SET state='cancelled',lease=NULL,lease_until=NULL
      WHERE workspace=NEW.workspace AND finding_id=NEW.finding_id AND revision<NEW.revision
        AND state='queued' AND kind='escalated';
  END IF;
  RETURN NEW;
END
$notify$;
REVOKE ALL ON FUNCTION overline.queue_security_notifications() FROM PUBLIC,overline_runtime;
CREATE TRIGGER queue_security_notifications AFTER INSERT ON overline.security_finding_history
  FOR EACH ROW EXECUTE FUNCTION overline.queue_security_notifications();
