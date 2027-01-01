ALTER TABLE overline.monitors
  ADD COLUMN region_mode text NOT NULL DEFAULT 'pinned'
    CHECK (region_mode IN ('pinned','auto') AND (region_mode='pinned' OR kind='http')),
  ADD COLUMN region_reselect_after bigint NOT NULL DEFAULT 0;

CREATE TABLE overline.monitor_regions (
  workspace text NOT NULL,
  monitor text NOT NULL,
  region text NOT NULL CHECK (region IN ('iad1','bom1','sin1')),
  due bigint NOT NULL,
  lease text,
  lease_until bigint,
  checked bigint,
  coverage_gap bigint,
  auto_candidate boolean NOT NULL DEFAULT false,
  candidate_expires bigint,
  PRIMARY KEY (workspace,monitor,region),
  FOREIGN KEY (workspace,monitor) REFERENCES overline.monitors(workspace,id) ON DELETE CASCADE,
  CHECK (auto_candidate = (candidate_expires IS NOT NULL))
);
CREATE INDEX monitor_regions_due ON overline.monitor_regions(workspace,due);
CREATE INDEX monitor_regions_capacity ON overline.monitor_regions(region);

-- The earlier API and public uptime consumers keep reading only primary checks.
CREATE TABLE overline.regional_checks (
  workspace text NOT NULL,
  monitor text NOT NULL,
  region text NOT NULL CHECK (region IN ('iad1','bom1','sin1')),
  time bigint NOT NULL,
  state text NOT NULL CHECK (state IN ('operational','degraded','down','gap')),
  latency integer,
  detail text NOT NULL DEFAULT '',
  http_status integer,
  duration_ms integer,
  slow_ms integer,
  dns_ms integer,
  connect_ms integer,
  tls_ms integer,
  first_byte_ms integer,
  PRIMARY KEY (workspace,monitor,region,time),
  FOREIGN KEY (workspace,monitor) REFERENCES overline.monitors(workspace,id) ON DELETE CASCADE
);
CREATE INDEX regional_checks_retention ON overline.regional_checks(workspace,time);

-- Use the same admission lock for old API writes and automatic promotion.
CREATE FUNCTION overline.reserve_managed_monitor_region() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  IF NEW.region='iad1' THEN RETURN NEW; END IF;
  IF TG_OP='UPDATE' AND OLD.region=NEW.region THEN RETURN NEW; END IF;
  PERFORM pg_advisory_xact_lock(205,1);
  DELETE FROM overline.monitor_regions WHERE workspace=NEW.workspace AND monitor=NEW.id AND region=NEW.region;
  IF EXISTS (
    SELECT FROM overline.monitor_regions r WHERE r.region=NEW.region
      AND (r.candidate_expires IS NULL OR r.candidate_expires>extract(epoch FROM clock_timestamp())*1000)
  ) THEN
    RAISE EXCEPTION 'Managed region is at capacity' USING ERRCODE='23505', CONSTRAINT='one_remote_monitor_per_region';
  END IF;
  RETURN NEW;
END
$$;
CREATE TRIGGER reserve_managed_monitor_region BEFORE INSERT OR UPDATE OF region ON overline.monitors
  FOR EACH ROW EXECUTE FUNCTION overline.reserve_managed_monitor_region();

CREATE FUNCTION overline.reserve_managed_secondary_region() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  PERFORM pg_advisory_xact_lock(205,1);
  IF NOT EXISTS (
    SELECT FROM overline.monitors m WHERE m.workspace=NEW.workspace AND m.id=NEW.monitor
      AND m.kind='http' AND m.region<>NEW.region
      AND (NEW.region='iad1' OR (m.period>=300 AND m.timeout<=8))
      AND (NOT NEW.auto_candidate OR m.region_mode='auto')
  ) THEN
    RAISE EXCEPTION 'Location does not match monitor settings' USING ERRCODE='23514';
  END IF;
  IF NEW.region<>'iad1' AND (EXISTS (SELECT FROM overline.monitors m WHERE m.region=NEW.region) OR EXISTS (
    SELECT FROM overline.monitor_regions r WHERE r.region=NEW.region
      AND (r.workspace,r.monitor)<>(NEW.workspace,NEW.monitor)
      AND (r.candidate_expires IS NULL OR r.candidate_expires>extract(epoch FROM clock_timestamp())*1000)
  )) THEN
    RAISE EXCEPTION 'Managed region is at capacity' USING ERRCODE='23505', CONSTRAINT='one_remote_monitor_per_region';
  END IF;
  RETURN NEW;
END
$$;
CREATE TRIGGER reserve_managed_secondary_region BEFORE INSERT OR UPDATE OF region,candidate_expires ON overline.monitor_regions
  FOR EACH ROW EXECUTE FUNCTION overline.reserve_managed_secondary_region();

REVOKE ALL ON FUNCTION overline.reserve_managed_monitor_region(),overline.reserve_managed_secondary_region()
  FROM PUBLIC,overline_runtime;
REVOKE ALL ON overline.monitor_regions,overline.regional_checks FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.monitor_regions TO overline_runtime;
GRANT SELECT,INSERT,DELETE ON overline.regional_checks TO overline_runtime;


-- Invalidate outstanding region work through the old API as well as the new.
CREATE FUNCTION overline.reset_managed_monitor_regions() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  IF NEW.target IS DISTINCT FROM OLD.target THEN
    DELETE FROM overline.regional_checks WHERE workspace=NEW.workspace AND monitor=NEW.id;
    DELETE FROM overline.monitor_regions WHERE workspace=NEW.workspace AND monitor=NEW.id AND auto_candidate;
    UPDATE overline.monitor_regions SET checked=NULL,coverage_gap=NULL,due=NEW.due,lease=NULL,lease_until=NULL
      WHERE workspace=NEW.workspace AND monitor=NEW.id;
  ELSIF NEW.paused<>OLD.paused OR NEW.period<>OLD.period OR NEW.timeout<>OLD.timeout OR NEW.region_mode<>OLD.region_mode THEN
    DELETE FROM overline.monitor_regions WHERE workspace=NEW.workspace AND monitor=NEW.id AND auto_candidate;
    UPDATE overline.monitor_regions SET lease=NULL,lease_until=NULL WHERE workspace=NEW.workspace AND monitor=NEW.id;
  END IF;
  IF NEW.period<300 OR NEW.timeout>8 THEN
    DELETE FROM overline.monitor_regions WHERE workspace=NEW.workspace AND monitor=NEW.id AND region<>'iad1';
  END IF;
  RETURN NEW;
END
$$;
CREATE TRIGGER reset_managed_monitor_regions AFTER UPDATE OF target,paused,period,timeout,region_mode ON overline.monitors
  FOR EACH ROW EXECUTE FUNCTION overline.reset_managed_monitor_regions();
REVOKE ALL ON FUNCTION overline.reset_managed_monitor_regions() FROM PUBLIC,overline_runtime;
