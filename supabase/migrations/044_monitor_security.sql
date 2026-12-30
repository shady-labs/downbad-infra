-- Each eligible target gets a fresh asset identity and a private DNS key on
-- its first scheduled claim. No backfill scan or rewrite of existing targets.
ALTER TABLE overline.monitors
  ADD COLUMN website_enabled boolean NOT NULL DEFAULT true,
  ADD COLUMN website_revision text,
  ADD COLUMN website_salt uuid;
CREATE UNIQUE INDEX monitor_website_revision ON overline.monitors(workspace,website_revision)
  WHERE website_revision IS NOT NULL;

-- UTC milliseconds. Negative disables collection without changing uptime.
INSERT INTO overline.runtime(key,value)
  VALUES ('website_security_start', floor(extract(epoch FROM clock_timestamp())*1000)::bigint)
  ON CONFLICT DO NOTHING;
ALTER TABLE overline.security_assets ADD COLUMN dns_candidate text
  CHECK (dns_candidate ~ '^[0-9a-f]{64}$');

-- Retain historical assets and findings, never reuse them after retargeting.
-- Pause and opt-out keep the approved baseline but retire pending deliveries.
CREATE FUNCTION overline.retire_monitor_security() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $retire$
BEGIN
  IF OLD.website_revision IS NULL THEN RETURN NEW; END IF;
  IF TG_OP='DELETE' OR OLD.target IS DISTINCT FROM NEW.target OR OLD.region<>NEW.region OR OLD.kind<>NEW.kind THEN
    UPDATE overline.security_assets SET checks='[]',dns_candidate=NULL
      WHERE workspace=OLD.workspace AND id=OLD.website_revision;
    IF TG_OP<>'DELETE' THEN
      NEW.website_revision=NULL;
      NEW.website_salt=NULL;
    END IF;
  ELSIF NOT NEW.paused AND NEW.website_enabled THEN
    RETURN NEW;
  ELSE
    UPDATE overline.security_assets SET dns_candidate=NULL
      WHERE workspace=OLD.workspace AND id=OLD.website_revision AND dns_candidate IS NOT NULL;
  END IF;
  UPDATE overline.security_notifications n SET state='cancelled',lease=NULL,lease_until=NULL
    FROM overline.security_findings f
    WHERE n.workspace=OLD.workspace AND n.workspace=f.workspace AND n.finding_id=f.id
      AND f.asset_id=OLD.website_revision AND n.state='queued';
  RETURN NEW;
END
$retire$;
REVOKE ALL ON FUNCTION overline.retire_monitor_security() FROM PUBLIC,overline_runtime;
CREATE TRIGGER retire_monitor_security BEFORE UPDATE OF target,region,kind,paused,website_enabled ON overline.monitors
  FOR EACH ROW EXECUTE FUNCTION overline.retire_monitor_security();
CREATE TRIGGER remove_monitor_security AFTER DELETE ON overline.monitors
  FOR EACH ROW EXECUTE FUNCTION overline.retire_monitor_security();
