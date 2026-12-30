-- The existing key remains the revocable connection across token rotations.
-- NULL preserves the single expiry of manual keys and device grants.
ALTER TABLE overline.developer_keys ADD COLUMN oauth_access_expires bigint
 CHECK (oauth_access_expires IS NULL OR (client='mcp' AND oauth_access_expires <= expires));

-- Record decisions separately so even a denial or membership change burns
-- the signed consent form. No code, verifier or bearer plaintext is stored.
CREATE TABLE overline.oauth_decisions (
 nonce_hash text PRIMARY KEY,
 expires bigint NOT NULL
);
CREATE INDEX oauth_decisions_expiry ON overline.oauth_decisions(expires);

-- Codes and refresh tokens are consumed once. Keep spent hashes through
-- family expiry so replay can revoke the current access and refresh tokens.
CREATE TABLE overline.oauth_tickets (
 token_hash text PRIMARY KEY,
 workspace text NOT NULL,
 key_id text NOT NULL,
 client_id text NOT NULL,
 resource text NOT NULL,
 redirect_uri text NOT NULL,
 challenge text,
 generation int NOT NULL CHECK (generation BETWEEN 0 AND 2048),
 spent boolean NOT NULL DEFAULT false,
 expires bigint NOT NULL,
 FOREIGN KEY (workspace,key_id) REFERENCES overline.developer_keys(workspace,id) ON DELETE CASCADE,
 CHECK ((generation=0)=(challenge IS NOT NULL))
);
CREATE INDEX oauth_tickets_expiry ON overline.oauth_tickets(expires);
CREATE UNIQUE INDEX oauth_family_order ON overline.oauth_tickets(workspace,key_id,generation);

REVOKE ALL ON overline.oauth_decisions,overline.oauth_tickets FROM PUBLIC;
GRANT SELECT,INSERT,DELETE ON overline.oauth_decisions,overline.oauth_tickets TO overline_runtime;
GRANT UPDATE(spent) ON overline.oauth_tickets TO overline_runtime;
