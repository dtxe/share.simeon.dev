-- Keep only IDs for recovering writes, never receipts, credentials or snapshots.
CREATE TABLE agent_requests (
    binding text NOT NULL,
    operation text NOT NULL,
    request_id uuid NOT NULL,
    body_hash bytea NOT NULL,
    result_ids jsonb NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours'),
    PRIMARY KEY (binding, operation, request_id)
);
CREATE INDEX agent_requests_expiry ON agent_requests(expires_at);
