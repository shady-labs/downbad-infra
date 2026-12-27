-- One case per inventory identity and check. Keep the failing observation
-- even after recovery. Evidence and source data stay in the original ledger.
CREATE TABLE overline.security_findings (
  workspace text NOT NULL,
  id text NOT NULL DEFAULT gen_random_uuid()::text,
  asset_id text NOT NULL,
  rule text NOT NULL,
  severity text GENERATED ALWAYS AS (CASE
    WHEN rule IN ('tls','tls-expiry','certificate-expiry','certificate_expiry') THEN 'high'
    ELSE 'medium' END) STORED,
  guidance text GENERATED ALWAYS AS (CASE
    WHEN rule IN ('tls','tls-expiry','certificate-expiry','certificate_expiry')
      THEN 'Check the certificate chain and expiry, renew or replace the certificate as needed, then rerun the check.'
    ELSE 'Review the failed rule and its evidence with the asset owner, correct the cause, then rerun the check.' END) STORED,
  first_seen bigint NOT NULL,
  last_seen bigint NOT NULL CHECK (last_seen >= first_seen),
  failure_id text NOT NULL,
  owner text NOT NULL,
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','acknowledged','excepted','resolved')),
  exception_reason text,
  exception_until bigint,
  reopened_at bigint,
  verified_at bigint,
  verification_id text,
  revision bigint NOT NULL DEFAULT 1,
  PRIMARY KEY (workspace,id),
  UNIQUE (workspace,asset_id,rule),
  FOREIGN KEY (workspace,asset_id) REFERENCES overline.security_assets(workspace,id) ON DELETE CASCADE,
  FOREIGN KEY (workspace,failure_id) REFERENCES overline.security_observations(workspace,id) ON DELETE CASCADE,
  FOREIGN KEY (workspace,verification_id) REFERENCES overline.security_observations(workspace,id) ON DELETE CASCADE,
  CHECK ((status='resolved') = (verified_at IS NOT NULL) AND (verified_at IS NULL) = (verification_id IS NULL)),
  CHECK ((status='excepted') = (exception_until IS NOT NULL) AND (exception_until IS NULL) = (exception_reason IS NULL))
);
CREATE INDEX security_finding_inbox ON overline.security_findings(workspace,last_seen DESC,id);

CREATE TABLE overline.security_finding_history (
  workspace text NOT NULL,
  finding_id text NOT NULL,
  revision bigint NOT NULL,
  action text NOT NULL CHECK (action IN ('opened','reopened','resolved','acknowledged','assigned','excepted')),
  actor text NOT NULL,
  created bigint NOT NULL,
  owner text NOT NULL,
  reason text,
  exception_until bigint,
  observation_id text,
  PRIMARY KEY (workspace,finding_id,revision),
  FOREIGN KEY (workspace,finding_id) REFERENCES overline.security_findings(workspace,id) ON DELETE CASCADE
);
REVOKE ALL ON overline.security_findings,overline.security_finding_history FROM PUBLIC,overline_runtime;
GRANT SELECT,INSERT,UPDATE ON overline.security_findings TO overline_runtime;
GRANT SELECT,INSERT ON overline.security_finding_history TO overline_runtime;

-- The existing writer locks its inventory row. Project only real inserts in
-- the same transaction, including writes from a previous API during rollout.
CREATE FUNCTION overline.track_security_finding() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog AS $project$
DECLARE
  f overline.security_findings%ROWTYPE;
  transition text;
  stamp bigint := floor(extract(epoch FROM clock_timestamp())*1000)::bigint;
