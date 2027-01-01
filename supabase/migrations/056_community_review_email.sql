-- One transactional notification for the current Delhi offer.
CREATE TABLE overline.community_review_email (
  slot boolean PRIMARY KEY CHECK (slot) REFERENCES overline.community_customer_project(slot) ON DELETE CASCADE,
  revision uuid NOT NULL,
  id uuid NOT NULL DEFAULT gen_random_uuid(),
  address text CHECK (length(address) <= 254),
  state text NOT NULL CHECK (state IN ('queued','accepted','failed','cancelled')),
  created bigint NOT NULL,
  due bigint NOT NULL,
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  lease text,
  lease_until bigint,
  CHECK ((state='queued')=(address IS NOT NULL))
);
REVOKE ALL ON overline.community_review_email FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE,DELETE ON overline.community_review_email TO overline_runtime;
