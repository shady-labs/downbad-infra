-- Losing access to a project revokes the person's API keys and assistant
-- grants there instead of deleting them. The project's assistant activity,
-- plans and key audit refer to those keys, so they stay. A key now belongs to
-- its issuer's account and the project; deleting either still deletes it.
DO $$
DECLARE fk text;
BEGIN
 SELECT conname INTO STRICT fk FROM pg_constraint
 WHERE conrelid='overline.developer_keys'::regclass AND contype='f' AND confrelid='overline.app_members'::regclass;
 EXECUTE format('ALTER TABLE overline.developer_keys DROP CONSTRAINT %I', fk);
END
$$;
ALTER TABLE overline.developer_keys
 ADD CONSTRAINT developer_keys_issuer FOREIGN KEY (issuer) REFERENCES overline.app_users(id) ON DELETE CASCADE,
 ADD CONSTRAINT developer_keys_project FOREIGN KEY (workspace) REFERENCES overline.workspaces(slug) ON DELETE CASCADE;
CREATE INDEX developer_key_issuer ON overline.developer_keys(issuer,workspace);

CREATE FUNCTION overline.revoke_departed_keys() RETURNS trigger
 LANGUAGE plpgsql SET search_path=pg_catalog AS $$
BEGIN
 UPDATE overline.developer_keys SET revoked=(extract(epoch from clock_timestamp())*1000)::bigint
 WHERE workspace=OLD.workspace AND issuer=OLD.user_id AND revoked IS NULL;
 RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION overline.revoke_departed_keys() FROM PUBLIC;
CREATE TRIGGER revoke_departed_keys AFTER DELETE ON overline.app_members
 FOR EACH ROW EXECUTE FUNCTION overline.revoke_departed_keys();

-- Invitations change only their lifecycle and delivery columns; who sent them,
-- to whom and for what stay as written.
REVOKE UPDATE ON overline.organization_invitations FROM overline_runtime;
GRANT UPDATE(state,link_hash,email_hash,sent,expires,accepted_by,decided,delivery,delivery_state,delivery_due,attempts,lease,lease_until)
 ON overline.organization_invitations TO overline_runtime;
