package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"share/backend/internal/imageconverter"
	"share/backend/internal/receipts"
	"share/backend/internal/store"
)

func (s *Server) agentReceipt(ctx context.Context, tx pgx.Tx, a agentAccess, op string, body []byte) (any, error) {
	switch op {
	case "begin_receipt_upload":
		var req struct {
			BillID string `json:"billId"`
			TabID  string `json:"tabId"`
		}
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		return beginReceiptUpload(ctx, tx, a, req.BillID, req.TabID)
	case "get_receipt_status":
		var req struct {
			UploadID string   `json:"uploadId"`
			ScanID   string   `json:"scanId"`
			Compare  []string `json:"compareUploadIds"`
		}
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		if (req.UploadID == "") == (req.ScanID == "") || len(req.Compare) > 50 || req.ScanID != "" && req.Compare != nil {
			return nil, agentError(400, "invalid_status", "Specify one uploadId or scanId. Compare at most 50 uploads.")
		}
		if req.UploadID != "" && !editUUID(req.UploadID) || req.ScanID != "" && !editUUID(req.ScanID) {
			return nil, errInvalidEdit
		}
		seen := map[string]bool{}
		for _, id := range req.Compare {
			if seen[id] || !editUUID(id) {
				return nil, errInvalidEdit
			}
			seen[id] = true
		}
		if req.ScanID != "" {
			return receiptScanStatus(ctx, tx, a, req.ScanID)
		}
		return receiptUploadStatus(ctx, tx, a, req.UploadID, req.Compare)
	case "attach_receipt":
		var req attachPhoto
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		return s.attachReceipt(ctx, tx, a, req)
	case "scan_receipt":
		var req struct {
			BillID       string `json:"billId"`
			TabID        string `json:"tabId"`
			Revision     string `json:"billRevision"`
			ReplaceItems bool   `json:"replaceItems"`
		}
		if err := agentDecode(body, &req); err != nil {
			return nil, err
		}
		tab, err := receiptTab(a, req.TabID)
		if err != nil {
			return nil, err
		}
		if req.BillID == "" || req.Revision == "" {
			return nil, agentError(400, "missing_bill", "Supply the bill ID and revision.")
		}
		ctx = store.WithBillRevision(ctx, req.Revision)
		if err := checkDestination(ctx, tx, a, tab, req.BillID); err != nil {
			return nil, err
		}
		return s.queueReceiptScan(ctx, tx, a, tab, req.BillID, req.Revision, "", req.ReplaceItems)
	}
	return nil, pgx.ErrNoRows
}

