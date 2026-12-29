-- The install belongs to GitHub. User authorizations never belong to an entire workspace.
CREATE TABLE overline.github_connections (
  workspace text NOT NULL,
  actor text NOT NULL,
  credentials bytea,
  challenge bytea,
  expires bigint NOT NULL DEFAULT 0,
  installation bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace,actor),
  FOREIGN KEY (actor,workspace) REFERENCES overline.app_members(user_id,workspace) ON DELETE CASCADE
);
CREATE TABLE overline.github_imports (
  workspace text NOT NULL,
  actor text NOT NULL,
  id uuid PRIMARY KEY,
  installation bigint NOT NULL,
  repo bigint NOT NULL,
  state text NOT NULL CHECK(state IN ('planned','opening','review','deployment','manual','failed','changed','closed','checking','ready','cancelled')),
  plan jsonb NOT NULL,
  updated bigint NOT NULL,
  due bigint,
  FOREIGN KEY (workspace,actor) REFERENCES overline.github_connections(workspace,actor) ON DELETE CASCADE
);
CREATE INDEX github_owner ON overline.github_imports(workspace,actor,updated DESC);
CREATE INDEX github_wakeup ON overline.github_imports(installation,repo) WHERE due IS NOT NULL;
CREATE INDEX github_due ON overline.github_imports(due) WHERE due IS NOT NULL;
CREATE TABLE overline.github_deliveries (delivery uuid PRIMARY KEY, digest bytea UNIQUE NOT NULL, received bigint NOT NULL);
CREATE TABLE overline.github_audit (
  workspace text NOT NULL, actor text NOT NULL, job uuid, action text NOT NULL, outcome text NOT NULL,
  requests int NOT NULL, elapsed_ms bigint NOT NULL, first_ms bigint, created bigint NOT NULL
);
CREATE INDEX github_attempts ON overline.github_audit(workspace,actor,created DESC);
REVOKE ALL ON overline.github_connections,overline.github_imports,overline.github_deliveries,overline.github_audit FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.github_connections,overline.github_imports TO overline_runtime;
GRANT SELECT,INSERT ON overline.github_deliveries,overline.github_audit TO overline_runtime;
