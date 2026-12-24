package httpapi

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"share/backend/internal/store"
)

type attachPhoto struct {
	UploadID     string   `json:"uploadId"`
	Revision     string   `json:"billRevision"`
	Scan         *bool    `json:"scan"`
	ReplaceItems bool     `json:"replaceItems"`
	ReplacePhoto bool     `json:"replacePhoto"`
	Reviewed     []string `json:"reviewedDuplicateIds"`
}

type stagedPhoto struct {
	tab, bill, path, state, code string
	digest                       []byte
	fresh                        bool
	expires                      time.Time
}

func loadPhoto(ctx context.Context, tx pgx.Tx, a agentAccess, id string, lock bool) (stagedPhoto, error) {
	var p stagedPhoto
	query := `SELECT COALESCE(tab_id::text,''),bill_id::text,COALESCE(path,''),photo_digest,new_bill,expires_at,
        CASE WHEN state IN ('waiting','ready','receiving') AND (expires_at<=clock_timestamp() OR (state='receiving' AND write_until<=clock_timestamp()))
             THEN 'expired' ELSE state END,error_code
        FROM agent_receipt_uploads WHERE id=$1 AND binding=$2 AND owner_id=$3`
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, id, a.Binding, a.OwnerID).Scan(&p.tab, &p.bill, &p.path, &p.digest, &p.fresh, &p.expires, &p.state, &p.code)
	if err != nil {
		return p, err
	}
	target := p.bill
	if p.fresh && p.state != "attached" {
		target = ""
	}
	return p, checkDestination(ctx, tx, a, p.tab, target)
}

