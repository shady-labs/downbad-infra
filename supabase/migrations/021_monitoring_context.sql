-- Account-facing IDs are independent of WebAuthn credential identifiers.
ALTER TABLE overline.app_passkeys
  ADD COLUMN display_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  ADD COLUMN label text NOT NULL DEFAULT '' CHECK (char_length(label)<=48),
  ADD COLUMN last_used bigint;

-- Write-only change history. No endpoint, host name, or enrollment data.
CREATE TABLE overline.link_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  workspace text NOT NULL REFERENCES overline.workspaces(slug) ON DELETE CASCADE,
  server text NOT NULL,
  monitor text NOT NULL,
  outcome text NOT NULL CHECK (outcome IN ('link','unlink','create','reuse')),
  created timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX link_events_history ON overline.link_events(workspace,created DESC);
REVOKE ALL ON overline.link_events FROM PUBLIC, overline_runtime;
GRANT INSERT ON overline.link_events TO overline_runtime;
