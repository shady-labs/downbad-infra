-- Optional typed settings. Untyped historical events are still valid evidence
-- for findings, but cannot establish that a configuration matches a baseline.
ALTER TABLE overline.security_observations ADD COLUMN setting text;
ALTER TABLE overline.security_observations ADD CONSTRAINT security_observations_setting
  CHECK (setting IS NULL OR (outcome <> 'gap' AND setting IN (
    'exposure.private','exposure.internal','exposure.public',
    'authentication.none','authentication.password','authentication.mfa','authentication.passkey',
    'permissions.read','permissions.write','permissions.admin',
    'encryption.none','encryption.transport','encryption.at-rest','encryption.both',
    'updates.manual','updates.automatic','updates.disabled',
    'isolation.shared','isolation.dedicated',
    'environment-boundaries.separate','environment-boundaries.connected'
  ))) NOT VALID;

-- Asset IDs are immutable within an environment. Store approvals by reference
-- so the original observation remains the only copy of the approved values.
CREATE TABLE overline.security_baselines (
  workspace text NOT NULL,
  asset_id text NOT NULL,
  environment text NOT NULL,
  rule text NOT NULL,
  category text NOT NULL CHECK (category IN (
    'exposure','authentication','encryption','permissions','updates','isolation','environment-boundaries'
  )),
  revision bigint NOT NULL CHECK (revision > 0),
  observation_id text NOT NULL,
  accepted_by text NOT NULL,
  accepted_at bigint NOT NULL,
  PRIMARY KEY (workspace,asset_id,environment,rule,revision),
  UNIQUE (workspace,observation_id),
  FOREIGN KEY (workspace,asset_id) REFERENCES overline.security_assets(workspace,id) ON DELETE CASCADE,
  FOREIGN KEY (workspace,observation_id) REFERENCES overline.security_observations(workspace,id) ON DELETE CASCADE
);
REVOKE ALL ON overline.security_baselines FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT ON overline.security_baselines TO overline_runtime;
