-- Bounded, normalized website measurements. The observation owns authorization,
-- freshness and lifetime. No URLs, DNS answers, headers, certificates or bodies.
CREATE TABLE overline.website_observations (
  workspace text NOT NULL,
  observation_id text NOT NULL,
  facts jsonb NOT NULL CHECK (jsonb_typeof(facts) = 'object' AND octet_length(facts::text) <= 256),
  fingerprint text CHECK (fingerprint ~ '^[a-f0-9]{64}$'),
  PRIMARY KEY (workspace, observation_id),
  FOREIGN KEY (workspace, observation_id)
    REFERENCES overline.security_observations(workspace, id) ON DELETE CASCADE
);
REVOKE ALL ON overline.website_observations FROM PUBLIC, overline_runtime;
GRANT SELECT, INSERT ON overline.website_observations TO overline_runtime;
