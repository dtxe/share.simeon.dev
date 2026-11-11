package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"share/backend/internal/email"
)

var (
	ErrEmailLinkInvalid      = errors.New("auth: invalid or expired email link")
	ErrAccountSwitchRequired = errors.New("auth: account switch confirmation required")
	ErrEmailLinkCooldown     = errors.New("auth: email link cooldown active")
)

const EmailLinkTTL = 20 * time.Minute

// CreateEmailLinkTx stores only a hash of the 256-bit secret. A bill binding
// snapshots its anonymous owner; email headers alone never transfer ownership.
func (m *Manager) CreateEmailLinkTx(ctx context.Context, tx pgx.Tx, to, billID string) (raw string, expiresAt time.Time, err error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(to))
	if err != nil || len(to) > 254 {
		return "", time.Time{}, errors.New("auth: invalid email")
	}
	to = strings.ToLower(addr.Address)
	var ownerID *string
	if billID != "" {
		var id string
		err := tx.QueryRow(ctx, `SELECT u.id::text FROM bill_sessions b JOIN users u ON u.id = b.owner_user_id
   WHERE b.id = $1 AND b.draft_expires_at > now() AND u.email IS NULL
   AND NOT EXISTS (SELECT 1 FROM webauthn_credentials WHERE user_id = u.id)
   FOR UPDATE OF b, u`, billID).Scan(&id)
		if err != nil {
			return "", time.Time{}, err
		}
		anonymous, err := anonymousUserTx(ctx, tx, id)
		if err != nil {
			return "", time.Time{}, err
		}
		if !anonymous {
			return "", time.Time{}, errors.New("auth: draft owner is not anonymous")
		}
		ownerID = &id
	}
	raw, hash, err := generateToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt = time.Now().Add(EmailLinkTTL)
	_, err = tx.Exec(ctx, `INSERT INTO email_links(email, token_hash, bill_id, draft_owner_user_id, expires_at)
  VALUES ($1, $2, NULLIF($3, '')::uuid, $4, $5)`, to, hash, billID, ownerID, expiresAt)
	if err != nil {
		return "", time.Time{}, err
	}
	return raw, expiresAt, nil
}

