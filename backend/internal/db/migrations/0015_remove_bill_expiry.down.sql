ALTER TABLE bill_sessions ADD COLUMN expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '60 days');
CREATE INDEX idx_bill_sessions_expires_at ON bill_sessions(expires_at);
