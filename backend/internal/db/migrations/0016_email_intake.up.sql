-- Intake IDs deliberately do not reference temporary users: email redemption
-- can merge/delete those users without deleting durable intake/outbox records.
CREATE TABLE email_intakes (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  dedupe_key BYTEA NOT NULL UNIQUE CHECK (octet_length(dedupe_key) = 32),
  payload_digest BYTEA NOT NULL CHECK (octet_length(payload_digest) = 32),
  sender_key BYTEA NOT NULL CHECK (octet_length(sender_key) = 32),
  sender TEXT NOT NULL DEFAULT '',
  recipient TEXT NOT NULL DEFAULT '',
  message_id TEXT NOT NULL DEFAULT '',
  source_text TEXT NOT NULL DEFAULT '' CHECK (octet_length(source_text) <= 102400),
  source_data BYTEA CHECK (octet_length(source_data) <= 10485760),
  source_mime TEXT NOT NULL DEFAULT '',
  safe_reason TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('queued','processing','finished','rejected')),
  bill_id UUID REFERENCES bill_sessions(id) ON DELETE SET NULL,
  temporary_owner_id UUID,
  attempts INT NOT NULL DEFAULT 0,
  lease_token UUID,
  lease_until TIMESTAMPTZ,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  terminal_at TIMESTAMPTZ,
  source_expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '7 days')
);
CREATE INDEX email_intakes_queue ON email_intakes(next_attempt_at) WHERE state = 'queued';
CREATE INDEX email_intakes_lease ON email_intakes(lease_until) WHERE state = 'processing';
CREATE INDEX email_intakes_sender ON email_intakes(sender_key, created_at);
CREATE INDEX email_intakes_retention ON email_intakes(source_expires_at);

CREATE TABLE email_outbox (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  intake_id UUID NOT NULL UNIQUE REFERENCES email_intakes(id) ON DELETE CASCADE,
  recipient TEXT NOT NULL,
  message_id TEXT NOT NULL UNIQUE,
  in_reply_to TEXT NOT NULL DEFAULT '',
  token TEXT,
  link_expires_at TIMESTAMPTZ NOT NULL,
  manual_review BOOLEAN NOT NULL DEFAULT false,
  state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','sending','delivered','dead','expired')),
  attempts INT NOT NULL DEFAULT 0,
  lease_token UUID,
  lease_until TIMESTAMPTZ,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  terminal_at TIMESTAMPTZ
);
CREATE INDEX email_outbox_queue ON email_outbox(next_attempt_at) WHERE state IN ('queued','sending');