func (p stagedPhoto) duplicates(ctx context.Context, tx pgx.Tx, a agentAccess) ([]string, error) {
	ids := []string{}
	// Guest results include only the shared Tab. Account tokens can inspect
	// the owner's entire History even when targeting one particular Tab.
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT id::text FROM bill_sessions b WHERE owner_user_id=$1 AND photo_digest=$2 AND id<>$3
        AND ($4::text='' OR EXISTS(SELECT FROM tab_bills WHERE bill_id=b.id AND tab_id=NULLIF($4,'')::uuid)) ORDER BY id)`, a.OwnerID, p.digest, p.bill, a.TabID).Scan(&ids)
	return ids, err
}

func receiptUploadStatus(ctx context.Context, tx pgx.Tx, a agentAccess, id string, compare []string) (any, error) {
	p, err := loadPhoto(ctx, tx, a, id, false)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"uploadId": id, "state": p.state, "expiresAt": p.expires, "duplicateBillIds": []string{}, "duplicateUploadIds": []string{}}
	if p.code != "" {
		out["code"] = p.code
	}
	if len(compare) > 0 {
		var count int
		var matches []string
		err = tx.QueryRow(ctx, `SELECT count(*),COALESCE(array_agg(id::text ORDER BY id) FILTER (WHERE id<>$1 AND photo_digest=$2 AND state IN ('ready','attached')),ARRAY[]::text[])
            FROM agent_receipt_uploads u WHERE binding=$3 AND owner_id=$4 AND id=ANY($5::uuid[])
                AND (u.tab_id IS NULL OR EXISTS (SELECT FROM tabs WHERE id=u.tab_id AND owner_user_id=$4))
                AND ((u.new_bill AND u.state<>'attached') OR EXISTS (
                    SELECT FROM bill_sessions b WHERE b.id=u.bill_id AND b.owner_user_id=$4 AND
                    (u.tab_id IS NULL OR EXISTS(SELECT FROM tab_bills tb WHERE tb.tab_id=u.tab_id AND tb.bill_id=b.id))))`, id, p.digest, a.Binding, a.OwnerID, compare).Scan(&count, &matches)
		if err != nil {
			return nil, err
		}
		if count != len(compare) {
			return nil, pgx.ErrNoRows
		}
		out["duplicateUploadIds"] = matches
	}
	switch p.state {
	case "waiting", "receiving":
		out["retryAfterSeconds"] = 2
	case "ready":
		out["duplicateBillIds"], err = p.duplicates(ctx, tx, a)
		if err != nil {
			return nil, err
		}
		out["nextAction"] = "attach_receipt"
	case "attached":
		var revision, scan string
		err = tx.QueryRow(ctx, `SELECT bill_revision::text,COALESCE((SELECT id::text FROM agent_receipt_scans WHERE upload_id=$2),'')
            FROM bill_sessions WHERE id=$1 AND owner_user_id=$3`, p.bill, id, a.OwnerID).Scan(&revision, &scan)
		if err != nil {
			return nil, err
		}
		out["billId"], out["billRevision"] = p.bill, revision
		if scan != "" {
			out["scanId"] = scan
		}
	case "failed", "expired":
		out["nextAction"] = "begin_receipt_upload"
	}
	return out, nil
}

// The HTTP write has already acquired the owner advisory lock, in the same
// order as browser photo replacements. Recheck duplicates inside that lock.
func (s *Server) attachReceipt(ctx context.Context, tx pgx.Tx, a agentAccess, req attachPhoto) (any, error) {
	if !editUUID(req.UploadID) {
		return nil, agentError(400, "missing_upload", "Supply an uploadId.")
	}
	p, err := loadPhoto(ctx, tx, a, req.UploadID, true)
	if err != nil {
		return nil, err
	}
	if p.state == "expired" {
		return nil, ticketExpired()
	}
	if p.state != "ready" {
		return nil, agentError(409, "upload_not_ready", "Check the upload status.")
	}
	if p.fresh != (req.Revision == "") {
		return nil, agentError(400, "invalid_revision", "Supply billRevision only for an existing bill.")
	}
	matches, err := p.duplicates(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	slices.Sort(req.Reviewed)
	if !slices.Equal(matches, req.Reviewed) {
		return nil, agentError(409, "duplicate_receipt", "Check upload status and review the current matching bills.")
	}
	if p.fresh {
		if err := s.agentAllowCreate(ctx, a.IP); err != nil {
			return nil, err
		}
		if err := insertAgentBill(ctx, tx, a, p.tab, p.bill, true); err != nil {
			return nil, err
		}
	} else {
		var hasPhoto bool
		if err := tx.QueryRow(ctx, `SELECT receipt_image_path IS NOT NULL FROM bill_sessions WHERE id=$1 AND owner_user_id=$2`, p.bill, a.OwnerID).Scan(&hasPhoto); err != nil {
			return nil, err
		}
		if hasPhoto && !req.ReplacePhoto {
			return nil, agentError(409, "replace_photo_required", "If replacement was requested, mention where the photo will appear and set replacePhoto to true.")
		}
	}
	revision, err := store.SetReceiptTx(store.WithBillRevision(ctx, req.Revision), tx, p.bill, a.OwnerID, p.path, "photo", p.digest)
	if err != nil {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `UPDATE agent_receipt_uploads SET state='attached',path=NULL WHERE id=$1 AND binding=$2 AND state='ready' AND expires_at>clock_timestamp()`, req.UploadID, a.Binding)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, ticketExpired()
	}
	if req.Scan != nil && !*req.Scan {
		return map[string]any{"uploadId": req.UploadID, "billId": p.bill, "billRevision": revision, "state": "attached"}, nil
	}
	return s.queueReceiptScan(ctx, tx, a, p.tab, p.bill, revision, req.UploadID, req.ReplaceItems)
}

func (s *Server) queueReceiptScan(ctx context.Context, tx pgx.Tx, a agentAccess, tab, bill, revision, upload string, replace bool) (any, error) {
	var photo, active, currencyReview bool
	var items, portions, used int
	err := tx.QueryRow(ctx, `SELECT receipt_kind='photo' AND receipt_image_path IS NOT NULL,extract_count,currency_review,
        EXISTS(SELECT FROM agent_receipt_scans WHERE bill_id=$1 AND state IN ('queued','running')),
        (SELECT count(*) FROM dishes WHERE session_id=$1),
        (SELECT count(*) FROM portions p JOIN dishes d ON p.dish_id=d.id WHERE d.session_id=$1 AND shares>0)
        FROM bill_sessions WHERE id=$1 AND owner_user_id=$2`, bill, a.OwnerID).Scan(&photo, &used, &currencyReview, &active, &items, &portions)
	if err != nil {
		return nil, err
	}
	if !photo {
		return nil, agentError(415, "unsupported_format", "Upload a receipt photo or enter the items manually.")
	}
	if currencyReview {
		return nil, agentError(409, "currency_review", "Enter USD amounts manually or replace the photo with a USD receipt.")
	}
	if active {
		return nil, errScanActive
	}
	if items > 0 && !replace {
		return nil, agentError(409, "replace_items_required", fmt.Sprintf("A successful scan will replace %d items and %d assignments. Confirm this before continuing.", items, portions))
	}
	if s.Extractor == nil || s.Cfg.LLMAPIKey == "" {
		return nil, agentError(503, "scan_unavailable", "Scanning is unavailable. Attach with scan false for manual entry.")
	}
	if s.Cfg.RateLimitsEnabled {
		if used >= maxExtractPerSession {
			return nil, agentError(429, "bill_scan_limit", "This bill has reached its five-scan limit.")
		}
		ok, window, threshold, err := s.RL.AllowExtractPerIPDetailed(ctx, a.IP)
		if err != nil {
			return nil, agentError(503, "scan_unavailable", "Could not check scan limits.")
		}
		if !ok {
			return nil, agentError(429, "scan_limit", fmt.Sprintf("Limit of %d scans per %s reached.", threshold, window))
		}
		if _, err := tx.Exec(ctx, `UPDATE bill_sessions SET extract_count=extract_count+1 WHERE id=$1 AND owner_user_id=$2`, bill, a.OwnerID); err != nil {
			return nil, err
		}
	}
	var scan string
	err = tx.QueryRow(ctx, `INSERT INTO agent_receipt_scans(owner_id,token_id,tab_id,binding,bill_id,bill_revision,upload_id)
        VALUES($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,$6::text::bigint,NULLIF($7,'')::uuid) RETURNING id::text`,
		a.OwnerID, a.TokenID, tab, a.Binding, bill, revision, upload).Scan(&scan)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"scanId": scan, "billId": bill, "billRevision": revision, "state": "queued", "retryAfterSeconds": 2}
	if upload != "" {
		out["uploadId"] = upload
	}
	return out, nil
}
