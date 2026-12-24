package intake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"share/backend/internal/email"
	"share/backend/internal/store"
)

const workTimeout = 6 * time.Minute
const workLease = 15 * time.Minute

type job struct {
	id, billID, ownerID, lease, sender, messageID, text, mime, reason string
	data                                                              []byte
	recovered                                                         bool
}

func (s *Service) claimIntake(ctx context.Context) (*job, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	j := new(job)
	var state string
	err = tx.QueryRow(ctx, `SELECT id::text,COALESCE(bill_id::text,''),sender,message_id,source_text,source_data,source_mime,safe_reason,state FROM email_intakes
 WHERE ((state='queued' AND next_attempt_at<=now()) OR (state='processing' AND lease_until<=now())) AND source_expires_at>now() AND created_at>now()-interval '7 days'
 ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1`).Scan(&j.id, &j.billID, &j.sender, &j.messageID, &j.text, &j.data, &j.mime, &j.reason, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	j.recovered = state == "processing"
	if j.recovered {
		j.reason = "interrupted_processing"
	}
	if j.billID == "" && !j.recovered {
		if err = tx.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&j.ownerID); err != nil {
			return nil, err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id,title,draft_expires_at) VALUES($1,'Emailed receipt',now()+interval '7 days') RETURNING id::text`, j.ownerID).Scan(&j.billID); err != nil {
			return nil, err
		}
	} else if j.billID != "" {
		// A deleted bill is not reconstructed. A merge is allowed to change owner:
		// there are no user foreign keys on intake/outbox records.
		if err = tx.QueryRow(ctx, `SELECT COALESCE(owner_user_id::text,'') FROM bill_sessions WHERE id=$1`, j.billID).Scan(&j.ownerID); err != nil {
			return nil, err
		}
	}
	err = tx.QueryRow(ctx, `UPDATE email_intakes SET state='processing',bill_id=NULLIF($2,'')::uuid,temporary_owner_id=COALESCE(temporary_owner_id,NULLIF($4,'')::uuid),attempts=attempts+1,lease_token=gen_random_uuid(),lease_until=now()+$3::interval WHERE id=$1 RETURNING lease_token::text`, j.id, j.billID, interval(workLease), j.ownerID).Scan(&j.lease)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return j, nil
}

func interval(d time.Duration) string {
	return strconv.FormatInt(int64(d/time.Second), 10) + " seconds"
}

func (s *Service) processIntake(ctx context.Context) error {
	j, err := s.claimIntake(ctx)
	if err != nil || j == nil {
		return err
	}
	// Every callback starts only after the durable processing marker. Any crash
	// from here on gets a manual draft, never another paid extraction. The lease
	// exceeds the complete callback timeout and is fenced at finalization.
	workCtx, cancel := context.WithTimeout(ctx, workTimeout)
	defer cancel()
	if !j.recovered && j.reason == "" {
		input, preview, prepareErr := s.prepare(workCtx, j.billID, j.text, j.data, j.mime)
		if prepareErr != nil {
			if preview != "" {
				if queueErr := s.enqueuePreviewDeletion(ctx, preview); queueErr != nil {
					return errors.Join(prepareErr, queueErr)
				}
			}
			j.reason = "preparation_failed"
		} else {
			if preview != "" {
				st := store.New(s.pool)
				kind := "pdf_preview"
				var digest []byte
				if !bytes.HasPrefix(j.data, []byte("%PDF-")) && j.mime != "application/pdf" && len(input.Images) == 1 {
					kind = "photo"
					sum := sha256.Sum256(input.Images[0].Data)
					digest = sum[:]
				}
				if _, err = st.SetReceipt(workCtx, j.billID, j.ownerID, preview, kind, digest); err != nil {
					queueErr := s.enqueuePreviewDeletion(ctx, preview)
					if queueErr != nil {
						return errors.Join(err, queueErr)
					}
					j.reason = "preparation_failed"
				}
			}
			if j.reason == "" {
				if err = s.process(workCtx, j.billID, j.ownerID, input); err != nil {
					j.reason = "extraction_failed"
				}
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return s.finalize(ctx, j)
}

func (s *Service) enqueuePreviewDeletion(ctx context.Context, path string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return store.New(s.pool).EnqueueReceiptDeletion(cleanupCtx, path)
}

func (s *Service) finalize(ctx context.Context, j *job) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var billID string
	err = tx.QueryRow(ctx, `SELECT COALESCE(bill_id::text,'') FROM email_intakes WHERE id=$1 AND state='processing' AND lease_token=$2 AND lease_until>now() FOR UPDATE`, j.id, j.lease).Scan(&billID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if billID == "" {
		_, err = tx.Exec(ctx, `UPDATE email_intakes SET state='rejected',safe_reason='bill_removed',terminal_at=now(),source_expires_at=LEAST(source_expires_at,now()+interval '24 hours'),lease_token=NULL,lease_until=NULL WHERE id=$1`, j.id)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	// Receipt persistence/compression can refresh the normal bill lifetime.
	// Until explicit link redemption this remains a seven-day private draft.
	tag, err := tx.Exec(ctx, `UPDATE bill_sessions SET draft_expires_at=now()+interval '7 days' WHERE id=$1 AND owner_user_id=(SELECT temporary_owner_id FROM email_intakes WHERE id=$2)`, billID, j.id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err = tx.Exec(ctx, `UPDATE email_intakes SET state='rejected',safe_reason='owner_changed',terminal_at=now(),source_expires_at=LEAST(source_expires_at,now()+interval '24 hours'),lease_token=NULL,lease_until=NULL WHERE id=$1`, j.id); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	raw, expires, err := s.auth.CreateEmailLinkTx(ctx, tx, j.sender, billID)
	if err != nil {
		return err
	}
	// Auth's single-use login token is retained only in this protected outbox
	// until SMTP acceptance/dead-letter/expiry, never on the intake record.
	_, err = tx.Exec(ctx, `INSERT INTO email_outbox(intake_id,recipient,message_id,in_reply_to,token,link_expires_at,manual_review) VALUES($1,$2,$3,$4,$5,$6,$7)`, j.id, j.sender, "<share-intake-"+j.id+"@"+strings.SplitN(s.opts.Recipient, "@", 2)[1]+">", j.messageID, raw, expires, j.reason != "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE email_intakes SET state='finished',safe_reason=$2,terminal_at=now(),source_expires_at=LEAST(source_expires_at,now()+interval '24 hours'),lease_token=NULL,lease_until=NULL WHERE id=$1`, j.id, j.reason)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type outbound struct {
	id, to, messageID, inReplyTo, token, lease string
	expires                                    time.Time
	attempts                                   int
	manual                                     bool
}

func (s *Service) claimOutbox(ctx context.Context) (*outbound, error) {
	o := new(outbound)
	err := s.pool.QueryRow(ctx, `WITH candidate AS (
 SELECT id FROM email_outbox WHERE ((state='queued' AND next_attempt_at<=now()) OR (state='sending' AND lease_until<=now())) AND link_expires_at>now()+interval '1 minute' AND attempts<6
 ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
 UPDATE email_outbox o SET state='sending',lease_token=gen_random_uuid(),lease_until=now()+interval '2 minutes',attempts=o.attempts+1
 FROM candidate c WHERE o.id=c.id RETURNING o.id::text,o.recipient,o.message_id,o.in_reply_to,o.token,o.link_expires_at,o.lease_token::text,o.attempts,o.manual_review`).Scan(&o.id, &o.to, &o.messageID, &o.inReplyTo, &o.token, &o.expires, &o.lease, &o.attempts, &o.manual)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Service) sendOnce(ctx context.Context) error {
	o, err := s.claimOutbox(ctx)
	if err != nil || o == nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = s.sender.Send(sendCtx, s.message(o))
	cancel()
	state := "delivered"
	delay := retryDelay(o.attempts)
	if err != nil {
		state = "queued"
		if permanentSMTP(err) || o.attempts >= 6 {
			state = "dead"
		} else if !time.Now().Add(delay + time.Minute).Before(o.expires) {
			state = "expired"
		}
	}
	// The SMTP acceptance/update gap can cause a duplicate after a crash. Stable
	// Message-ID helps receivers deduplicate; SMTP is not exactly-once delivery.
	_, updateErr := s.pool.Exec(ctx, `UPDATE email_outbox SET state=$3,token=CASE WHEN $3='queued' THEN token ELSE NULL END,
 terminal_at=CASE WHEN $3='queued' THEN NULL ELSE now() END,next_attempt_at=now()+$4::interval,lease_token=NULL,lease_until=NULL
 WHERE id=$1 AND state='sending' AND lease_token=$2 AND lease_until>now()`, o.id, o.lease, state, interval(delay))
	return updateErr
}

func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 5 {
		attempt = 5
	}
	return time.Minute * time.Duration(1<<uint(attempt-1))
}

