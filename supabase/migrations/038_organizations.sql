-- An organization holds people; each workspace is one of its projects.
-- app_members stays the project access list that sessions, API keys,
-- assistant grants and GitHub connections reference, so none of them change.
-- Every existing workspace becomes the only project of a personal
-- organization whose slug is the workspace slug, owned by its current member.
CREATE TABLE overline.organizations (
  slug text PRIMARY KEY,
  name text NOT NULL,
  created bigint NOT NULL
);
CREATE TABLE overline.organization_members (
  organization text NOT NULL REFERENCES overline.organizations(slug) ON DELETE CASCADE,
  user_id text NOT NULL REFERENCES overline.app_users(id) ON DELETE CASCADE,
  role text NOT NULL CHECK (role IN ('owner','admin','member')),
  joined bigint NOT NULL,
  PRIMARY KEY (organization,user_id)
);
CREATE INDEX organization_members_user ON overline.organization_members(user_id);

ALTER TABLE overline.workspaces ADD COLUMN organization text REFERENCES overline.organizations(slug);
INSERT INTO overline.organizations(slug,name,created) SELECT slug,name,created FROM overline.workspaces;
UPDATE overline.workspaces SET organization=slug;
ALTER TABLE overline.workspaces ALTER COLUMN organization SET NOT NULL;
CREATE INDEX workspaces_organization ON overline.workspaces(organization);
INSERT INTO overline.organization_members(organization,user_id,role,joined)
 SELECT w.organization,m.user_id,'owner',m.joined
 FROM overline.app_members m JOIN overline.workspaces w ON w.slug=m.workspace;

-- Several people may now open one project. Find the single-column UNIQUE by
-- its definition rather than a generated name, and fail if it is missing.
DO $drop$
DECLARE target name;
BEGIN
 SELECT c.conname INTO STRICT target FROM pg_constraint c
 WHERE c.conrelid='overline.app_members'::regclass AND c.contype='u'
  AND c.conkey=ARRAY[(SELECT attnum FROM pg_attribute
   WHERE attrelid='overline.app_members'::regclass AND attname='workspace')];
 EXECUTE format('ALTER TABLE overline.app_members DROP CONSTRAINT %I', target);
END
$drop$;
CREATE INDEX app_members_workspace ON overline.app_members(workspace);

-- The previous API inserts workspaces without an organization. Give each one
-- its own organization so sign-up and admin provisioning keep working.
CREATE FUNCTION overline.workspace_organization() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF NEW.organization IS NULL THEN
  INSERT INTO overline.organizations(slug,name,created) VALUES (NEW.slug,NEW.name,NEW.created);
  NEW.organization := NEW.slug;
 END IF;
 RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION overline.workspace_organization() FROM PUBLIC;
CREATE TRIGGER workspace_organization BEFORE INSERT ON overline.workspaces
 FOR EACH ROW EXECUTE FUNCTION overline.workspace_organization();

-- A personal organization lives as long as its last project. This keeps a
-- reused workspace slug from inheriting a deleted workspace's members.
CREATE FUNCTION overline.retire_empty_organization() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 DELETE FROM overline.organizations o WHERE o.slug=OLD.organization
  AND NOT EXISTS (SELECT 1 FROM overline.workspaces w WHERE w.organization=o.slug);
 RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION overline.retire_empty_organization() FROM PUBLIC;
CREATE TRIGGER retire_empty_organization AFTER DELETE ON overline.workspaces
 FOR EACH ROW EXECUTE FUNCTION overline.retire_empty_organization();

-- Project access requires organization membership, so an invitation cannot
-- reach a project before it is accepted. The first person to join an
-- organization with no members (sign-up, or claiming an unlinked workspace
-- by its key) becomes its owner. The row lock serializes concurrent claims.
CREATE FUNCTION overline.project_member_in_organization() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
DECLARE org text;
BEGIN
 SELECT o.slug INTO STRICT org FROM overline.workspaces w
  JOIN overline.organizations o ON o.slug=w.organization WHERE w.slug=NEW.workspace FOR UPDATE OF o;
 IF EXISTS (SELECT 1 FROM overline.organization_members WHERE organization=org AND user_id=NEW.user_id) THEN
  RETURN NEW;
 END IF;
 IF EXISTS (SELECT 1 FROM overline.organization_members WHERE organization=org) THEN
  RAISE EXCEPTION 'project member must belong to organization %', org USING ERRCODE='23514';
 END IF;
 INSERT INTO overline.organization_members(organization,user_id,role,joined) VALUES (org,NEW.user_id,'owner',NEW.joined);
 RETURN NEW;
END
$$;
REVOKE ALL ON FUNCTION overline.project_member_in_organization() FROM PUBLIC;
CREATE TRIGGER project_member_in_organization BEFORE INSERT ON overline.app_members
 FOR EACH ROW EXECUTE FUNCTION overline.project_member_in_organization();

-- An organization with members always keeps an owner. Deleting the user or
-- the organization itself still cascades. The organization row lock
-- serializes two owners demoting or removing each other.
CREATE FUNCTION overline.keep_organization_owner() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 IF OLD.role<>'owner' OR (TG_OP='UPDATE' AND NEW.role='owner') THEN
  RETURN CASE WHEN TG_OP='DELETE' THEN OLD ELSE NEW END;
 END IF;
 PERFORM 1 FROM overline.organizations WHERE slug=OLD.organization FOR UPDATE;
 IF FOUND AND EXISTS (SELECT 1 FROM overline.app_users WHERE id=OLD.user_id)
  AND NOT EXISTS (SELECT 1 FROM overline.organization_members
   WHERE organization=OLD.organization AND role='owner' AND user_id<>OLD.user_id) THEN
  RAISE EXCEPTION 'organization % must keep an owner', OLD.organization USING ERRCODE='23514';
 END IF;
 RETURN CASE WHEN TG_OP='DELETE' THEN OLD ELSE NEW END;
END
$$;
REVOKE ALL ON FUNCTION overline.keep_organization_owner() FROM PUBLIC;
CREATE TRIGGER keep_organization_owner BEFORE UPDATE OF role OR DELETE ON overline.organization_members
 FOR EACH ROW EXECUTE FUNCTION overline.keep_organization_owner();

GRANT SELECT,INSERT,DELETE ON overline.organizations,overline.organization_members TO overline_runtime;
GRANT UPDATE(name) ON overline.organizations TO overline_runtime;
GRANT UPDATE(role) ON overline.organization_members TO overline_runtime;
