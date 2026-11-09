// Package intake implements authenticated Forward Email admission and a durable
// extraction/SMTP queue. It never authenticates a sender or attaches an account;
// only explicit redemption of auth's one-use email link can do that.
package intake

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"share/backend/internal/auth"
	"share/backend/internal/email"
	"share/backend/internal/llm"
)

type Options struct {
	Enabled            bool
	Recipient          string
	WebhookKey         string
	PreviousWebhookKey string
	PublicBaseURL      string
	From               string
}

type PrepareFunc func(ctx context.Context, billID, text string, data []byte, mimeType string) (llm.ReceiptInput, string, error)
type ProcessFunc func(ctx context.Context, billID, ownerID string, input llm.ReceiptInput) error

type Service struct {
	pool         *pgxpool.Pool
	opts         Options
	auth         *auth.Manager
	sender       email.Sender
	prepare      PrepareFunc
	process      ProcessFunc
	webhookSlots chan struct{}
}

func New(pool *pgxpool.Pool, opts Options, auth *auth.Manager, sender email.Sender, prepare PrepareFunc, process ProcessFunc) *Service {
	opts.Recipient = address(opts.Recipient)
	opts.PublicBaseURL = strings.TrimRight(opts.PublicBaseURL, "/")
	return &Service{pool: pool, opts: opts, auth: auth, sender: sender, prepare: prepare, process: process, webhookSlots: make(chan struct{}, 2)}
}

func (s *Service) configured() bool {
	u, err := url.Parse(s.opts.PublicBaseURL)
	return s.opts.Enabled && s.opts.Recipient != "" && address(s.opts.From) != "" && s.opts.WebhookKey != "" && err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) && u.RawQuery == "" && u.Fragment == "" && u.User == nil
}

func validSignature(raw []byte, signature string, keys ...string) bool {
	sig, err := hex.DecodeString(signature)
	if err != nil || len(sig) != sha256.Size {
		return false
	}
	valid := false
	for _, key := range keys {
		if key == "" {
			continue
		}
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write(raw)
		valid = hmac.Equal(sig, mac.Sum(nil)) || valid
	}
	return valid
}

