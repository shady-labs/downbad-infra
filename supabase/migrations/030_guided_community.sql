-- No invite, consent or device is created by applying this migration.
-- Existing v1 pre-bound invitations retain their original policy.
ALTER TABLE overline.community_host
  ADD COLUMN guided boolean NOT NULL DEFAULT false,
  ADD COLUMN revision uuid NOT NULL DEFAULT gen_random_uuid(),
  ADD COLUMN locator text NOT NULL DEFAULT '',
  ADD COLUMN pair_until bigint NOT NULL DEFAULT 0,
  ADD COLUMN held_from text NOT NULL DEFAULT '' CHECK (held_from IN ('','paused','active')),
  ADD COLUMN reserved_kib integer NOT NULL DEFAULT 0 CHECK (reserved_kib BETWEEN 0 AND 131072),
  ADD COLUMN limit_mib integer NOT NULL DEFAULT 0 CHECK (limit_mib BETWEEN 0 AND 128);
