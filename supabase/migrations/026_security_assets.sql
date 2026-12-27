-- One current inventory snapshot per source identity. No scan payloads.
CREATE TABLE overline.security_assets (
  workspace text NOT NULL REFERENCES overline.workspaces(slug) ON DELETE CASCADE,
  id text NOT NULL,
  environment text NOT NULL,
  source text NOT NULL,
  source_id text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('domain','service','host','identity')),
  name text NOT NULL,
  owner text NOT NULL,
  last_observed_at bigint CHECK (last_observed_at > 0),
  checks jsonb NOT NULL CHECK (jsonb_typeof(checks) = 'array' AND jsonb_array_length(checks) <= 32),
  PRIMARY KEY (workspace,id),
  UNIQUE (workspace,environment,source,source_id)
);
REVOKE ALL ON overline.security_assets FROM PUBLIC, overline_runtime;
GRANT SELECT,INSERT,UPDATE ON overline.security_assets TO overline_runtime;
