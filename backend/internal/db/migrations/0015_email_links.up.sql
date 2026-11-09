CREATE TABLE email_links (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email CITEXT NOT NULL,
  token_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  bill_id UUID REFERENCES bill_sessions(id) ON DELETE SET NULL,
  -- Snapshot only: deleting/merging an anonymous owner must not retarget a link.
  draft_owner_user_id UUID,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL,
  consumed_at TIMESTAMPTZ,
  is_login_request BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX idx_email_links_email_created ON email_links(email, created_at DESC);
CREATE INDEX idx_email_links_expires ON email_links(expires_at);
