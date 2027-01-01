-- Workspace history also records projects created or renamed and the
-- workspace's own new name. The target is the project or organization slug,
-- so the history never joins a person for these entries.
ALTER TABLE overline.organization_audit DROP CONSTRAINT organization_audit_action_check;
ALTER TABLE overline.organization_audit ADD CONSTRAINT organization_audit_action_check
  CHECK (action IN ('invite','resend','revoke','accept','remove','leave','role','projects','project','rename'));
