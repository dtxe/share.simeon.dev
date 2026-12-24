package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/extraction"
	"share/backend/internal/llm"
	"share/backend/internal/receipts"
	"share/backend/internal/store"
)

type agentTestConverter struct{}

func (agentTestConverter) Normalize(_ context.Context, r io.Reader) ([]byte, error) {
	img, err := jpeg.Decode(r)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = jpeg.Encode(&b, img, nil)
	return b.Bytes(), err
}

type agentTestStorage struct{ *receipts.LocalStorage }

func (agentTestStorage) Compress(context.Context, string) (string, int, int, error) {
	return "", 0, 0, errors.New("skip asynchronous compression in test")
}

type replacingStorage struct {
	agentTestStorage
	replace func()
}

func (r replacingStorage) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	f, err := r.agentTestStorage.Open(ctx, path)
	if err == nil {
		r.replace()
	}
	return f, err
}

type agentTestScanner struct {
	calls    int
	currency string
	during   func()
}

func (*agentTestScanner) Name() string  { return "agent_test" }
func (*agentTestScanner) MaxCalls() int { return 1 }
func (f *agentTestScanner) Run(context.Context, []byte, string) (extraction.RunResult, error) {
	f.calls++
	if f.during != nil {
		f.during()
	}
	return extraction.RunResult{Receipt: llm.ExtractedReceipt{Currency: f.currency, SubtotalCents: 400, TipCents: 50,
		Items: []llm.ExtractedItem{{Name: "Tea", PriceCents: 200, Quantity: 2}}},
		Attempts: []extraction.Attempt{{Provider: "fake", Model: "fake"}}}, nil
}