// Resolve authorization on both sides of object storage I/O. Holding the
// guest Tab or bill lock during a slow read would also delay revocation.
func (s *Server) agentPreview(ctx context.Context, a agentAccess, body []byte) (any, error) {
	var req struct {
		BillID string `json:"billId"`
		TabID  string `json:"tabId"`
	}
	if err := agentDecode(body, &req); err != nil {
		return nil, err
	}
	tab, err := receiptTab(a, req.TabID)
	if err != nil {
		return nil, err
	}
	if req.BillID == "" {
		return nil, agentError(400, "missing_bill", "Supply the bill ID.")
	}

	var path, kind string
	resolve := func(tx pgx.Tx) error {
		authorized, err := s.restoreAgent(ctx, tx, a)
		if err != nil {
			return err
		}
		if err := checkDestination(authorized, tx, a, tab, req.BillID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT receipt_image_path,receipt_kind FROM bill_sessions
                WHERE id=$1 AND owner_user_id=$2 AND receipt_image_path IS NOT NULL`,
			req.BillID, a.OwnerID).Scan(&path, &kind); err != nil {
			return err
		}
		return checkAgentExpiry(ctx, tx, a)
	}
	if err := pgx.BeginFunc(ctx, s.Pool, resolve); err != nil {
		return nil, err
	}
	original := path
	data, err := s.readAgentImage(ctx, original)
	if err != nil {
		return nil, err
	}
	if err := pgx.BeginFunc(ctx, s.Pool, resolve); err != nil {
		return nil, err
	}
	if original != path {
		return nil, agentError(409, "receipt_changed", "The receipt changed. Request a fresh preview.")
	}
	return agentImage{Data: data, Kind: kind}, nil
}

func (s *Server) readAgentImage(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	f, err := s.Receipts.Open(ctx, path)
	if err != nil {
		return nil, agentError(503, "image_unavailable", "Could not read the stored photo.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, imageconverter.MaxOutputBytes+1))
	if err != nil || len(b) > imageconverter.MaxOutputBytes || imageconverter.Detect(b) != imageconverter.JPEG {
		return nil, agentError(503, "image_unavailable", "Could not read the stored photo.")
	}
	return b, nil
}

func receiptTab(a agentAccess, tab string) (string, error) {
	if a.TabID == "" {
		return tab, nil
	}
	if tab != "" {
		return "", agentError(400, "unexpected_tab", "Guest access already specifies the Tab.")
	}
	return a.TabID, nil
}

// Lock the destination first. This also serializes appends at the Tab limit.
// An owner's optional Tab remains part of the binding after staging.
func checkDestination(ctx context.Context, tx pgx.Tx, a agentAccess, tab, bill string) error {
	if (tab != "" && !editUUID(tab)) || (bill != "" && !editUUID(bill)) {
		return errInvalidEdit
	}
	if a.TabID != "" && a.TabID != tab {
		return pgx.ErrNoRows
	}
	if tab != "" {
		if err := tx.QueryRow(ctx, `SELECT 1 FROM tabs WHERE id=$1 AND owner_user_id=$2 AND ($3::text IS NULL OR edit_token=$3) FOR UPDATE`, tab, a.OwnerID, store.GuestToken(ctx)).Scan(new(int)); err != nil {
			return err
		}
	}
	if bill == "" {
		return nil
	}
	if _, err := store.LockBill(ctx, tx, bill, a.OwnerID); err != nil {
		return err
	}
	if tab != "" {
		return tx.QueryRow(ctx, `SELECT 1 FROM tab_bills WHERE tab_id=$1 AND bill_id=$2`, tab, bill).Scan(new(int))
	}
	return nil
}

func beginReceiptUpload(ctx context.Context, tx pgx.Tx, a agentAccess, bill, tab string) (any, error) {
	tab, err := receiptTab(a, tab)
	if err != nil {
		return nil, err
	}
	if err := checkDestination(ctx, tx, a, tab, bill); err != nil {
		return nil, err
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return nil, err
	}
	ticket := "up_" + base64.RawURLEncoding.EncodeToString(buf[:])
	sum := sha256.Sum256([]byte(ticket))
	var id string
	var expires time.Time
	if a.ReplayUploadID != "" {
		// A lost response can be recovered only while the original ticket
		// is unused. Rotation never extends its ten-minute lifetime.
		err = tx.QueryRow(ctx, `UPDATE agent_receipt_uploads SET ticket_hash=$3 WHERE id=$1 AND binding=$2 AND state='waiting' AND expires_at>clock_timestamp() RETURNING id::text,expires_at`, a.ReplayUploadID, a.Binding, sum[:]).Scan(&id, &expires)
		if errors.Is(err, pgx.ErrNoRows) {
			return receiptUploadStatus(ctx, tx, a, a.ReplayUploadID, nil)
		}
	} else {
		// Reserve the maximum normalized output until the real size is known.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(90625,1)`); err != nil {
			return nil, err
		}
		var space bool
		err = tx.QueryRow(ctx, `SELECT count(*)<512 AND count(*) FILTER (WHERE owner_id=$1)<32
            AND COALESCE(sum(COALESCE(size_bytes,$2)),0)+$2<=2147483648
            AND COALESCE(sum(COALESCE(size_bytes,$2)) FILTER (WHERE owner_id=$1),0)+$2<=268435456
            FROM agent_receipt_uploads u WHERE state IN ('waiting','receiving','ready')
              OR (state IN ('expired','failed') AND EXISTS (SELECT FROM receipt_deletion_queue q WHERE q.path=u.path))`, a.OwnerID, imageconverter.MaxOutputBytes).Scan(&space)
		if err != nil {
			return nil, err
		}
		if !space {
			return nil, agentError(429, "upload_capacity", "Attach or wait for outstanding photos to expire.")
		}
		fresh := bill == ""
		if fresh {
			bill = uuid.NewString()
		}
		err = tx.QueryRow(ctx, `INSERT INTO agent_receipt_uploads(owner_id,token_id,tab_id,binding,bill_id,new_bill,ticket_hash)
            VALUES($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,$6,$7) RETURNING id::text,expires_at`, a.OwnerID, a.TokenID, tab, a.Binding, bill, fresh, sum[:]).Scan(&id, &expires)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"uploadId": id, "state": "waiting", "uploadToken": ticket, "expiresAt": expires, "maxBytes": receipts.MaxUploadBytes, "formats": []string{"jpeg", "png", "webp", "heic", "heif", "avif"}}, nil
}

type receiptDestination struct {
	access    agentAccess
	tab, bill string
	newBill   bool
}

func (d receiptDestination) target() string {
	if d.newBill {
		return ""
	}
	return d.bill
}

