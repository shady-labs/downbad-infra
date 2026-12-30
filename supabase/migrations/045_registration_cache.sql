-- Public registry dates shared only by the worker, never tenant data.
-- The provider row holds the earliest next lookup time. Domain rows hold
-- the attempt time and either an expiry, zero (gap), or NULL (in flight).
CREATE TABLE overline.registration_cache (
  cache_key text PRIMARY KEY CHECK (cache_key = 'verisign' OR cache_key ~ '^[a-f0-9]{64}$'),
  checked_at bigint NOT NULL,
  valid_until bigint
);
INSERT INTO overline.registration_cache (cache_key, checked_at) VALUES ('verisign', 0);
REVOKE ALL ON overline.registration_cache FROM PUBLIC, overline_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON overline.registration_cache TO overline_runtime;