BEGIN
  SELECT * INTO f FROM overline.security_findings
    WHERE workspace=NEW.workspace AND asset_id=NEW.asset_id AND rule=NEW.rule FOR UPDATE;

  IF NEW.outcome='gap' THEN
    -- A gap wins a source-time tie even if it was delivered after a pass.
    IF f.verified_at IS DISTINCT FROM NEW.observed_at THEN RETURN NEW; END IF;
    UPDATE overline.security_findings SET status='open',verified_at=NULL,verification_id=NULL,revision=revision+1
      WHERE workspace=NEW.workspace AND id=f.id RETURNING * INTO f;
    transition := 'reopened';
  ELSIF NEW.outcome='fail' THEN
    IF f.id IS NULL THEN
      INSERT INTO overline.security_findings(workspace,asset_id,rule,first_seen,last_seen,failure_id,owner)
        SELECT NEW.workspace,NEW.asset_id,NEW.rule,NEW.observed_at,NEW.observed_at,NEW.id,a.owner
        FROM overline.security_assets a WHERE a.workspace=NEW.workspace AND a.id=NEW.asset_id
        RETURNING * INTO f;
      transition := 'opened';
    ELSE
      IF f.status='resolved' AND NEW.observed_at >= f.verified_at THEN
        transition := 'reopened';
        f.status := 'open';
        f.verified_at := NULL;
        f.verification_id := NULL;
        f.revision := f.revision+1;
      END IF;
      UPDATE overline.security_findings SET
        first_seen=least(first_seen,NEW.observed_at),last_seen=greatest(last_seen,NEW.observed_at),
        failure_id=CASE WHEN NEW.observed_at>last_seen THEN NEW.id ELSE failure_id END,
        status=f.status,verified_at=f.verified_at,verification_id=f.verification_id,revision=f.revision
        WHERE workspace=NEW.workspace AND id=f.id;
    END IF;
  ELSIF f.id IS NOT NULL
      AND NEW.observed_at>greatest(f.last_seen,f.reopened_at,f.verified_at)
      AND NEW.expires_at>greatest(stamp,NEW.received_at)
      AND NOT EXISTS (SELECT FROM overline.security_observations o
        WHERE o.workspace=NEW.workspace AND o.asset_id=NEW.asset_id AND o.rule=NEW.rule
          AND o.observed_at>=NEW.observed_at
          AND (o.observed_at>NEW.observed_at OR (o.observed_at=NEW.observed_at AND o.outcome='gap')))
      AND EXISTS (SELECT FROM overline.security_assets a, jsonb_array_elements(a.checks) c
        WHERE a.workspace=NEW.workspace AND a.id=NEW.asset_id AND c->>'name'=NEW.rule
          AND (c->>'enabled')::boolean AND (c->>'supported')::boolean
          AND NEW.observed_at+(c->>'freshForSeconds')::bigint*1000>greatest(stamp,NEW.received_at))
  THEN
    -- Advance the verification time on subsequent fresh passes without
    -- adding duplicate resolutions. Older failures cannot reopen the case.
    IF f.status='resolved' THEN
      UPDATE overline.security_findings SET verified_at=NEW.observed_at,verification_id=NEW.id
        WHERE workspace=NEW.workspace AND id=f.id;
      RETURN NEW;
    END IF;
    UPDATE overline.security_findings SET status='resolved',verified_at=NEW.observed_at,
      verification_id=NEW.id,exception_reason=NULL,exception_until=NULL,revision=revision+1
      WHERE workspace=NEW.workspace AND id=f.id RETURNING * INTO f;
    transition := 'resolved';
  END IF;
  IF transition IS NOT NULL THEN
    INSERT INTO overline.security_finding_history(workspace,finding_id,revision,action,actor,created,owner,observation_id)
      VALUES (NEW.workspace,f.id,f.revision,transition,'source:'||NEW.writer_id,stamp,f.owner,NEW.id);
  END IF;
  RETURN NEW;
END;
$project$;
REVOKE ALL ON FUNCTION overline.track_security_finding() FROM PUBLIC,overline_runtime;
CREATE TRIGGER track_security_finding AFTER INSERT ON overline.security_observations
  FOR EACH ROW EXECUTE FUNCTION overline.track_security_finding();

-- Import existing failures conservatively. A historical pass cannot attest to
-- the configuration and source authorization in force when it was received.
INSERT INTO overline.security_findings(workspace,asset_id,rule,first_seen,last_seen,failure_id,owner)
  SELECT DISTINCT ON (o.workspace,o.asset_id,o.rule) o.workspace,o.asset_id,o.rule,
    min(o.observed_at) OVER (PARTITION BY o.workspace,o.asset_id,o.rule),o.observed_at,o.id,a.owner
  FROM overline.security_observations o
  JOIN overline.security_assets a ON a.workspace=o.workspace AND a.id=o.asset_id
  WHERE o.outcome='fail'
  ORDER BY o.workspace,o.asset_id,o.rule,o.observed_at DESC,o.event_id DESC;
INSERT INTO overline.security_finding_history(workspace,finding_id,revision,action,actor,created,owner,observation_id)
  SELECT workspace,id,revision,'opened','migration',last_seen,owner,failure_id FROM overline.security_findings;
