ALTER TABLE bill_sessions ADD COLUMN expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '60 days');
UPDATE bill_sessions SET expires_at = draft_expires_at WHERE draft_expires_at IS NOT NULL;
ALTER TABLE bill_sessions DROP COLUMN draft_expires_at;
CREATE INDEX idx_bill_sessions_expires_at ON bill_sessions(expires_at);
