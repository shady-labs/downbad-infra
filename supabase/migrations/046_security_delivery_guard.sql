-- Keep the case history editable after retirement. In particular a manual
-- reopening must not re-arm a cancelled webhook or its escalation timer.
CREATE FUNCTION overline.guard_monitor_notification() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $guard$
DECLARE
  asset text;
  origin text;
BEGIN
  SELECT a.id,a.source INTO STRICT asset,origin
    FROM overline.security_findings f
    JOIN overline.security_assets a ON a.workspace=f.workspace AND a.id=f.asset_id
    WHERE f.workspace=NEW.workspace AND f.id=NEW.finding_id;
  IF origin NOT LIKE 'uptime:%' THEN RETURN NEW; END IF;

  -- Both scheduled observations and manual reopenings lock the monitor
  -- before the finding. Never wait in reverse order on a concurrent edit
  -- from an older executable. A missing or locked revision fails closed.
  PERFORM FROM overline.monitors m
    WHERE m.workspace=NEW.workspace AND m.website_revision=asset AND m.kind='http'
      AND m.website_enabled AND NOT m.paused
      AND EXISTS (SELECT FROM overline.runtime WHERE key='website_security_start' AND value>=0)
    FOR SHARE OF m SKIP LOCKED;
  IF NOT FOUND THEN RETURN NULL; END IF;
  RETURN NEW;
END
$guard$;
REVOKE ALL ON FUNCTION overline.guard_monitor_notification() FROM PUBLIC,overline_runtime;
CREATE TRIGGER guard_monitor_notification BEFORE INSERT ON overline.security_notifications
  FOR EACH ROW EXECUTE FUNCTION overline.guard_monitor_notification();
