-- Source tokens deliberately disappear when an account is merged away.
CREATE TABLE agent_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    label TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 64),
    token_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    last_four TEXT NOT NULL CHECK (char_length(last_four) = 4),
    access TEXT NOT NULL CHECK (access IN ('read', 'manage')),
    allow_delete BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT allow_delete OR access = 'manage'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ
);
CREATE INDEX agent_tokens_owner ON agent_tokens (user_id, created_at DESC);