func permanentSMTP(err error) bool {
	var e *textproto.Error
	if errors.As(err, &e) {
		return e.Code >= 500 && e.Code < 600
	}
	// Transport implementations may wrap their status behind an accessor.
	var code interface{ ErrorCode() int }
	if errors.As(err, &code) {
		n := code.ErrorCode()
		return n >= 500 && n < 600
	}
	return false
}

func (s *Service) message(o *outbound) email.Message {
	intro := "Your receipt draft is ready. Review the items before splitting."
	if o.manual {
		intro = "We couldn't safely read this receipt. Your private draft is ready for manual entry or another upload."
	}
	text := fmt.Sprintf("%s\n\nSign in to Share to review and split:\n%s/email-link#token=%s\n\nThis one-use sign-in link expires in 20 minutes. Opening the page does not sign you in: confirm explicitly to continue. It signs you into the email account and may combine your bill history. Do not forward it.\n\nReview the items, add people, then create a share link. Nothing has been published. If you did not forward a receipt, ignore this message.\n", intro, s.opts.PublicBaseURL, url.QueryEscape(o.token))
	return email.Message{To: o.to, Subject: "Review and split your receipt", Text: text, MessageID: o.messageID, InReplyTo: o.inReplyTo, References: o.inReplyTo, AutoSubmitted: true}
}
