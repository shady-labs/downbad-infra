
BEGIN;

CREATE EXTENSION IF NOT EXISTS pg_cron;
CREATE EXTENSION IF NOT EXISTS pg_net WITH SCHEMA extensions;

DO $setup$
DECLARE
  database_password text;
  scheduler_secret text;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'overline_runtime') THEN
    CREATE ROLE overline_runtime LOGIN CONNECTION LIMIT 20;
  END IF;

  IF NOT EXISTS (SELECT 1 FROM vault.secrets WHERE name = 'overline_pilot_db_password') THEN
    database_password := replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');
    PERFORM vault.create_secret(database_password, 'overline_pilot_db_password', 'Database password for the Overline application role');
    EXECUTE format('ALTER ROLE overline_runtime PASSWORD %L', database_password);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM vault.secrets WHERE name = 'overline_pilot_tick_secret') THEN
    scheduler_secret := replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');
    PERFORM vault.create_secret(scheduler_secret, 'overline_pilot_tick_secret', 'Bearer secret for the Overline scheduled worker');
  END IF;
END;
$setup$;

GRANT USAGE ON SCHEMA overline TO overline_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA overline TO overline_runtime;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA overline TO overline_runtime;

DO $permissions$
BEGIN
  IF to_regclass('overline.github_audit') IS NOT NULL THEN
    REVOKE UPDATE, DELETE ON overline.github_audit, overline.github_deliveries FROM overline_runtime;
  END IF;
  IF to_regclass('overline.community_gate') IS NOT NULL THEN
    REVOKE INSERT, DELETE ON overline.community_gate FROM overline_runtime;
    REVOKE DELETE ON overline.community_jobs FROM overline_runtime;
  END IF;
  IF to_regclass('overline.community_contributor_gate') IS NOT NULL THEN
    REVOKE INSERT, DELETE ON overline.community_contributor_gate FROM overline_runtime;
  END IF;
  IF to_regclass('overline.community_contributor_declines') IS NOT NULL THEN
    REVOKE UPDATE ON overline.community_contributor_declines FROM overline_runtime;
  END IF;
  IF to_regclass('overline.website_observations') IS NOT NULL THEN
    REVOKE UPDATE,DELETE ON overline.website_observations FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_baselines') IS NOT NULL THEN
    REVOKE UPDATE,DELETE ON overline.security_baselines FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_notification_routes') IS NOT NULL THEN
    REVOKE UPDATE ON overline.security_notification_routes FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_notifications') IS NOT NULL THEN
    REVOKE DELETE ON overline.security_notifications FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_findings') IS NOT NULL THEN
    REVOKE DELETE ON overline.security_findings FROM overline_runtime;
    REVOKE UPDATE, DELETE ON overline.security_finding_history FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_observations') IS NOT NULL THEN
    REVOKE UPDATE, DELETE ON overline.security_observations FROM overline_runtime;
  END IF;
  IF to_regclass('overline.security_assets') IS NOT NULL THEN
    REVOKE DELETE ON overline.security_assets FROM overline_runtime;
  END IF;
  IF to_regclass('overline.admin_reports') IS NOT NULL THEN
    REVOKE INSERT, UPDATE, DELETE ON overline.admin_reports, overline.admin_report_images FROM overline_runtime;
  END IF;
  IF to_regclass('overline.link_events') IS NOT NULL THEN
    REVOKE SELECT,UPDATE,DELETE ON overline.link_events FROM overline_runtime;
  END IF;
  IF to_regclass('overline.monitor_servers') IS NOT NULL THEN
    REVOKE UPDATE ON overline.monitor_servers FROM overline_runtime;
  END IF;
  IF to_regclass('overline.organization_members') IS NOT NULL THEN
    REVOKE UPDATE ON overline.organizations, overline.organization_members FROM overline_runtime;
    GRANT UPDATE(name) ON overline.organizations TO overline_runtime;
    GRANT UPDATE(role) ON overline.organization_members TO overline_runtime;
  END IF;
  IF to_regclass('overline.organization_invitations') IS NOT NULL THEN
    REVOKE DELETE ON overline.organization_invitations FROM overline_runtime;
  END IF;
  IF to_regprocedure('overline.revoke_departed_keys()') IS NOT NULL THEN
    REVOKE UPDATE ON overline.organization_invitations FROM overline_runtime;
    GRANT UPDATE(state,link_hash,email_hash,sent,expires,accepted_by,decided,delivery,delivery_state,delivery_due,attempts,lease,lease_until)
      ON overline.organization_invitations TO overline_runtime;
  END IF;
  IF to_regclass('overline.organization_audit') IS NOT NULL THEN
    REVOKE UPDATE, DELETE ON overline.organization_audit FROM overline_runtime;
  END IF;
  IF to_regclass('overline.platform_admins') IS NOT NULL THEN
    REVOKE INSERT, UPDATE, DELETE ON overline.platform_admins FROM overline_runtime;
    REVOKE UPDATE, DELETE ON overline.admin_audit FROM overline_runtime;
    REVOKE UPDATE ON overline.admin_visits FROM overline_runtime;
  END IF;
  IF to_regprocedure('overline.change_admin(text,text,boolean)') IS NOT NULL THEN
    GRANT EXECUTE ON FUNCTION overline.change_admin(text,text,boolean) TO overline_runtime;
  END IF;
  IF to_regclass('overline.oauth_tickets') IS NOT NULL THEN
    REVOKE UPDATE ON overline.oauth_decisions,overline.oauth_tickets FROM overline_runtime;
    GRANT UPDATE(spent) ON overline.oauth_tickets TO overline_runtime;
  END IF;
END;
$permissions$;

COMMIT;
