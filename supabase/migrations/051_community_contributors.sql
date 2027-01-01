-- Public applications use a separate queue and first-party measurement store.
CREATE TABLE overline.community_contributor_gate (
  slot boolean PRIMARY KEY CHECK (slot),
  next_at bigint NOT NULL DEFAULT 0
);
INSERT INTO overline.community_contributor_gate(slot) VALUES(true);

CREATE TABLE overline.community_contributors (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id text NOT NULL UNIQUE REFERENCES overline.app_users(id) ON DELETE CASCADE,
  device text UNIQUE,
  locator_hash bytea UNIQUE,
  state text NOT NULL CHECK (state IN ('connecting','pending','running','paused')),
  created bigint NOT NULL,
  pair_until bigint NOT NULL,
  trial_ends bigint NOT NULL,
  want_ongoing boolean NOT NULL DEFAULT false,
  ongoing boolean NOT NULL DEFAULT false CHECK (NOT ongoing OR want_ongoing),
  next_at bigint NOT NULL DEFAULT 0,
  last_poll bigint NOT NULL DEFAULT 0,
  CHECK ((state='connecting' AND device IS NULL AND locator_hash IS NOT NULL) OR
    (state<>'connecting' AND device IS NOT NULL AND locator_hash IS NULL))
);

CREATE TABLE overline.community_contributor_jobs (
  id text PRIMARY KEY,
  contributor uuid NOT NULL REFERENCES overline.community_contributors(id) ON DELETE CASCADE,
  issued bigint NOT NULL,
  measured bigint,
  status int CHECK (status BETWEEN 0 AND 599),
  duration_ms int CHECK (duration_ms BETWEEN 0 AND 8500),
  category text
);
CREATE INDEX community_contributor_activity ON overline.community_contributor_jobs(contributor,issued DESC);
REVOKE ALL ON overline.community_contributor_gate,overline.community_contributors,
  overline.community_contributor_jobs FROM PUBLIC,overline_runtime;
GRANT SELECT,UPDATE ON overline.community_contributor_gate TO overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.community_contributors,
  overline.community_contributor_jobs TO overline_runtime;
