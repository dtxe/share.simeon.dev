package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const agentTokenPrefix = "share_agent_"

// AgentToken is also the browser metadata projection. Neither the secret
// nor its lookup hash belongs here.
type AgentToken struct {
	ID          string     `json:"id"`
	UserID      string     `json:"-"`
	Label       string     `json:"label"`
	LastFour    string     `json:"lastFour"`
	Access      string     `json:"access"`
	AllowDelete bool       `json:"allowDelete"`
	CreatedAt   time.Time  `json:"createdAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	RevokedAt   *time.Time `json:"revokedAt"`
	Status      string     `json:"status"`
}

const agentTokenColumns = `
	id::text, user_id::text, label, last_four, access, allow_delete,
	created_at, expires_at, last_used_at, revoked_at,
	CASE WHEN revoked_at IS NOT NULL THEN 'revoked'
	     WHEN expires_at <= clock_timestamp() THEN 'expired'
	     ELSE 'active' END`

func scanAgentToken(row pgx.Row) (AgentToken, error) {
	var t AgentToken
	err := row.Scan(&t.ID, &t.UserID, &t.Label, &t.LastFour, &t.Access, &t.AllowDelete,
		&t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt, &t.Status)
	return t, noRows(err)
}

func (s *Store) CreateAgentToken(ctx context.Context, userID, label, access string, allowDelete bool, lifetime time.Duration) (AgentToken, string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return AgentToken{}, "", err
	}
	raw := agentTokenPrefix + base64.RawURLEncoding.EncodeToString(secret[:])
	hash := sha256.Sum256([]byte(raw))
	token, err := scanAgentToken(s.Pool.QueryRow(ctx, `
		INSERT INTO agent_tokens(user_id, label, token_hash, last_four, access, allow_delete, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6, now() + $7 * interval '1 second')
		RETURNING `+agentTokenColumns, userID, label, hash[:], raw[len(raw)-4:], access, allowDelete, lifetime.Seconds()))
	if err != nil {
		return AgentToken{}, "", err
	}
	return token, raw, nil
}

func (s *Store) ListAgentTokens(ctx context.Context, userID string) ([]AgentToken, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+agentTokenColumns+`
		FROM agent_tokens WHERE user_id=$1 ORDER BY created_at DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentToken{}
	for rows.Next() {
		t, err := scanAgentToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAgentToken(ctx context.Context, userID, id string) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE agent_tokens SET revoked_at=COALESCE(revoked_at, clock_timestamp())
		WHERE user_id=$1 AND id=$2`, userID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) AuthenticateAgentToken(ctx context.Context, raw string) (AgentToken, error) {
	if len(raw) != len(agentTokenPrefix)+43 || !strings.HasPrefix(raw, agentTokenPrefix) {
		return AgentToken{}, ErrNotFound
	}
	hash := sha256.Sum256([]byte(raw))
	return s.useAgentToken(ctx, "token_hash=$1", hash[:])
}

func (s *Store) LiveAgentToken(ctx context.Context, id string) (AgentToken, error) {
	return s.useAgentToken(ctx, "id=$1", id)
}

func (s *Store) useAgentToken(ctx context.Context, predicate string, value any) (AgentToken, error) {
	t, err := scanAgentToken(s.Pool.QueryRow(ctx, `SELECT `+agentTokenColumns+`
		FROM agent_tokens WHERE `+predicate, value))
	if err != nil {
		return AgentToken{}, err
	}
	if t.Status != "active" {
		return AgentToken{}, ErrNotFound
	}
	// Throttle both the round trip and concurrent timestamp writes.
	if t.LastUsedAt == nil || time.Since(*t.LastUsedAt) >= time.Minute {
		touched, err := scanAgentToken(s.Pool.QueryRow(ctx, `UPDATE agent_tokens SET last_used_at=now()
			WHERE id=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp()
			AND (last_used_at IS NULL OR last_used_at <= now() - interval '1 minute')
			RETURNING `+agentTokenColumns, t.ID))
		if err != ErrNotFound {
			return touched, err
		}
		// A concurrent request may have touched or revoked the credential.
		return scanAgentToken(s.Pool.QueryRow(ctx, `SELECT `+agentTokenColumns+`
			FROM agent_tokens WHERE id=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp()`, t.ID))
	}
	return t, err
}

// LockAgentToken serializes a final authorization check against revocation
// and account deletion. Call after any owner locks and before committing.
// clock_timestamp observes expiry even inside a long-lived transaction.
func LockAgentToken(ctx context.Context, tx pgx.Tx, id string) (AgentToken, error) {
	t, err := scanAgentToken(tx.QueryRow(ctx, `WITH locked AS MATERIALIZED (
		SELECT * FROM agent_tokens WHERE id=$1 FOR SHARE
	) SELECT `+agentTokenColumns+` FROM locked`, id))
	if err == nil && t.Status != "active" {
		return AgentToken{}, ErrNotFound
	}
	return t, err
}
