-- Embeddable system stats widgets. Each row publishes chosen readings of one
-- server under an unguessable public ID that is never derived from the server
-- ID. Removing the server or the workspace removes its widgets, so the public
-- route stops resolving. Additive only: existing tables are unchanged.
CREATE TABLE overline.server_widgets (
  id text PRIMARY KEY CHECK (id ~ '^[a-z2-7]{26}$'),
  workspace text NOT NULL REFERENCES overline.workspaces(slug) ON DELETE CASCADE,
  server text NOT NULL,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
  metrics text[] NOT NULL CHECK (cardinality(metrics) BETWEEN 1 AND 4
    AND metrics <@ ARRAY['cpu','memory','disk','network']::text[]),
  range text NOT NULL CHECK (range IN ('1h','24h','7d')),
  any_site boolean NOT NULL,
  origins text[] NOT NULL DEFAULT '{}' CHECK (cardinality(origins) <= 10),
  enabled boolean NOT NULL,
  version text NOT NULL CHECK (length(version) BETWEEN 1 AND 64),
  created bigint NOT NULL,
  updated bigint NOT NULL,
  FOREIGN KEY (workspace, server) REFERENCES overline.servers(workspace, id) ON DELETE CASCADE
);
CREATE INDEX server_widgets_workspace ON overline.server_widgets(workspace, created, id);
CREATE INDEX server_widgets_server ON overline.server_widgets(workspace, server);

REVOKE ALL ON overline.server_widgets FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON overline.server_widgets TO overline_runtime;
