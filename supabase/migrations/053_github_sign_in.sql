-- GitHub sign-in links one GitHub user ID to one account. No GitHub token is
-- stored; the ID is read once per sign-in. Administration still needs a passkey.
ALTER TABLE overline.app_sessions DROP CONSTRAINT app_sessions_method_check,
  ADD CONSTRAINT app_sessions_method_check CHECK (method IN ('passkey','email','github'));

-- A GitHub round trip keeps its state and PKCE verifier in a challenge; a new
-- identity waits in a second one while the person picks a name and username.
ALTER TABLE overline.app_challenges DROP CONSTRAINT app_challenges_kind_check,
  ADD CONSTRAINT app_challenges_kind_check CHECK (kind IN ('register','login','backup_proof','backup_create','github','github_signup'));

CREATE TABLE overline.app_github_accounts (
  user_id text PRIMARY KEY REFERENCES overline.app_users(id) ON DELETE CASCADE,
  github_id bigint NOT NULL UNIQUE CHECK (github_id>0),
  login text NOT NULL CHECK (login ~ '^[A-Za-z0-9-]{1,39}$'),
  linked bigint NOT NULL,
  signed_in bigint
);

REVOKE ALL ON overline.app_github_accounts FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.app_github_accounts TO overline_runtime;
