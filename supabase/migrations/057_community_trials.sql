-- Preserve the previous state values for an API rollback. Review phase and
-- the original measurement window are separate from pairing and hosting.
ALTER TABLE overline.community_contributors
  ADD COLUMN review_state text NOT NULL DEFAULT 'legacy'
    CHECK (review_state IN ('legacy','trial','retest','approved')),
  ADD COLUMN trial_started bigint NOT NULL DEFAULT 0 CHECK (trial_started >= 0),
  ADD COLUMN trial_attempts integer NOT NULL DEFAULT 0 CHECK (trial_attempts BETWEEN 0 AND 288),
  ADD COLUMN trial_reserved_kib integer CHECK (trial_reserved_kib BETWEEN 0 AND 131072);
