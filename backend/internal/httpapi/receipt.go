package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"share/backend/internal/auth"
	"share/backend/internal/extraction"
	"share/backend/internal/imageconverter"
	"share/backend/internal/llm"
	"share/backend/internal/receiptprocessing"
	"share/backend/internal/receipts"
	"share/backend/internal/store"
)

const maxExtractPerSession = 5

const receiptPresignTTL = 45 * time.Second

// parseReceiptURI accepts only the two public receipt URL shapes. Only a numeric
// display version is allowed. The object key always comes from the authorized DB
// row, never from a client-controlled value.
func parseReceiptURI(raw string) (ownerID, viewToken string, ok bool) {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Fragment != "" {
		return "", "", false
	}
	if u.RawQuery != "" {
		v, e := strconv.ParseUint(strings.TrimPrefix(u.RawQuery, "v="), 10, 64)
		if e != nil || u.RawQuery != "v="+strconv.FormatUint(v, 10) {
			return "", "", false
		}
	}
	if u.IsAbs() || u.Host != "" {
		return "", "", false
	}
	const ownerPrefix = "/api/sessions/"
	const viewPrefix = "/api/view/"
	if strings.HasSuffix(u.Path, "/receipt") {
		id := strings.TrimSuffix(strings.TrimPrefix(u.Path, ownerPrefix), "/receipt")
		if strings.HasPrefix(u.Path, ownerPrefix) && id != "" && !strings.Contains(id, "/") {
			return id, "", true
		}
		token := strings.TrimSuffix(strings.TrimPrefix(u.Path, viewPrefix), "/receipt")
		if strings.HasPrefix(u.Path, viewPrefix) && token != "" && !strings.Contains(token, "/") {
			return "", token, true
		}
	}
	return "", "", false
}

func validS3ProxyURI(raw, expectedHost string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() != expectedHost || u.Port() != "" || u.Path == "" {
		return "", false
	}
	return u.RequestURI(), true
}

func receiptMethodAllowed(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

func (s *Server) handleReceiptAuthorization(w http.ResponseWriter, r *http.Request) {
	if !receiptMethodAllowed(r.Header.Get("X-Forwarded-Method")) {
		receiptAuthFailure(w)
		return
	}
	ownerID, token, ok := parseReceiptURI(r.Header.Get("X-Forwarded-Uri"))
	if !ok {
		receiptAuthFailure(w)
		return
	}
	var sess *store.BillSession
	var err error
	if ownerID != "" {
		userID, authErr := s.Auth.ExistingUserID(r.Context(), r)
		if authErr != nil {
			receiptAuthFailure(w)
			return
		}
		sess, err = s.Store.GetSession(r.Context(), ownerID, userID)
	} else {
		sess, err = s.Store.GetByViewToken(r.Context(), token)
	}
	if err != nil || sess.ReceiptImagePath == nil {
		receiptAuthFailure(w)
		return
	}
	presigner, ok := s.Receipts.(receipts.Presigner)
	if !ok {
		log.Printf("receipt authorization: presigning unavailable")
		receiptAuthFailure(w)
		return
	}
	var signed string
	if r.Header.Get("X-Forwarded-Method") == http.MethodHead {
		signed, err = presigner.PresignHead(r.Context(), *sess.ReceiptImagePath, receiptPresignTTL)
	} else {
		signed, err = presigner.PresignGet(r.Context(), *sess.ReceiptImagePath, receiptPresignTTL)
	}
	uri, valid := validS3ProxyURI(signed, s.Cfg.S3ProxyHost)
	if err != nil {
		log.Printf("receipt authorization: presign failed")
		receiptAuthFailure(w)
		return
	}
	if !valid {
		log.Printf("receipt authorization: presign URL validation failed")
		receiptAuthFailure(w)
		return
	}
	w.Header().Set("X-Share-S3-URI", uri)
	w.WriteHeader(http.StatusNoContent)
}

func receiptAuthFailure(w http.ResponseWriter) {
	// One deliberately boring response for malformed, unauthorized, missing,
	// and unavailable receipts; it must not become a bill/key oracle.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
}

func (s *Server) handleUploadReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireBillEditor(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "id")

	current, err := s.Store.GetSession(r.Context(), sessionID, userID)
	if err != nil {
		storeErrToStatus(w, err)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, receipts.MaxUploadBytes+receipts.MultipartOverhead)
	if err := r.ParseMultipartForm(receipts.MaxUploadBytes); err != nil {
		writeJSONError(w, http.StatusBadRequest, "upload too large or malformed")
		return
	}
	file, _, err := r.FormFile("receipt")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "missing 'receipt' file field")
		return
	}
	defer file.Close()

	relPath, digest, err := receipts.SaveWithDigest(r.Context(), s.Receipts, sessionID, file)
	if err != nil {
		if s.Cfg.Debug {
			log.Printf("debug: receipt upload session=%s: %v", sessionID, err)
		}
		var ce *imageconverter.Error
		status := http.StatusBadRequest
		if errors.As(err, &ce) && ce.Category == imageconverter.CategoryUnavailable {
			status = http.StatusServiceUnavailable
		}
		writeJSONError(w, status, "could not process image")
		return
	}

	expected := r.PostFormValue("billRevision")
	if expected == "" {
		expected = current.BillRevision
	}
	ctx := store.WithBillRevision(r.Context(), expected)
	revision, err := s.Store.SetReceipt(ctx, sessionID, userID, relPath, "photo", digest)
	if err != nil {
		if compensationErr := compensateReceipt(r.Context(), s.Receipts, s.Store.EnqueueReceiptDeletion, relPath); compensationErr != nil {
			log.Printf("receipt upload compensation failed session=%s: %v", sessionID, compensationErr)
		}
		storeErrToStatus(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"billRevision": revision})
}