func (s *Service) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.configured() {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Bound peak encoded/decoded memory independently of durable admission.
	// Refuse excess concurrent requests before buffering their HTTP bodies.
	select {
	case s.webhookSlots <- struct{}{}:
		defer func() { <-s.webhookSlots }()
	default:
		w.Header().Set("Retry-After", "2")
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "invalid body", http.StatusRequestEntityTooLarge)
		return
	}
	if !validSignature(raw, r.Header.Get("X-Webhook-Signature"), s.opts.WebhookKey, s.opts.PreviousWebhookKey) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	n := parsePayload(raw, s.opts.Recipient, s.opts.From)
	if err := s.admit(r.Context(), n); err != nil {
		// No addresses, message contents, token or SQL detail in logs/responses.
		slog.Warn("email intake admission unavailable")
		w.Header().Set("Retry-After", "60")
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

var errCapacity = errors.New("intake capacity exceeded")

func (s *Service) admit(ctx context.Context, n normalized) error {
	if err := n.validate(); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serializes durable quotas and storage admission across every server replica.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(5931041616)`); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_intakes WHERE dedupe_key=$1)`, n.Dedupe[:]).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return tx.Commit(ctx)
	}
	var queued, daily, senderDaily int64
	var stored int64
	if err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state IN ('queued','processing')),
 count(*) FILTER (WHERE created_at > now()-interval '1 day'),
 count(*) FILTER (WHERE created_at > now()-interval '1 day' AND sender_key=$1),
 COALESCE(sum(octet_length(source_text)+COALESCE(octet_length(source_data),0)),0)
 FROM email_intakes`, n.SenderKey[:]).Scan(&queued, &daily, &senderDaily, &stored); err != nil {
		return err
	}
	// One recipient per service; global also bounds recipient extraction/replies.
	if queued >= 1000 || daily >= 200 || senderDaily >= 10 || stored+int64(len(n.Text)+len(n.Data)) > 256<<20 {
		return errCapacity
	}
	state := "queued"
	var terminal *time.Time
	if n.Rejected {
		state = "rejected"
		now := time.Now()
		terminal = &now
		n.Text = ""
		n.Data = nil
		n.MIME = ""
	}
	_, err = tx.Exec(ctx, `INSERT INTO email_intakes(dedupe_key,payload_digest,sender_key,sender,recipient,message_id,source_text,source_data,source_mime,safe_reason,state,terminal_at,source_expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,CASE WHEN $11='rejected' THEN now()+interval '24 hours' ELSE now()+interval '7 days' END)`, n.Dedupe[:], n.PayloadDigest[:], n.SenderKey[:], n.Sender, n.Recipient, n.MessageID, n.Text, n.Data, n.MIME, n.Reason, state, terminal)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Run uses one extraction worker and one independent SMTP/cleanup worker, so a
// slow model call cannot starve short-lived sign-in links. Replicas coordinate
// via SKIP LOCKED and fencing tokens. Cancellation waits for both workers.
func (s *Service) Run(ctx context.Context) {
	if !s.configured() || s.auth == nil || s.sender == nil || s.prepare == nil || s.process == nil {
		return
	}
	deliveryDone := make(chan struct{})
	go func() {
		defer close(deliveryDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			if err := s.cleanup(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("email intake cleanup failed")
			}
			if err := s.sendOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("email outbox iteration failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() { <-deliveryDone }()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.processIntake(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("email intake worker iteration failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ProcessOnce runs cleanup, one intake and one outbound message. Dependencies
// may be nil for admission-only instances; workers then fail closed.
func (s *Service) ProcessOnce(ctx context.Context) error {
	if !s.configured() {
		return nil
	}
	if err := s.cleanup(ctx); err != nil {
		return err
	}
	if s.auth == nil || s.sender == nil || s.prepare == nil || s.process == nil {
		return nil
	}
	if err := s.processIntake(ctx); err != nil {
		return err
	}
	return s.sendOnce(ctx)
}

func (s *Service) cleanup(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Stop instead of sending expired account-login links. Plaintext link tokens
	// are erased on all terminal delivery paths; auth owns hash expiry cleanup.
	if _, err = tx.Exec(ctx, `UPDATE email_outbox SET state='expired',token=NULL,terminal_at=now(),lease_token=NULL,lease_until=NULL WHERE state IN ('queued','sending') AND link_expires_at<=now()`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_intakes SET state='rejected',safe_reason='abandoned',terminal_at=now(),lease_token=NULL,lease_until=NULL WHERE state IN ('queued','processing') AND created_at<now()-interval '7 days'`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_intakes SET source_text='',source_data=NULL,source_mime='',sender='',recipient='',message_id='' WHERE source_expires_at<=now() AND (state IN ('finished','rejected')) AND (source_data IS NOT NULL OR source_text<>'' OR sender<>'' OR recipient<>'')`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_outbox SET recipient='',in_reply_to='' WHERE terminal_at<now()-interval '24 hours' AND (recipient<>'' OR in_reply_to<>'')`); err != nil {
		return err
	}
	// Receipt telemetry can echo original email text. Keep accounting but purge
	// raw upstream response bytes for intake bills after seven days.
	if _, err = tx.Exec(ctx, `UPDATE extraction_attempts a SET raw_response=NULL FROM extraction_runs r,email_intakes i WHERE a.run_id=r.id AND r.session_id=i.bill_id AND i.created_at<now()-interval '7 days' AND a.raw_response IS NOT NULL`); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM users u USING email_intakes i WHERE u.id=i.temporary_owner_id AND i.created_at<now()-interval '7 days' AND u.email IS NULL AND NOT EXISTS(SELECT 1 FROM bill_sessions WHERE owner_user_id=u.id) AND NOT EXISTS(SELECT 1 FROM sessions WHERE user_id=u.id) AND NOT EXISTS(SELECT 1 FROM webauthn_credentials WHERE user_id=u.id)`); err != nil {
		return err
	}
	// Thirty-day content-free tombstones cover redelivery and signed replay.
	if _, err = tx.Exec(ctx, `DELETE FROM email_intakes WHERE created_at<now()-interval '30 days' AND state IN ('finished','rejected') AND NOT EXISTS(SELECT 1 FROM email_outbox o WHERE o.intake_id=email_intakes.id AND o.state IN ('queued','sending'))`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
