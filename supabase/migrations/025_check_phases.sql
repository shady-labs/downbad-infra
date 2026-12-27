-- Per-phase HTTP check timings. Historical rows stay NULL: never backfill or
-- infer phases from total duration. DNS, connect and TLS are phase durations;
-- first_byte_ms is cumulative from the start of the check.
ALTER TABLE overline.checks
  ADD COLUMN dns_ms integer CHECK (dns_ms >= 0),
  ADD COLUMN connect_ms integer CHECK (connect_ms >= 0),
  ADD COLUMN tls_ms integer CHECK (tls_ms >= 0),
  ADD COLUMN first_byte_ms integer CHECK (first_byte_ms >= 0);
