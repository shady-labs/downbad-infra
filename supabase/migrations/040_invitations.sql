-- An invitation names an organization, a role and, for members, the projects
-- they will open. It grants nothing until a signed-in person accepts it.
-- Two single-use credentials can accept it: the link shown once to the inviter
-- (link_hash) and the emailed link (email_hash), derived by the worker for the
-- current delivery. Only digests are stored. Accepting, revoking or resending
-- clears both. The row also carries its own email delivery state.
CREATE TABLE overline.organization_invitations (
  id uuid PRIMARY KEY,
  organization text NOT NULL REFERENCES overline.organizations(slug) ON DELETE CASCADE,
  email text NOT NULL CHECK (email=lower(email) AND length(email) BETWEEN 3 AND 254),
  role text NOT NULL CHECK (role IN ('admin','member')),
  projects text[] NOT NULL,
  inviter text NOT NULL REFERENCES overline.app_users(id) ON DELETE CASCADE,
  created bigint NOT NULL,
  sent bigint NOT NULL,
  expires bigint NOT NULL CHECK (expires>sent),
  state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','accepted','revoked')),
  link_hash text UNIQUE,
  email_hash text UNIQUE,
  accepted_by text REFERENCES overline.app_users(id) ON DELETE SET NULL,
  decided bigint,
  delivery uuid NOT NULL,
  delivery_state text NOT NULL CHECK (delivery_state IN ('queued','accepted','failed','cancelled','unavailable')),
  delivery_due bigint NOT NULL,
  attempts integer NOT NULL DEFAULT 0,
  lease text,
  lease_until bigint,
  CHECK (state='pending' OR (link_hash IS NULL AND email_hash IS NULL AND decided IS NOT NULL)),
  CHECK (role='admin' OR cardinality(projects)>0)
);
CREATE UNIQUE INDEX organization_invitation_pending ON overline.organization_invitations(organization,email) WHERE state='pending';
CREATE INDEX organization_invitation_history ON overline.organization_invitations(organization,created DESC);
CREATE INDEX organization_invitation_queue ON overline.organization_invitations(delivery_due) WHERE delivery_state='queued';

REVOKE ALL ON overline.organization_invitations FROM PUBLIC;
GRANT SELECT,INSERT,UPDATE ON overline.organization_invitations TO overline_runtime;