func TestAgentReceiptLifecycle(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var owner, tab string
	var tokenBytes [32]byte
	rand.Read(tokenBytes[:])
	token := "te_" + base64.RawURLEncoding.EncodeToString(tokenBytes[:])
	if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM tabs WHERE owner_user_id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM agent_receipt_uploads WHERE owner_id=$1`, owner)
	defer pool.Exec(ctx, `DELETE FROM receipt_deletion_queue WHERE split_part(path,'/',1) IN (SELECT bill_id::text FROM agent_receipt_uploads WHERE owner_id=$1)`, owner)
	if err := pool.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title,edit_token) VALUES($1,'Weekend',$2) RETURNING id::text`, owner, token).Scan(&tab); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{AgentEnabled: true, PublicBaseURL: "https://share.test", LLMAPIKey: "fake", LLMMaxSpendPerReceiptCents: 8}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	scanner := &agentTestScanner{}
	s := &Server{Pool: pool, Store: store.New(pool), Cfg: cfg, Auth: manager, Receipts: agentTestStorage{receipts.New(t.TempDir(), agentTestConverter{})}, Extractor: scanner}
	router := NewRouter(s)
	type obj = map[string]any
	call := func(op, auth string, input any, want int) obj {
		t.Helper()
		b, raw := input.([]byte)
		if !raw {
			b, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest("POST", "https://share.test/api/agent/v1/"+op, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if raw {
			r.Header.Set("Content-Type", "application/octet-stream")
			r.ContentLength = -1
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d, want %d", op, w.Code, want)
		}
		if op == "get_receipt_image" && want == 200 {
			if w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Share-Receipt-Kind") != "photo" {
				t.Fatal("missing JPEG preview headers")
			}
			if _, err := jpeg.Decode(w.Body); err != nil {
				t.Fatal(err)
			}
			return nil
		}
		var out obj
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		return out
	}
	guest := call("open_tab", "", obj{"editUrl": cfg.PublicBaseURL + "/edit/" + token}, 200)["tabRef"].(string)
	account, secret, err := s.Store.CreateAgentToken(ctx, owner, "test", "manage", false, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ownerRef := call("open_account", secret, obj{}, 200)["accountRef"].(string)
	defer pool.Exec(ctx, `DELETE FROM agent_requests WHERE binding IN ($1,$2)`, agentBinding(token), agentBinding(account.ID))

	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	begin := func(ref, bill string) obj {
		t.Helper()
		return call("begin_receipt_upload", ref, obj{"requestId": uuid.NewString(), "billId": bill}, 201)
	}
	stage := func(ref, bill string) string {
		t.Helper()
		ticket := begin(ref, bill)
		uploaded := call("upload_receipt_file", ticket["uploadToken"].(string), jpg.Bytes(), 200)
		if uploaded["state"] != "ready" || len(uploaded) != 2 {
			t.Fatal("ticket returned bill information")
		}
		return ticket["uploadId"].(string)
	}
	scanOnce := func(ref string, id any, state string) obj {
		t.Helper()
		if err := s.runReceiptScan(ctx); err != nil {
			t.Fatal(err)
		}
		status := call("get_receipt_status", ref, obj{"scanId": id}, 200)
		if status["state"] != state {
			t.Fatalf("scan status %v, want %s", status["state"], state)
		}
		return status
	}

	req := obj{"requestId": uuid.NewString()}
	lost := call("begin_receipt_upload", guest, req, 201)
	rotated := call("begin_receipt_upload", guest, req, 201)
	if lost["uploadId"] != rotated["uploadId"] || lost["uploadToken"] == rotated["uploadToken"] {
		t.Fatal("waiting ticket replay")
	}
	call("upload_receipt_file", guest, jpg.Bytes(), 401)
	call("upload_receipt_file", lost["uploadToken"].(string), jpg.Bytes(), 410)
	pdf := call("upload_receipt_file", rotated["uploadToken"].(string), []byte("%PDF-1.7"), 415)
	if pdf["code"] != "unsupported_format" {
		t.Fatal("incorrect PDF error")
	}
	call("upload_receipt_file", rotated["uploadToken"].(string), jpg.Bytes(), 410)
	call("upload_receipt_file", begin(guest, "")["uploadToken"].(string), make([]byte, receipts.MaxUploadBytes+1), 413)
	first, second := stage(guest, ""), stage(guest, "")
	if list, err := s.Store.ListSessionsByOwner(ctx, owner); err != nil || len(list) > 0 {
		t.Fatal("staging created a bill")
	}
	status := call("get_receipt_status", guest, obj{"uploadId": first, "compareUploadIds": []string{first, second}}, 200)
	if ids := status["duplicateUploadIds"].([]any); len(ids) != 1 || ids[0] != second {
		t.Fatal("incorrect staged matches")
	}
	call("get_receipt_status", ownerRef, obj{"uploadId": first}, 404)
	attach := obj{"requestId": uuid.NewString(), "uploadId": first}
	queued := call("attach_receipt", guest, attach, 202)
	bill := queued["billId"].(string)
	billInfo := func(ref string) obj {
		return call("get_bill", ref, obj{"billId": bill}, 200)
	}
	if info := billInfo(ownerRef); info["canRescan"] != false || info["scanStatus"] != "none" {
		t.Fatal("another credential can rescan or read a private job")
	}
	if replay := call("attach_receipt", guest, attach, 202); replay["scanId"] != queued["scanId"] {
		t.Fatal("scan replay created a new job")
	}
	call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": queued["billRevision"]}, 409)
	before, err := s.Store.GetSession(ctx, bill, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.claimBrowserScan(ctx, before); !errors.Is(err, errScanActive) {
		t.Fatalf("browser admitted beside queued job: %v", err)
	}
	scan := scanOnce(guest, queued["scanId"], "succeeded")
	if scan["savedTotalPaidCents"] != float64(450) || scanner.calls != 1 {
		t.Fatal("unexpected extraction")
	}
	call("get_receipt_image", guest, obj{"billId": bill}, 200)
	call("get_receipt_status", ownerRef, obj{"scanId": queued["scanId"]}, 404)
	call("attach_receipt", guest, obj{"requestId": uuid.NewString(), "uploadId": second, "scan": false}, 409)
	matches := call("get_receipt_status", guest, obj{"uploadId": second}, 200)["duplicateBillIds"].([]any)
	if len(matches) != 1 || matches[0] != bill {
		t.Fatal("missing attached duplicate")
	}

	if _, err := pool.Exec(ctx, `UPDATE bill_sessions SET total_paid_cents=777,total_source='entered' WHERE id=$1`, bill); err != nil {
		t.Fatal(err)
	}
	current := func() *store.BillSession {
		t.Helper()
		b, err := s.Store.GetSession(ctx, bill, owner)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := current()
	release, err := s.claimBrowserScan(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": b.BillRevision, "replaceItems": true}, 409)
	release()
	replacement := stage(guest, bill)
	replace := obj{"requestId": uuid.NewString(), "uploadId": replacement, "billRevision": b.BillRevision}
	call("attach_receipt", guest, replace, 409)
	replace["replacePhoto"] = true
	call("attach_receipt", guest, replace, 409)
	if current().BillRevision != b.BillRevision {
		t.Fatal("rejected replacement changed bill")
	}
	replace["replaceItems"] = true
	replacementJob := call("attach_receipt", guest, replace, 202)
	result := scanOnce(guest, replacementJob["scanId"], "succeeded")
	b = current()
	if result["savedTotalPaidCents"] != float64(777) || result["extractedTotalPaidCents"] != float64(450) || !b.TotalNeedsReview || b.ItemsNeedReview || b.TotalSource != "entered" {
		t.Fatal("replacement lost total provenance")
	}

	rescan := func() any {
		t.Helper()
		return call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": current().BillRevision, "replaceItems": true}, 202)["scanId"]
	}
	scanner.currency = "EUR"
	foreignScan := rescan()
	if scanOnce(guest, foreignScan, "failed")["code"] != "currency_review" || !current().ItemsNeedReview {
		t.Fatal("missing currency review")
	}
	scanner.currency = ""
	if _, err := pool.Exec(ctx, `UPDATE agent_receipt_scans SET created_at=now()-interval '26 hours' WHERE id=$1`, foreignScan); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanupAgentReceipts(ctx); err != nil {
		t.Fatal(err)
	}
	if info := billInfo(ownerRef); info["currencyReview"] != true || info["canRescan"] != false {
		t.Fatal("currency review lost after job cleanup")
	}
	if blocked := call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": current().BillRevision, "replaceItems": true}, 409); blocked["code"] != "currency_review" {
		t.Fatal("currency check did not block rescan")
	}
	replaceManual := func() {
		id := stage(guest, bill)
		call("attach_receipt", guest, obj{"requestId": uuid.NewString(), "billRevision": current().BillRevision,
			"uploadId": id, "replacePhoto": true, "scan": false}, 200)
	}
	replaceManual()
	if info := billInfo(guest); info["currencyReview"] != true || info["scanStatus"] != "none" {
		t.Fatal("an identical re-upload bypassed currency review or inherited old job status")
	}
	original := jpg
	jpg = bytes.Buffer{}
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 9, 9)), nil); err != nil {
		t.Fatal(err)
	}
	replaceManual()
	if info := billInfo(guest); info["currencyReview"] != false || info["canRescan"] != true {
		t.Fatal("a different photo inherited currency review")
	}
	jpg = original
	replaceManual()
	scanner.during = func() {
		if _, err := pool.Exec(ctx, `UPDATE bill_sessions SET title='Concurrent edit' WHERE id=$1`, bill); err != nil {
			t.Fatal(err)
		}
	}
	if scanOnce(guest, rescan(), "conflicted")["code"] != "bill_changed" || !current().ItemsNeedReview {
		t.Fatal("stale extraction saved")
	}
	scanner.during = nil

	// Simulate a crash after a paid call but before completion. Recovery
	// must request manual review and never repeat the uncertain charge.
	interrupted := rescan()
	calls := scanner.calls
	if _, err := pool.Exec(ctx, `UPDATE agent_receipt_scans SET state='running',lease_until=now()-interval '1 second' WHERE id=$1`, interrupted); err != nil {
		t.Fatal(err)
	}
	if err := s.cleanupAgentReceipts(ctx); err != nil {
		t.Fatal(err)
	}
	if scanOnce(guest, interrupted, "manual_review")["code"] != "scan_interrupted" || scanner.calls != calls {
		t.Fatal("interrupted provider charge was replayed")
	}
	cfg.LLMAPIKey = ""
	if info := billInfo(guest); info["canRescan"] != false {
		t.Fatal("unconfigured extractor offered a scan")
	}
	call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": current().BillRevision, "replaceItems": true}, 503)
	cfg.LLMAPIKey = "fake"
	cfg.RateLimitsEnabled = true
	if _, err := pool.Exec(ctx, `UPDATE bill_sessions SET extract_count=5 WHERE id=$1`, bill); err != nil {
		t.Fatal(err)
	}
	// Check the bill cap before touching the shared Redis IP limits.
	capBody, _ := json.Marshal(obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": current().BillRevision, "replaceItems": true})
	capRequest := httptest.NewRequest("POST", "https://share.test/api/agent/v1/scan_receipt", bytes.NewReader(capBody))
	capRequest.Header.Set("Content-Type", "application/json")
	capRequest.Header.Set("Authorization", "Bearer "+guest)
	if _, err := s.runAgent(capRequest, "scan_receipt", "127.0.0.1"); err == nil || err.Error() != "bill_scan_limit" {
		t.Fatalf("cap error: %v", err)
	}
	cfg.RateLimitsEnabled = false

	private := stage(ownerRef, "")
	call("get_receipt_status", guest, obj{"uploadId": second, "compareUploadIds": []string{private}}, 404)
	ownerBill := call("attach_receipt", ownerRef, obj{"requestId": uuid.NewString(), "uploadId": private, "scan": false, "reviewedDuplicateIds": matches}, 200)
	call("attach_receipt", guest, obj{"requestId": uuid.NewString(), "uploadId": second, "scan": false, "reviewedDuplicateIds": matches}, 200)
	pending := begin(ownerRef, "")
	ownerScan := call("scan_receipt", ownerRef, obj{"requestId": uuid.NewString(), "billId": ownerBill["billId"], "billRevision": ownerBill["billRevision"]}, 202)
	scanner.during = func() {
		if err := s.Store.RevokeAgentToken(ctx, owner, account.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.runReceiptScan(ctx); err != nil {
		t.Fatal(err)
	}
	scanner.during = nil
	var conflicted bool
	if err := pool.QueryRow(ctx, `SELECT state='conflicted' AND NOT EXISTS(SELECT FROM dishes WHERE session_id=bill_id) FROM agent_receipt_scans WHERE id=$1`, ownerScan["scanId"]).Scan(&conflicted); err != nil || !conflicted {
		t.Fatalf("revoked scan persisted: %v", err)
	}
	call("get_receipt_status", ownerRef, obj{"scanId": ownerScan["scanId"]}, 401)
	call("upload_receipt_file", pending["uploadToken"].(string), jpg.Bytes(), 410)
	// Revocation and replacement must be possible while the image is read.
	// The second check must suppress the previously authorized bytes.
	storage := s.Receipts.(agentTestStorage)
	s.Receipts = replacingStorage{storage, func() {
		editCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if _, err := pool.Exec(editCtx, `UPDATE bill_sessions SET receipt_image_path='new/photo.jpg' WHERE id=$1`, bill); err != nil {
			t.Fatal(err)
		}
	}}
	call("get_receipt_image", guest, obj{"billId": bill}, 409)
	s.Receipts = storage
	if _, err := pool.Exec(ctx, `UPDATE bill_sessions SET receipt_kind='pdf_preview' WHERE id=$1`, bill); err != nil {
		t.Fatal(err)
	}
	call("scan_receipt", guest, obj{"requestId": uuid.NewString(), "billId": bill, "billRevision": current().BillRevision, "replaceItems": true}, 415)
	expired := stage(guest, "")
	if _, err := pool.Exec(ctx, `UPDATE agent_receipt_uploads SET expires_at=now()-interval '1 minute' WHERE id=$1`, expired); err != nil {
		t.Fatal(err)
	}
	// Identical photos submitted at once may both be staged. Only one can
	// publish based on the same reviewed set of existing matches.
	pair := []string{stage(guest, ""), stage(guest, "")}
	reviewed := call("get_receipt_status", guest, obj{"uploadId": pair[0]}, 200)["duplicateBillIds"]
	codes := make(chan int, 2)
	for _, id := range pair {
		payload, err := json.Marshal(obj{"requestId": uuid.NewString(), "uploadId": id, "scan": false, "reviewedDuplicateIds": reviewed})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			r := httptest.NewRequest("POST", "https://share.test/api/agent/v1/attach_receipt", bytes.NewReader(payload))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer "+guest)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	firstCode, secondCode := <-codes, <-codes
	if !((firstCode == 200 && secondCode == 409) || (firstCode == 409 && secondCode == 200)) {
		t.Fatalf("concurrent duplicate results %d %d", firstCode, secondCode)
	}
	abandoned := begin(guest, "")
	if _, err := pool.Exec(ctx, `UPDATE agent_receipt_uploads SET state='receiving',ticket_hash=NULL,path=bill_id::text||'/lost.jpg',write_until=now()-interval '1 second' WHERE id=$1`, abandoned["uploadId"]); err != nil {
		t.Fatal(err)
	}
	cfg.AgentEnabled = false
	if err := s.cleanupAgentReceipts(ctx); err != nil {
		t.Fatal(err)
	}
	var deleted int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM agent_receipt_uploads u JOIN receipt_deletion_queue q ON u.path=q.path WHERE u.id IN ($1,$2) AND u.state='expired'`, expired, abandoned["uploadId"]).Scan(&deleted); err != nil || deleted != 2 {
		t.Fatalf("abandoned photo was not queued: %v", err)
	}
}
