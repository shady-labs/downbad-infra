-- One verified sign-in email per account and the one-time links that prove it.
-- Sessions record how they started so administrator access stays passkey-only.
ALTER TABLE overline.app_sessions ADD COLUMN method text NOT NULL DEFAULT 'passkey'
  CHECK (method IN ('passkey','email'));

CREATE TABLE overline.app_emails (
  user_id text PRIMARY KEY REFERENCES overline.app_users(id) ON DELETE CASCADE,
  email text NOT NULL UNIQUE CHECK (email=lower(email) AND length(email) BETWEEN 3 AND 254),
  verified bigint NOT NULL,
  signed_in bigint
);

-- The worker derives the emailed proof and stores only its digest. A link is
-- deleted when used; expired rows are swept by the next request.
CREATE TABLE overline.email_sign_in_links (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  purpose text NOT NULL CHECK (purpose IN ('sign-in','sign-up','add-email')),
  email text NOT NULL CHECK (email=lower(email) AND length(email) BETWEEN 3 AND 254),
  user_id text REFERENCES overline.app_users(id) ON DELETE CASCADE,
  client_hash text NOT NULL,
  created bigint NOT NULL,
  expires bigint NOT NULL,
  token_hash text UNIQUE,
  delivery_state text NOT NULL DEFAULT 'queued' CHECK (delivery_state IN ('queued','accepted','failed')),
  delivery_due bigint NOT NULL,
  attempts int NOT NULL DEFAULT 0,
  lease text,
  lease_until bigint,
  CHECK ((purpose='sign-up') = (user_id IS NULL))
);
CREATE INDEX email_sign_in_links_address ON overline.email_sign_in_links(email,created DESC);
CREATE INDEX email_sign_in_links_client ON overline.email_sign_in_links(client_hash,created DESC);
CREATE INDEX email_sign_in_links_due ON overline.email_sign_in_links(delivery_due) WHERE delivery_state='queued';

REVOKE ALL ON overline.app_emails,overline.email_sign_in_links FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.app_emails,overline.email_sign_in_links TO overline_runtime;
