-- Project access never outlives organization membership. Leaving an
-- organization removes the person's project rows there, which cascades to
-- their sessions, API keys, assistant grants and plans, device requests and
-- GitHub connections in those projects. Monitors, servers, alerts and history
-- belong to the project and stay. Every existing per-user check on
-- app_members therefore also proves organization membership.
CREATE FUNCTION overline.leave_organization_projects() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 DELETE FROM overline.app_members m USING overline.workspaces w
 WHERE w.slug=m.workspace AND w.organization=OLD.organization AND m.user_id=OLD.user_id;
 RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION overline.leave_organization_projects() FROM PUBLIC;
CREATE TRIGGER leave_organization_projects AFTER DELETE ON overline.organization_members
 FOR EACH ROW EXECUTE FUNCTION overline.leave_organization_projects();

-- Rows left behind before this rule existed.
DELETE FROM overline.app_members m USING overline.workspaces w
WHERE w.slug=m.workspace AND NOT EXISTS (SELECT 1 FROM overline.organization_members o
 WHERE o.organization=w.organization AND o.user_id=m.user_id);