func (s *Server) handleGetReceipt(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireBillEditor(w, r)
	if !ok {
		return
	}
	sess, err := s.Store.GetSession(r.Context(), chi.URLParam(r, "id"), userID)
	if err != nil {
		storeErrToStatus(w, err)
		return
	}
	s.serveReceipt(w, r.Context(), sess)
}

func (s *Server) serveReceipt(w http.ResponseWriter, ctx context.Context, sess *store.BillSession) {
	if sess.ReceiptImagePath == nil {
		writeJSONError(w, http.StatusNotFound, "no receipt uploaded")
		return
	}
	f, err := s.Receipts.Open(ctx, *sess.ReceiptImagePath)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSONError(w, http.StatusNotFound, "receipt not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", `inline; filename="receipt.jpg"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	_, _ = io.Copy(w, f)
}

func (s *Server) handleExtract(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireBillEditor(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "id")
	ctx := r.Context()

	sess, err := s.Store.GetSession(ctx, sessionID, userID)
	if err != nil {
		storeErrToStatus(w, err)
		return
	}
	if sess.ReceiptImagePath == nil {
		writeJSONError(w, http.StatusBadRequest, "upload a receipt first")
		return
	}

	if sess.CurrencyReview {
		writeJSONError(w, 409, "This receipt uses another currency. Enter the items and total manually in USD.")
		return
	}
	if sess.ReceiptKind != "photo" {
		writeJSONError(w, 409, "Upload a complete receipt photo to scan this bill.")
		return
	}
	expected := r.Header.Get("If-Match")
	if (s.Cfg.AgentEnabled && expected == "") || (expected != "" && expected != `"`+sess.BillRevision+`"`) {
		storeErrToStatus(w, store.ErrBillConflict)
		return
	}
	ctx = store.WithBillRevision(ctx, sess.BillRevision)
	release, err := s.claimBrowserScan(ctx, sess)
	if err != nil {
		if errors.Is(err, errScanActive) {
			writeJSONError(w, http.StatusConflict, "A scan is already running for this bill.")
			return
		}
		storeErrToStatus(w, err)
		return
	}
	defer release()
	ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)
	if s.Cfg.RateLimitsEnabled {
		if allowed, window, threshold, err := s.RL.AllowExtractPerIPDetailed(ctx, ip); err == nil && !allowed {
			writeJSONError(w, http.StatusTooManyRequests, fmt.Sprintf("Receipt scan rate limit reached: %d scans per %s", threshold, window))
			return
		}
	}

	if s.Cfg.RateLimitsEnabled {
		underCap, err := s.Store.IncrementExtractCount(ctx, sessionID, userID, maxExtractPerSession)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if !underCap {
			writeJSONError(w, http.StatusTooManyRequests, fmt.Sprintf("This bill has reached its %d-scan receipt limit", maxExtractPerSession))
			return
		}
	}

	f, err := s.Receipts.Open(ctx, *sess.ReceiptImagePath)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer f.Close()
	imageBytes, err := io.ReadAll(io.LimitReader(f, imageconverter.MaxOutputBytes+1))
	if err != nil || len(imageBytes) > imageconverter.MaxOutputBytes {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	service := receiptprocessing.Service{Cfg: s.Cfg, Store: s.Store, RL: s.RL, Extractor: s.Extractor, Receipts: s.Receipts}
	receipt, err := service.ProcessDocument(ctx, sessionID, userID, llm.ReceiptInput{Images: []llm.ReceiptImage{{Data: imageBytes, MIMEType: "image/jpeg"}}})
	if err != nil {
		var processErr *receiptprocessing.Error
		if errors.As(err, &processErr) {
			writeJSONError(w, processErr.Status, processErr.Message)
		} else {
			storeErrToStatus(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

// compensateReceipt uses independent bounded operations: a timed-out object
// delete must never prevent durable queueing of the orphan.
func compensateReceipt(parent context.Context, rs receipts.ReceiptStorage, enqueue func(context.Context, string) error, path string) error {
	deleteCtx, deleteCancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	deleteErr := rs.Delete(deleteCtx, path)
	deleteCancel()
	if deleteErr == nil {
		return nil
	}
	enqueueCtx, enqueueCancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	enqueueErr := enqueue(enqueueCtx, path)
	enqueueCancel()
	if enqueueErr != nil {
		return fmt.Errorf("delete and enqueue failed: %w", enqueueErr)
	}
	return nil
}

// formatQtyPrefix formats a quantity as a compact name prefix, e.g. "2x " or "0.5x ".
func formatQtyPrefix(qty float64) string {
	return strconv.FormatFloat(qty, 'f', -1, 64) + "x "
}

func buildAttemptTelemetry(attempts []extraction.Attempt, maxCalls int) ([]store.ExtractionAttempt, int, *int, error) {
	return receiptprocessing.BuildAttemptTelemetry(attempts, maxCalls)
}
