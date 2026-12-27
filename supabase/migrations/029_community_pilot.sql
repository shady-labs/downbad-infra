-- Independent of workspaces, managed probes and incident state. The singleton
-- keeps the global budget even when all contributor data has been erased.
CREATE TABLE overline.community_gate (
    slot boolean PRIMARY KEY CHECK(slot),
    enabled boolean NOT NULL DEFAULT false,
    next_at bigint NOT NULL DEFAULT 0,
    refused bigint NOT NULL DEFAULT 0
);
INSERT INTO overline.community_gate(slot) VALUES(true);

CREATE TABLE overline.community_host (
    slot boolean PRIMARY KEY CHECK(slot),
    device text NOT NULL UNIQUE,
    state text NOT NULL CHECK (state IN ('invited','active','paused','quarantined','revoked')),
    invite_hash bytea,
    expires bigint NOT NULL,
    stop_at bigint NOT NULL,
    session_hash bytea,
    session_id text NOT NULL DEFAULT '',
    policy text NOT NULL DEFAULT '',
    approved_at bigint NOT NULL DEFAULT 0,
    start_hour int NOT NULL DEFAULT 0,
    end_hour int NOT NULL DEFAULT 24,
    last_poll bigint NOT NULL DEFAULT 0,
    CHECK (start_hour >= 0 AND start_hour < end_hour AND end_hour <= 24)
);
CREATE TABLE overline.community_jobs (
    id text PRIMARY KEY,
    device text NOT NULL REFERENCES overline.community_host(device) ON DELETE CASCADE,
    issued bigint NOT NULL,
    cancelled boolean NOT NULL DEFAULT false,
    measured bigint,
    status integer,
    first_ms integer,
    total_ms integer,
    category text
);
CREATE INDEX community_recent ON overline.community_jobs(issued DESC);
REVOKE ALL ON overline.community_gate, overline.community_host, overline.community_jobs FROM PUBLIC, overline_runtime;
GRANT SELECT, UPDATE ON overline.community_gate TO overline_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON overline.community_host TO overline_runtime;
GRANT SELECT, INSERT, UPDATE ON overline.community_jobs TO overline_runtime;
