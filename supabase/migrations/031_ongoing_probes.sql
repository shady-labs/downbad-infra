-- Preserve existing devices, consent and deadlines. The maximum representable
-- Unix second in year 9999 is reserved for guided, explicitly ongoing hosting.
-- Old API releases reject its distinct policy and cannot approve it as a trial.
ALTER TABLE overline.community_host
    ADD COLUMN promotion_pending boolean NOT NULL DEFAULT false,
    ADD COLUMN ongoing_at bigint NOT NULL DEFAULT 0,
    ADD COLUMN revoked_at bigint NOT NULL DEFAULT 0,
    ADD CONSTRAINT community_consent_kind CHECK (
        (stop_at = 253402300799 AND guided AND NOT promotion_pending AND
            ((policy = '' AND ongoing_at = 0 AND state IN ('invited','revoked'))
             OR (policy = 'delhi-ongoing-1' AND ongoing_at > 0)))
        OR (stop_at <> 253402300799 AND policy <> 'delhi-ongoing-1' AND ongoing_at = 0)
    );

-- Keep DELETE unavailable to the runtime. Only old observations may be
-- removed individually. Host deletion still cascades to all its observations.
CREATE FUNCTION overline.expire_community_jobs() RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    DELETE FROM overline.community_jobs
    WHERE issued <= floor(extract(epoch FROM statement_timestamp()))::bigint - 172800;
$$;
REVOKE ALL ON FUNCTION overline.expire_community_jobs() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION overline.expire_community_jobs() TO overline_runtime;