func (s *Server) restoreReceipt(ctx context.Context, tx pgx.Tx, d receiptDestination) (context.Context, error) {
	a := d.access
	a.Access = "manage"
	if a.TokenID == "" {
		a.TabID = d.tab
	}
	ctx, err := s.restoreAgent(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	if a.TokenID != "" {
		if err := tx.QueryRow(ctx, `SELECT 1 FROM agent_tokens WHERE id=$1 AND user_id=$2 AND access='manage' AND revoked_at IS NULL AND expires_at>clock_timestamp()`, a.TokenID, a.OwnerID).Scan(new(int)); err != nil {
			return nil, err
		}
	}
	return ctx, checkDestination(ctx, tx, a, d.tab, d.target())
}

func ticketExpired() error {
	return agentError(410, "upload_expired", "This upload ticket expired or was used. Check its status.")
}

func (s *Server) agentUpload(r *http.Request, ticket string) (any, error) {
	if len(ticket) != 46 || !strings.HasPrefix(ticket, "up_") {
		return nil, errAgentAccess
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	sum := sha256.Sum256([]byte(ticket))
	var id, path string
	var d receiptDestination
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id::text,owner_id::text,COALESCE(token_id::text,''),COALESCE(tab_id::text,''),binding,bill_id::text,new_bill
            FROM agent_receipt_uploads WHERE ticket_hash=$1 AND state='waiting' AND expires_at>clock_timestamp()`, sum[:]).Scan(&id, &d.access.OwnerID, &d.access.TokenID, &d.tab, &d.access.Binding, &d.bill, &d.newBill)
		if errors.Is(err, pgx.ErrNoRows) {
			return ticketExpired()
		}
		if err != nil {
			return err
		}
		if _, err = s.restoreReceipt(ctx, tx, d); err != nil {
			return ticketExpired()
		}
		path, err = receipts.AllocatePath(d.bill)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE agent_receipt_uploads SET state='receiving',ticket_hash=NULL,path=$2,write_until=clock_timestamp()+interval '2 minutes'
            WHERE ticket_hash=$1 AND state='waiting' AND expires_at>clock_timestamp()`, sum[:], path)
		if err == nil && tag.RowsAffected() == 0 {
			return ticketExpired()
		}
		if err != nil {
			return err
		}
		return checkAgentExpiry(ctx, tx, d.access)
	})
	if err != nil {
		return nil, err
	}
	// Commit the claim and the generated path before reading untrusted bytes.
	// A crash, late writer or cancellation will leave a recoverable path.
	code := "upload_failed"
	defer func() {
		if code == "" {
			return
		}
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		// Never delete a ready object following an ambiguous COMMIT result.
		_, _ = s.Pool.Exec(cleanup, `WITH failed AS (
            UPDATE agent_receipt_uploads SET state='failed',error_code=$2 WHERE id=$1 AND state IN ('receiving','expired') RETURNING path)
            INSERT INTO receipt_deletion_queue(path) SELECT path FROM failed ON CONFLICT(path) DO NOTHING`, id, code)
	}()
	data, err := io.ReadAll(io.LimitReader(r.Body, receipts.MaxUploadBytes+1))
	if err != nil {
		return nil, agentError(400, code, "Could not read the receipt photo.")
	}
	if len(data) > receipts.MaxUploadBytes {
		code = "upload_too_large"
		return nil, agentError(413, code, "Upload a photo of at most 10 MiB.")
	}
	unsupported := func() error {
		code = "unsupported_format"
		return agentError(415, code, "Upload a receipt photo or enter the items manually.")
	}
	if imageconverter.Detect(data) == imageconverter.Invalid {
		return nil, unsupported()
	}
	digest, size, err := receipts.SaveAt(ctx, s.Receipts, path, bytes.NewReader(data))
	if err != nil {
		var ce *imageconverter.Error
		if errors.As(err, &ce) && ce.Category == imageconverter.CategoryInvalid {
			return nil, unsupported()
		}
		return nil, agentError(503, code, "Could not stage the receipt photo.")
	}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.restoreReceipt(ctx, tx, d); err != nil {
			return ticketExpired()
		}
		tag, err := tx.Exec(ctx, `UPDATE agent_receipt_uploads SET state='ready',photo_digest=$3,size_bytes=$4,expires_at=clock_timestamp()+interval '30 minutes'
            WHERE id=$1 AND path=$2 AND state='receiving' AND write_until>clock_timestamp() AND expires_at>clock_timestamp()`, id, path, digest, size)
		if err == nil && tag.RowsAffected() == 0 {
			return ticketExpired()
		}
		if err != nil {
			return err
		}
		return checkAgentExpiry(ctx, tx, d.access)
	})
	if err != nil {
		return nil, err
	}
	code = ""
	return map[string]any{"uploadId": id, "state": "ready"}, nil
}