// RequestEmailLink sends an ordinary account sign-in, never grants access to a
// caller-supplied bill. The address lock makes the cooldown concurrent-safe.
func (m *Manager) RequestEmailLink(ctx context.Context, sender email.Sender, to, priorToken string) error {
	to = strings.ToLower(strings.TrimSpace(to))
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	billID := ""
	if priorToken != "" {
		// Expired-link recovery derives BOTH mailbox and draft from the secret,
		// never from the request's email or a caller-supplied bill UUID.
		var priorBill *string
		err = tx.QueryRow(ctx, `SELECT email::text, bill_id::text FROM email_links
   WHERE token_hash = $1 AND consumed_at IS NULL
   AND ((bill_id IS NULL AND draft_owner_user_id IS NULL) OR EXISTS (
    SELECT 1 FROM bill_sessions WHERE id = email_links.bill_id
    AND draft_expires_at > now() AND owner_user_id = email_links.draft_owner_user_id))`, hashToken(priorToken)).Scan(&to, &priorBill)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if priorBill != nil {
			billID = *priorBill
		}
	}
	// Serialize request admission globally as well as by mailbox: distributed
	// IPs cannot bypass the durable 200/day global and 10/day mailbox caps.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('email_link_requests'))`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, to); err != nil {
		return err
	}
	var globalCount, mailboxCount int
	if err = tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE email = $1) FROM email_links
  WHERE is_login_request
  AND created_at >= date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`, to).Scan(&globalCount, &mailboxCount); err != nil {
		return err
	}
	if globalCount >= 200 || mailboxCount >= 10 {
		return ErrEmailLinkCooldown
	}
	var recent bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_links WHERE email = $1 AND created_at > now() - interval '1 minute')`, to).Scan(&recent); err != nil {
		return err
	}
	if recent {
		return ErrEmailLinkCooldown
	}
	raw, _, err := m.CreateEmailLinkTx(ctx, tx, to, billID)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_links SET is_login_request = true WHERE token_hash = $1`, hashToken(raw)); err != nil {
		return err
	}
	// Commit admission before the network call: failed/ambiguous SMTP attempts
	// still count, and no delivered link can refer to a rolled-back token.
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	link := strings.TrimRight(m.cfg.PublicBaseURL, "/") + "/email-link#token=" + raw
	return sender.Send(ctx, email.Message{To: to, Subject: "Sign in to Share", Text: "Sign in to your Share account:\r\n\r\n" + link + "\r\n\r\nThis link expires in 20 minutes and works once. Open it and choose Sign in to continue. It signs you into your whole account. If you didn't request it, ignore this email.\r\n", AutoSubmitted: true})
}

// VerifyEmailLink consumes, merges, and rotates in one transaction. No cookie
// is issued and no token is burned if any step (including commit) fails.
// Identity is resolved from the existing session only; login never needs an
// anonymous user, even when anonymous accounts are disabled.
func (m *Manager) VerifyEmailLink(ctx context.Context, w http.ResponseWriter, r *http.Request, token string, confirmSwitch bool) (billID string, err error) {
	if len(token) != 43 {
		return "", ErrEmailLinkInvalid
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var id, to string
	var draftID, draftOwner *string
	err = tx.QueryRow(ctx, `SELECT id::text, email::text, bill_id::text, draft_owner_user_id::text
  FROM email_links WHERE token_hash = $1 AND consumed_at IS NULL AND expires_at > now() FOR UPDATE`, hashToken(token)).Scan(&id, &to, &draftID, &draftOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrEmailLinkInvalid
	}
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, strings.ToLower(to)); err != nil {
		return "", err
	}
	if draftOwner != nil {
		if draftID == nil {
			return "", ErrEmailLinkInvalid
		}
		var exists string
		if err = tx.QueryRow(ctx, `SELECT id::text FROM bill_sessions WHERE id = $1 AND draft_expires_at > now() FOR UPDATE`, *draftID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
			return "", ErrEmailLinkInvalid
		}
		if err != nil {
			return "", err
		}
	}
	var targetID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE email = $1 FOR UPDATE`, to).Scan(&targetID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO users(email) VALUES ($1) RETURNING id::text`, to).Scan(&targetID)
	}
	if err != nil {
		return "", err
	}

	var currentID string
	oldRaw, hasSession := m.readToken(r)
	if hasSession {
		err = tx.QueryRow(ctx, `SELECT user_id::text FROM sessions WHERE token_hash = $1 AND expires_at > now() FOR UPDATE`, hashToken(oldRaw)).Scan(&currentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	if currentID != "" && currentID != targetID {
		anonymous, err := anonymousUserTx(ctx, tx, currentID)
		if err != nil {
			return "", err
		}
		if !anonymous && !confirmSwitch {
			return "", ErrAccountSwitchRequired
		}
		if anonymous {
			if _, err = tx.Exec(ctx, `UPDATE bill_sessions SET owner_user_id = $1 WHERE owner_user_id = $2`, targetID, currentID); err != nil {
				return "", err
			}
			if _, err = tx.Exec(ctx, `UPDATE tabs SET owner_user_id = $1 WHERE owner_user_id = $2`, targetID, currentID); err != nil {
				return "", err
			}
			if _, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, currentID); err != nil {
				return "", err
			}
		}
	}

	if draftID != nil && draftOwner != nil {
		anonymous, err := anonymousUserTx(ctx, tx, *draftOwner)
		if err != nil {
			return "", err
		}
		if anonymous {
			if _, err = tx.Exec(ctx, `UPDATE bill_sessions SET owner_user_id = $1 WHERE id = $2 AND owner_user_id = $3`, targetID, *draftID, *draftOwner); err != nil {
				return "", err
			}
		}
		// Only return a destination the newly authenticated account actually owns.
		var owns bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bill_sessions WHERE id = $1 AND owner_user_id = $2)`, *draftID, targetID).Scan(&owns); err != nil {
			return "", err
		}
		if !owns {
			return "", ErrEmailLinkInvalid
		}
		if _, err = tx.Exec(ctx, `UPDATE bill_sessions SET draft_expires_at = NULL WHERE id = $1`, *draftID); err != nil {
			return "", err
		}
		billID = *draftID
	}
	if hasSession {
		if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(oldRaw)); err != nil {
			return "", err
		}
	}
	newRaw, _, err := m.createSessionForTx(ctx, tx, targetID, r)
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_links SET consumed_at = now() WHERE id = $1`, id); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	m.writeToken(w, newRaw)
	if m.cfg.AnonIdentityTransport == "header" {
		w.Header().Set(m.cfg.AnonSessionHeaderName, newRaw)
	}
	return billID, nil
}

// FOR UPDATE also serializes upgrades/credential insertions against a merge.
func anonymousUserTx(ctx context.Context, tx pgx.Tx, userID string) (bool, error) {
	var lockedID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Separate statement: see credentials committed by an insertion that held
	// a foreign-key lock while we were waiting to acquire the user row lock.
	var anonymous bool
	err = tx.QueryRow(ctx, `SELECT email IS NULL AND NOT EXISTS
  (SELECT 1 FROM webauthn_credentials WHERE user_id = users.id)
  FROM users WHERE id = $1`, userID).Scan(&anonymous)
	return anonymous, err
}
