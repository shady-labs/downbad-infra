-- Record only verified RP scope. Historical credentials stay unclassified until use.
ALTER TABLE overline.app_passkeys
  ADD COLUMN rp_scope text CHECK (rp_scope IN ('native', 'legacy')),
  ADD COLUMN last_sign_in bigint;

INSERT INTO overline.runtime(key, value)
VALUES ('passkey_tracking_since', (extract(epoch FROM clock_timestamp()) * 1000)::bigint);
