-- A stop link is scoped to one verified subscription. It cannot verify an address.
ALTER TABLE overline.email_recipients
  ADD COLUMN stop_hash text,
  ADD COLUMN stopped_at bigint,
  ADD CONSTRAINT stopped_recipient_inactive CHECK (
    stopped_at IS NULL OR (NOT verified AND token_hash IS NULL AND expires IS NULL AND stop_hash IS NULL)
  );
CREATE UNIQUE INDEX email_recipient_stop ON overline.email_recipients(stop_hash) WHERE stop_hash IS NOT NULL;
