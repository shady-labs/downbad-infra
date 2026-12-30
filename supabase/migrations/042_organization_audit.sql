-- Who changed an organization's people, and when. Owners and admins read the
-- last 90 days in the dashboard; rows stay until an approved retention policy
-- removes them. The actor and target are user IDs, not foreign keys, so a
-- removed account keeps its history. Invitations are named by ID, never by
-- link, code or digest. The runtime role may read and append only.
CREATE TABLE overline.organization_audit (
  id uuid PRIMARY KEY,
  organization text NOT NULL REFERENCES overline.organizations(slug) ON DELETE CASCADE,
  actor text NOT NULL,
  action text NOT NULL CHECK (action IN ('invite','resend','revoke','accept','remove','leave','role','projects')),
  target text NOT NULL,
  detail text NOT NULL DEFAULT '' CHECK (length(detail)<=512),
  created bigint NOT NULL
);
CREATE INDEX organization_audit_history ON overline.organization_audit(organization,created DESC,id);

REVOKE ALL ON overline.organization_audit FROM PUBLIC;
GRANT SELECT,INSERT ON overline.organization_audit TO overline_runtime;
