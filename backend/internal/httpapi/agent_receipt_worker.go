package httpapi

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"share/backend/internal/llm"
	"share/backend/internal/receiptprocessing"
	"share/backend/internal/store"
)

var errScanActive = agentError(409, "scan_active", "Wait for the existing scan.")

// A browser scan runs synchronously. Reserve the same unique active-bill slot
// as queued scans without holding a DB connection through provider I/O. The
// nil UUID denotes no personal token. A browser claim is never queued and can
// never match a hashed credential binding. A crash leaves a bounded lease.
func (s *Server) claimBrowserScan(ctx context.Context, sess *store.BillSession) (func(), error) {
	var claim string
	err := pgx.BeginFunc(ctx, s.Store.Pool, func(tx pgx.Tx) error {
		if _, err := store.LockBill(ctx, tx, sess.ID, sess.OwnerUserID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO agent_receipt_scans(owner_id,token_id,binding,bill_id,bill_revision,state,lease_until)
            VALUES ($1,$2,'browser',$3,$4::text::bigint,'running',now()+interval '6 minutes')
            ON CONFLICT DO NOTHING RETURNING id::text`, sess.OwnerUserID, uuid.Nil, sess.ID, sess.BillRevision).Scan(&claim)
		if errors.Is(err, pgx.ErrNoRows) {
			return errScanActive
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := s.Store.Pool.Exec(cleanup, `DELETE FROM agent_receipt_scans WHERE id=$1 AND binding='browser'`, claim); err != nil {
			log.Print("browser scan claim cleanup deferred to lease expiry")
		}
	}, nil
}

func receiptScanStatus(ctx context.Context, tx pgx.Tx, a agentAccess, id string) (any, error) {
	var tab, bill, state, code, revision, upload string
	var extracted, saved *int64
	err := tx.QueryRow(ctx, `SELECT COALESCE(j.tab_id::text,''),j.bill_id::text,j.state,j.error_code,j.extracted_total,j.saved_total,b.bill_revision::text,COALESCE(j.upload_id::text,'')
        FROM agent_receipt_scans j JOIN bill_sessions b ON j.bill_id=b.id AND b.owner_user_id=j.owner_id
        WHERE j.id=$1 AND j.owner_id=$2 AND j.binding=$3`, id, a.OwnerID, a.Binding).Scan(&tab, &bill, &state, &code, &extracted, &saved, &revision, &upload)
	if err != nil {
		return nil, err
	}
	if err := checkDestination(ctx, tx, a, tab, bill); err != nil {
		return nil, err
	}
	out := map[string]any{"scanId": id, "billId": bill, "billRevision": revision, "state": state, "nextAction": "get_bill"}
	if upload != "" {
		out["uploadId"] = upload
	}
	switch state {
	case "queued", "running":
		out["retryAfterSeconds"] = 3
		out["nextAction"] = "get_receipt_status"
	case "succeeded":
		out["extractedTotalPaidCents"], out["savedTotalPaidCents"] = extracted, saved
	default:
		out["code"] = code
		if code == "currency_review" {
			out["message"] = "Review the photo and enter USD amounts manually. No extracted amounts were applied."
		}
	}
	return out, nil
}

// A single scanner bounds paid concurrency per process. The cleanup loop
// remains live through long provider requests and when admission is disabled.
func (s *Server) RunAgentReceipts(ctx context.Context) {
	if s.Cfg.AgentEnabled {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := s.runReceiptScan(ctx); err != nil && ctx.Err() == nil {
						log.Print("agent scan interrupted; check job status")
					}
				}
			}
		}()
		defer func() { <-done }()
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := s.cleanupAgentReceipts(ctx); err != nil && ctx.Err() == nil {
			log.Print("agent cleanup failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) cleanupAgentReceipts(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := s.Pool.Exec(ctx, `
        WITH abandoned AS (
            UPDATE agent_receipt_uploads SET state='expired',ticket_hash=NULL,error_code='upload_expired'
            WHERE (state IN ('waiting','ready') AND expires_at<=now())
               OR (state='receiving' AND write_until<=now())
            RETURNING path)
        INSERT INTO receipt_deletion_queue(path) SELECT path FROM abandoned WHERE path IS NOT NULL ON CONFLICT(path) DO NOTHING;
        UPDATE agent_receipt_scans SET state='manual_review',error_code='scan_interrupted'
            WHERE state='running' AND lease_until<=now();
        UPDATE agent_receipt_scans SET state='expired',error_code='scan_expired'
            WHERE state='queued' AND created_at<=now()-interval '30 minutes';
        DELETE FROM agent_receipt_scans WHERE created_at<now()-interval '25 hours' AND state NOT IN ('queued','running');
        DELETE FROM agent_receipt_uploads WHERE created_at<now()-interval '26 hours' AND state IN ('expired','failed','attached')
          AND NOT EXISTS(SELECT FROM receipt_deletion_queue q WHERE q.path=agent_receipt_uploads.path);
        DELETE FROM agent_requests WHERE expires_at<=now();
        DELETE FROM agent_delete_previews WHERE expires_at<=now();`)
	return err
}

type receiptJob struct {
	receiptDestination
	id, revision string
}

// There is only one possible claim per job. An expired running job becomes
// manual_review, never queued, even if the server crashed during a paid call.
func (s *Server) runReceiptScan(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var j receiptJob
	err := s.Pool.QueryRow(ctx, `WITH candidate AS (
        SELECT id FROM agent_receipt_scans WHERE state='queued' AND created_at>now()-interval '30 minutes'
        ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
        UPDATE agent_receipt_scans j SET state='running',lease_until=now()+interval '6 minutes'
        FROM candidate c WHERE j.id=c.id RETURNING j.id::text,j.owner_id::text,COALESCE(j.token_id::text,''),
        COALESCE(j.tab_id::text,''),j.binding,j.bill_id::text,j.bill_revision::text`).
		Scan(&j.id, &j.access.OwnerID, &j.access.TokenID, &j.tab, &j.access.Binding, &j.bill, &j.revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ctx = store.WithBillRevision(ctx, j.revision)
	// Do not hold a DB connection or credential lock over storage or LLM I/O.
	var sess store.BillSession
	sess.ID, sess.OwnerUserID = j.bill, j.access.OwnerID
	check := func(tx pgx.Tx) error {
		if _, err := s.restoreReceipt(ctx, tx, j.receiptDestination); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT receipt_image_path,receipt_image_compressed FROM bill_sessions
            WHERE id=$1 AND owner_user_id=$2 AND receipt_kind='photo' AND receipt_image_path IS NOT NULL AND NOT currency_review`,
			j.bill, j.access.OwnerID).Scan(&sess.ReceiptImagePath, &sess.ReceiptImageCompressed)
	}
	if err = pgx.BeginFunc(ctx, s.Pool, check); err != nil {
		return s.finishScanConflict(ctx, j, err)
	}
	data, err := s.readAgentImage(ctx, *sess.ReceiptImagePath)
	if err == nil {
		if err = pgx.BeginFunc(ctx, s.Pool, check); err != nil {
			return s.finishScanConflict(ctx, j, err)
		}
	}
	svc := receiptprocessing.Service{Cfg: s.Cfg, Store: s.Store, RL: s.RL, Receipts: s.Receipts, Extractor: s.Extractor}
	var result receiptprocessing.Result
	if err == nil {
		if s.Extractor == nil || s.Cfg.LLMAPIKey == "" {
			err = agentError(503, "scan_unavailable", "Scanning is unavailable.")
		} else {
			result, err = svc.Extract(ctx, j.bill, llm.ReceiptInput{Images: []llm.ReceiptImage{{Data: data, MIMEType: "image/jpeg"}}})
		}
	}
	scanErr := err
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		authorized, err := s.restoreReceipt(ctx, tx, j.receiptDestination)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT 1 FROM agent_receipt_scans WHERE id=$1 AND state='running' AND lease_until>clock_timestamp() FOR UPDATE`, j.id).Scan(new(int)); err != nil {
			return err
		}
		state, code := "succeeded", ""
		if scanErr == nil {
			if err := store.ApplyExtractedReceiptTx(authorized, tx, j.bill, j.access.OwnerID, result.Dishes, result.Patch); err != nil {
				return err
			}
		} else {
			state, code = "failed", "scan_failed"
			var serviceErr *receiptprocessing.Error
			var problem *agentProblem
			switch {
			case errors.Is(scanErr, receiptprocessing.ErrCurrencyReview):
				code = "currency_review"
			case errors.As(scanErr, &serviceErr) && serviceErr.Status == 503:
				code = "budget_exhausted"
			case errors.As(scanErr, &problem):
				code = problem.Code
			}
			if _, err := tx.Exec(ctx, `UPDATE bill_sessions SET items_need_review=true,
                currency_review=currency_review OR $3, total_needs_review=total_needs_review OR $3 WHERE id=$1 AND owner_user_id=$2`, j.bill, j.access.OwnerID, code == "currency_review"); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE agent_receipt_scans SET state=$2,error_code=$3,extracted_total=$4,
            saved_total=(SELECT total_paid_cents FROM bill_sessions WHERE id=$5)
            WHERE id=$1 AND state='running' AND lease_until>clock_timestamp()`, j.id, state, code, result.Patch.TotalPaidCents, j.bill)
		if err == nil && tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		return checkAgentExpiry(ctx, tx, j.access)
	})
	if err != nil {
		return s.finishScanConflict(ctx, j, err)
	}
	if scanErr == nil {
		svc.CompressAfterCommit(&sess)
	}
	return nil
}

func (s *Server) finishScanConflict(ctx context.Context, j receiptJob, cause error) error {
	code := "access_changed"
	if errors.Is(cause, store.ErrBillConflict) {
		code = "bill_changed"
	} else if !errors.Is(cause, pgx.ErrNoRows) && !errors.Is(cause, store.ErrNotFound) && !errors.Is(cause, errAgentAccess) {
		// Unknown infrastructure failure. Let cleanup mark this uncertain
		// outcome for manual review rather than replaying an extraction.
		return cause
	}
	_, err := s.Pool.Exec(ctx, `UPDATE agent_receipt_scans SET state='conflicted',error_code=$2 WHERE id=$1 AND state='running' AND lease_until>clock_timestamp()`, j.id, code)
	return err
}
