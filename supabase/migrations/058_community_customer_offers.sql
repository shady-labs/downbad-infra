-- Account-bound offer locators are separate from the dispatch grant and enrollment.
ALTER TABLE overline.community_host ADD COLUMN offer_user_id text
  REFERENCES overline.app_users(id) ON DELETE SET NULL;
-- A retained pointer makes account binding fail closed even if its owner or
-- offer is later removed. Legacy device-authorized grants keep this null.
ALTER TABLE overline.community_customer_consent ADD COLUMN account_offer_id uuid;

CREATE FUNCTION overline.reset_community_offer_owner() RETURNS trigger LANGUAGE plpgsql
  SECURITY INVOKER SET search_path=pg_catalog AS $$
BEGIN
  NEW.offer_user_id := NULL;
  RETURN NEW;
END
$$;
CREATE TRIGGER reset_community_offer_owner BEFORE UPDATE OF device ON overline.community_host
  FOR EACH ROW WHEN (OLD.device IS DISTINCT FROM NEW.device) EXECUTE FUNCTION overline.reset_community_offer_owner();
REVOKE ALL ON FUNCTION overline.reset_community_offer_owner() FROM PUBLIC,overline_runtime;

CREATE TABLE overline.community_customer_offers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  probe text NOT NULL,
  device text NOT NULL,
  user_id text NOT NULL REFERENCES overline.app_users(id) ON DELETE CASCADE,
  project_revision uuid NOT NULL,
  endpoint text NOT NULL CHECK (length(endpoint)<=300),
  max_checks_per_hour integer NOT NULL CHECK (max_checks_per_hour>0),
  state text NOT NULL CHECK (state IN ('pending','accepted','declined','withdrawn','superseded')),
  created bigint NOT NULL,
  expires bigint NOT NULL CHECK (expires>0),
  accepted_at bigint,
  decided_at bigint,
  pilot_consent_revision uuid,
  delivery_id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  delivery_state text NOT NULL CHECK (delivery_state IN ('queued','accepted','failed','cancelled')),
  address text CHECK (length(address)<=254),
  queued_at bigint NOT NULL,
  due bigint NOT NULL,
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
  lease text,
  lease_until bigint,
  CHECK ((delivery_state='queued')=(address IS NOT NULL)),
  CHECK (pilot_consent_revision IS NULL OR probe='pilot')
);
CREATE INDEX community_customer_offer_history ON overline.community_customer_offers(probe,created DESC);
CREATE INDEX community_customer_offer_expiry ON overline.community_customer_offers(expires);
CREATE INDEX community_customer_offer_mail ON overline.community_customer_offers(due) WHERE delivery_state='queued';
REVOKE ALL ON overline.community_customer_offers FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.community_customer_offers TO overline_runtime;
