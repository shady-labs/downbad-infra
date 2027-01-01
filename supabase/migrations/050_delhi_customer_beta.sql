-- Keep customer consent, cadence and diagnostics separate from the first-party pilot.
ALTER TABLE overline.community_host ADD COLUMN review_hash bytea, ADD COLUMN review_until bigint NOT NULL DEFAULT 0,
  ADD COLUMN review_at bigint NOT NULL DEFAULT 0, ADD COLUMN review_session_until bigint NOT NULL DEFAULT 0,
  ADD COLUMN review_session_id text NOT NULL DEFAULT '', ADD COLUMN review_session_hash bytea;
ALTER TABLE overline.community_gate ADD COLUMN customer_next_at bigint NOT NULL DEFAULT 0;

CREATE TABLE overline.community_customer_project (
  slot boolean PRIMARY KEY CHECK (slot),
  workspace text NOT NULL REFERENCES overline.workspaces(slug) ON DELETE CASCADE,
  endpoint text NOT NULL CHECK (length(endpoint)<=300),
  verified_until bigint NOT NULL,
  enabled boolean NOT NULL DEFAULT false,
  revision uuid NOT NULL DEFAULT gen_random_uuid()
);
CREATE TABLE overline.community_customer_consent (
  slot boolean PRIMARY KEY CHECK (slot) REFERENCES overline.community_customer_project(slot) ON DELETE CASCADE,
  device text NOT NULL REFERENCES overline.community_host(device) ON DELETE CASCADE,
  state text NOT NULL CHECK (state IN ('pending','accepted','declined','withdrawn')),
  revision uuid NOT NULL DEFAULT gen_random_uuid()
);
ALTER TABLE overline.monitors ADD COLUMN delhi_community boolean NOT NULL DEFAULT false CHECK (NOT delhi_community OR kind='http');
CREATE UNIQUE INDEX one_delhi_monitor ON overline.monitors((true)) WHERE delhi_community;
CREATE TABLE overline.community_customer_jobs (
  id text PRIMARY KEY,
  device text NOT NULL REFERENCES overline.community_host(device) ON DELETE CASCADE,
  workspace text NOT NULL,
  monitor text NOT NULL,
  project_revision uuid NOT NULL,
  consent_revision uuid NOT NULL,
  issued bigint NOT NULL,
  measured bigint,
  status int,
  duration_ms int,
  facts jsonb,
  FOREIGN KEY (workspace,monitor) REFERENCES overline.monitors(workspace,id) ON DELETE CASCADE
);
CREATE INDEX community_customer_samples ON overline.community_customer_jobs(workspace,monitor,issued DESC);
CREATE TABLE overline.community_customer_audit (
  at bigint NOT NULL,
  action text NOT NULL CHECK (action IN ('accept','decline','withdraw')),
  revision uuid PRIMARY KEY
);

CREATE FUNCTION overline.reset_delhi_comparison() RETURNS trigger LANGUAGE plpgsql
  SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  IF NEW.target IS DISTINCT FROM OLD.target THEN
    NEW.delhi_community=false;
  END IF;
  IF NEW.target IS DISTINCT FROM OLD.target OR NOT NEW.delhi_community AND OLD.delhi_community THEN
    DELETE FROM overline.community_customer_jobs WHERE workspace=OLD.workspace AND monitor=OLD.id;
  ELSIF NEW.paused AND NOT OLD.paused THEN
    DELETE FROM overline.community_customer_jobs WHERE workspace=OLD.workspace AND monitor=OLD.id AND measured IS NULL;
  END IF;
  RETURN NEW;
END
$$;
CREATE TRIGGER reset_delhi_comparison BEFORE UPDATE OF target,paused,delhi_community ON overline.monitors
  FOR EACH ROW EXECUTE FUNCTION overline.reset_delhi_comparison();
REVOKE ALL ON FUNCTION overline.reset_delhi_comparison() FROM PUBLIC,overline_runtime;
REVOKE ALL ON overline.community_customer_project,overline.community_customer_consent,
  overline.community_customer_jobs,overline.community_customer_audit FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.community_customer_project,overline.community_customer_consent,
  overline.community_customer_jobs TO overline_runtime;
GRANT SELECT,INSERT,DELETE ON overline.community_customer_audit TO overline_runtime;

-- Invalidate issued customer work through either API version.
CREATE FUNCTION overline.cancel_delhi_customer_jobs() RETURNS trigger LANGUAGE plpgsql
  SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  DELETE FROM overline.community_customer_jobs WHERE measured IS NULL;
  RETURN NEW;
END
$$;
CREATE TRIGGER cancel_delhi_on_host_change AFTER UPDATE OF state,start_hour,end_hour,held_from ON overline.community_host
  FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state OR OLD.start_hour IS DISTINCT FROM NEW.start_hour
    OR OLD.end_hour IS DISTINCT FROM NEW.end_hour OR OLD.held_from IS DISTINCT FROM NEW.held_from)
  EXECUTE FUNCTION overline.cancel_delhi_customer_jobs();
CREATE TRIGGER cancel_delhi_on_global_stop AFTER UPDATE OF enabled ON overline.community_gate
  FOR EACH ROW WHEN (OLD.enabled AND NOT NEW.enabled) EXECUTE FUNCTION overline.cancel_delhi_customer_jobs();
REVOKE ALL ON FUNCTION overline.cancel_delhi_customer_jobs() FROM PUBLIC,overline_runtime;
