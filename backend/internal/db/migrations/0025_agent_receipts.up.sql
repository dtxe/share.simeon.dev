-- Keep the reserved object path through revocation, account merges and target
-- deletion. Cleanup must still be able to find abandoned or partial writes.
CREATE TABLE agent_receipt_uploads (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id UUID NOT NULL,
    token_id UUID,
    tab_id UUID,
    binding TEXT NOT NULL,
    bill_id UUID NOT NULL,
    new_bill BOOLEAN NOT NULL,
    ticket_hash BYTEA UNIQUE CHECK (octet_length(ticket_hash) = 32),
    state TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting','receiving','ready','attached','failed','expired')),
    error_code TEXT NOT NULL DEFAULT '',
    path TEXT UNIQUE,
    photo_digest BYTEA CHECK (octet_length(photo_digest) = 32),
    size_bytes INTEGER CHECK (size_bytes BETWEEN 1 AND 20971520),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT now() + interval '10 minutes',
    write_until TIMESTAMPTZ,
    CHECK (token_id IS NOT NULL OR tab_id IS NOT NULL),
    CHECK ((state = 'waiting') = (ticket_hash IS NOT NULL)),
    CHECK (state NOT IN ('receiving','ready') OR path IS NOT NULL),
    CHECK (state <> 'ready' OR (photo_digest IS NOT NULL AND size_bytes IS NOT NULL))
);
CREATE INDEX agent_upload_pending ON agent_receipt_uploads(owner_id, expires_at)
    WHERE state IN ('waiting','receiving','ready');
CREATE INDEX agent_upload_retention ON agent_receipt_uploads(created_at);

CREATE TABLE agent_receipt_scans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id UUID NOT NULL,
    token_id UUID,
    tab_id UUID,
    binding TEXT NOT NULL,
    bill_id UUID NOT NULL REFERENCES bill_sessions(id) ON DELETE CASCADE,
    bill_revision BIGINT NOT NULL,
    upload_id UUID REFERENCES agent_receipt_uploads(id) ON DELETE SET NULL,
    state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','running','succeeded','failed','conflicted','expired','manual_review')),
    error_code TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_until TIMESTAMPTZ,
    extracted_total BIGINT,
    saved_total BIGINT,
    CHECK (token_id IS NOT NULL OR tab_id IS NOT NULL)
);
CREATE UNIQUE INDEX agent_scan_active ON agent_receipt_scans(bill_id) WHERE state IN ('queued','running');
CREATE INDEX agent_scan_retention ON agent_receipt_scans(created_at);
CREATE INDEX agent_scan_upload ON agent_receipt_scans(upload_id);
