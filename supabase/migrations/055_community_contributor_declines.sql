-- A private review notice can outlive a revoked pairing without retaining its key.
CREATE TABLE overline.community_contributor_declines (
  user_id text PRIMARY KEY REFERENCES overline.app_users(id) ON DELETE CASCADE,
  id uuid NOT NULL UNIQUE,
  expires bigint NOT NULL
);
CREATE INDEX community_contributor_decline_expiry ON overline.community_contributor_declines(expires);
REVOKE ALL ON overline.community_contributor_declines FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,DELETE ON overline.community_contributor_declines TO overline_runtime;
