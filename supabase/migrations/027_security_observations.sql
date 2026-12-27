-- Dedicated writers are bound to a workspace inventory identity.
ALTER TABLE overline.developer_keys
  ADD COLUMN observation_asset_id text,
  ADD FOREIGN KEY (workspace,observation_asset_id)
    REFERENCES overline.security_assets(workspace,id) ON DELETE CASCADE,
  ADD CHECK (
    (observation_asset_id IS NULL AND NOT ('observations:write' = ANY(scopes))) OR
    (observation_asset_id IS NOT NULL AND client='key' AND scopes=ARRAY['observations:write'])
  );

-- Retain the issuing key ID after membership removal, never a bearer or payload.
CREATE TABLE overline.security_observations (
  workspace text NOT NULL,
  id text NOT NULL,
  asset_id text NOT NULL,
  writer_id text NOT NULL,
  version integer NOT NULL CHECK (version=1),
  event_id text NOT NULL,
  rule text NOT NULL,
  rule_version text NOT NULL,
  observed_at bigint NOT NULL CHECK (observed_at>0),
  received_at bigint NOT NULL CHECK (received_at>=observed_at),
  outcome text NOT NULL CHECK (outcome IN ('pass','fail','gap')),
  gap_reason text,
  evidence_ref uuid,
  expires_at bigint,
  CHECK (CASE WHEN outcome='gap' THEN
    gap_reason IS NOT NULL AND gap_reason IN ('disconnected','timeout','unavailable')
    AND evidence_ref IS NULL AND expires_at IS NULL
  ELSE
    gap_reason IS NULL AND evidence_ref IS NOT NULL AND expires_at IS NOT NULL AND expires_at>observed_at
  END),
  PRIMARY KEY (workspace,id),
  UNIQUE (workspace,asset_id,event_id),
  FOREIGN KEY (workspace,asset_id) REFERENCES overline.security_assets(workspace,id) ON DELETE CASCADE
);
CREATE INDEX security_observation_history ON overline.security_observations
  (workspace,asset_id,observed_at DESC,(outcome='gap') DESC,outcome,event_id DESC);
CREATE INDEX security_observation_latest ON overline.security_observations
  (workspace,asset_id,rule,observed_at DESC,(outcome='gap') DESC,outcome,event_id DESC);
REVOKE ALL ON overline.security_observations FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT ON overline.security_observations TO overline_runtime;
