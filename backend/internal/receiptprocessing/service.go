// Package receiptprocessing is the shared, transport-independent extraction pipeline.
package receiptprocessing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"share/backend/internal/config"
	"share/backend/internal/extraction"
	"share/backend/internal/llm"
	"share/backend/internal/ratelimit"
	"share/backend/internal/receipts"
	"share/backend/internal/store"
)

type Service struct {
	Cfg       *config.Config
	Store     *store.Store
	RL        *ratelimit.Limiter
	Extractor extraction.Strategy
	Receipts  receipts.ReceiptStorage
}

// Error contains a safe transport-facing message; Err must not be exposed.
type Error struct {
	Status  int
	Message string
	Err     error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

var ErrCurrencyReview = errors.New("currency review required")

type Result struct {
	Receipt llm.ExtractedReceipt
	Dishes  []store.NewDish
	Patch   store.SessionPatch
}

func (s *Service) ProcessDocument(ctx context.Context, sessionID, ownerUserID string, input llm.ReceiptInput) (llm.ExtractedReceipt, error) {
	sess, err := s.Store.GetSession(ctx, sessionID, ownerUserID)
	if err != nil {
		return llm.ExtractedReceipt{}, err
	}
	if expected := store.ExpectedBillRevision(ctx); expected != "" && expected != sess.BillRevision {
		return llm.ExtractedReceipt{}, store.ErrBillConflict
	}
	if sess.CurrencyReview {
		return llm.ExtractedReceipt{}, &Error{Status: 409, Message: "Enter USD amounts manually or replace the photo with a USD receipt", Err: ErrCurrencyReview}
	}
	result, err := s.Extract(ctx, sessionID, input)
	if errors.Is(err, ErrCurrencyReview) {
		if store.ExpectedBillRevision(ctx) == "" {
			ctx = store.WithBillRevision(ctx, sess.BillRevision)
		}
		if markErr := s.Store.MarkCurrencyReview(ctx, sessionID, ownerUserID); markErr != nil {
			return llm.ExtractedReceipt{}, markErr
		}
	}
	if err != nil {
		return llm.ExtractedReceipt{}, err
	}
	if err := s.Store.ApplyExtractedReceipt(ctx, sessionID, ownerUserID, result.Dishes, result.Patch); err != nil {
		if errors.Is(err, store.ErrBillConflict) || errors.Is(err, store.ErrNotFound) {
			return llm.ExtractedReceipt{}, err
		}
		return llm.ExtractedReceipt{}, &Error{Status: 500, Message: "extraction succeeded but saving items failed", Err: err}
	}
	s.CompressAfterCommit(sess)
	return result.Receipt, nil
}

// Extract performs paid work, validation and spend reconciliation outside a
// transaction. Its caller is responsible for checking access before the call
// and applying the result under a fresh authorization and revision lock.
func (s *Service) Extract(ctx context.Context, sessionID string, input llm.ReceiptInput) (Result, error) {
	if err := llm.ValidateReceiptInput(input); err != nil {
		return Result{}, &Error{Status: 400, Message: "invalid receipt document", Err: err}
	}
	maxCalls := s.Extractor.MaxCalls()
	if maxCalls <= 0 {
		log.Printf("extract: strategy %q returned invalid MaxCalls %d", s.Extractor.Name(), maxCalls)
		return Result{}, &Error{Status: http.StatusInternalServerError, Message: "internal error"}
	}
	if s.Cfg.RateLimitsEnabled && maxCalls > s.Cfg.LLMMaxSpendPerReceiptCents/extraction.ReservationCentsPerCall {
		return Result{}, &Error{Status: http.StatusServiceUnavailable, Message: "extraction strategy exceeds the per-receipt budget"}
	}
	reservedCents := extraction.ReservationCentsPerCall * maxCalls
	runID, err := s.Store.BeginExtractionRun(ctx, store.BeginExtractionRunInput{
		SessionID:       sessionID,
		Strategy:        s.Extractor.Name(),
		MaxCalls:        maxCalls,
		ReceiptCapCents: s.Cfg.LLMMaxSpendPerReceiptCents,
		ReservedCents:   reservedCents,
	})
	if err != nil {
		log.Printf("extract: begin telemetry session=%s: %v", sessionID, err)
		return Result{}, &Error{Status: http.StatusInternalServerError, Message: "internal error"}
	}

	var reservation *ratelimit.SpendReservation
	reserved := true
	if s.Cfg.RateLimitsEnabled {
		reservation, reserved, err = s.RL.ReserveLLMSpendDetailed(ctx, reservedCents, s.Cfg.LLMDailySpendCapCents)
		if err != nil {
			s.completeEmptyExtractionRun(runID, "error", "spend reservation failed")
			return Result{}, &Error{Status: http.StatusInternalServerError, Message: "internal error"}
		}
		if !reserved {
			s.completeEmptyExtractionRun(runID, "rejected", "daily extraction budget reached")
			return Result{}, &Error{Status: http.StatusServiceUnavailable, Message: "daily extraction budget reached, try manual entry"}
		}
	}

	extractCtx, cancel := context.WithTimeout(ctx, 60*time.Second*time.Duration(maxCalls))
	defer cancel()

	var runResult extraction.RunResult
	var runErr error
	if strategy, ok := s.Extractor.(extraction.DocumentStrategy); ok {
		runResult, runErr = strategy.RunDocument(extractCtx, input)
	} else if input.Text == "" && len(input.Images) == 1 {
		runResult, runErr = s.Extractor.Run(extractCtx, input.Images[0].Data, input.Images[0].MIMEType)
	} else {
		runErr = errors.New("strategy does not support receipt documents")
	}
	if runErr == nil && len(runResult.Attempts) == 0 {
		runErr = fmt.Errorf("strategy succeeded without reporting an attempt")
	}
	attemptRows, accountedCents, knownActualCost, contractErr := BuildAttemptTelemetry(runResult.Attempts, maxCalls)
	if contractErr != nil {
		runErr = errors.Join(runErr, contractErr)
	}
	var dishes []store.NewDish
	var patch store.SessionPatch
	if runErr == nil {
		dishes, patch, runErr = validatedReceipt(runResult.Receipt)
	}
	accountingCtx, accountingCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	reconcileErr := error(nil)
	if reservation != nil {
		_, reconcileErr = s.RL.FinalizeLLMSpend(accountingCtx, reservation, accountedCents)
	}
	if reconcileErr != nil {
		log.Printf("extract: reconcile spend run=%s: %v", runID, reconcileErr)
	}
	terminalStatus := "success"
	var runErrMsg *string
	if runErr != nil {
		terminalStatus = "error"
		msg := "extraction failed"
		runErrMsg = &msg
	}
	accountedCost := accountedCents
	telemetryErr := s.Store.CompleteExtractionRun(accountingCtx, store.CompleteExtractionRunInput{
		RunID:                runID,
		Status:               terminalStatus,
		ErrorMessage:         runErrMsg,
		SubtotalMatched:      runResult.SubtotalMatched,
		SubtotalDiffCents:    runResult.SubtotalDiffCents,
		KnownActualCostCents: knownActualCost,
		AccountedCostCents:   &accountedCost,
		ReservationAccepted:  true,
		SpendReconciled:      !s.Cfg.RateLimitsEnabled || reconcileErr == nil,
		CompletedAt:          time.Now(),
		Attempts:             attemptRows,
	})
	accountingCancel()
	if telemetryErr != nil {
		log.Printf("extract: complete telemetry run=%s: %v", runID, telemetryErr)
		return Result{}, &Error{Status: http.StatusInternalServerError, Message: "extraction telemetry failed"}
	}
	if runErr != nil {
		if s.Cfg.Debug {
			log.Printf("debug: extract session=%s strategy=%s: %v", sessionID, s.Extractor.Name(), runErr)
		}
		if errors.Is(runErr, ErrCurrencyReview) {
			return Result{}, &Error{Status: 409, Message: "Check the receipt currency and enter USD amounts manually", Err: ErrCurrencyReview}
		}
		return Result{}, &Error{Status: http.StatusBadGateway, Message: "extraction failed"}
	}

	return Result{Receipt: runResult.Receipt, Dishes: dishes, Patch: patch}, nil
}

func (s *Service) CompressAfterCommit(sess *store.BillSession) {
	sessionID, userID := sess.ID, sess.OwnerUserID
	// After a successful extraction, the LLM has already seen the full-quality
	// original. Compress asynchronously into a new object, then CAS the DB
	// pointer; the old object is deleted only through the durable queue.
	if !sess.ReceiptImageCompressed && sess.ReceiptImagePath != nil {
		go func(path string) {
			compressCtx, compressCancel := context.WithTimeout(context.Background(), 30*time.Second)
			newPath, _, _, err := s.Receipts.Compress(compressCtx, path)
			compressCancel()
			if err != nil {
				if s.Cfg.Debug {
					log.Printf("debug: compress receipt session=%s: %v", sessionID, err)
				}
				return
			}
			casCtx, casCancel := context.WithTimeout(context.Background(), 5*time.Second)
			swapped, err := s.Store.ReplaceCompressedReceipt(casCtx, sessionID, userID, path, newPath)
			casCancel()
			if err != nil {
				if compensationErr := compensateReceipt(context.Background(), s.Receipts, s.Store.EnqueueReceiptDeletion, newPath); compensationErr != nil {
					log.Printf("receipt compression compensation failed session=%s: %v", sessionID, compensationErr)
				}
				if s.Cfg.Debug {
					log.Printf("debug: replace compressed receipt session=%s: %v", sessionID, err)
				}
			} else if !swapped {
				if compensationErr := compensateReceipt(context.Background(), s.Receipts, s.Store.EnqueueReceiptDeletion, newPath); compensationErr != nil {
					log.Printf("receipt compression loser cleanup failed session=%s: %v", sessionID, compensationErr)
				}
			}
		}(*sess.ReceiptImagePath)
	}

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

func (s *Service) completeEmptyExtractionRun(runID, status, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	zero := 0
	if err := s.Store.CompleteExtractionRun(ctx, store.CompleteExtractionRunInput{
		RunID:                runID,
		Status:               status,
		ErrorMessage:         &message,
		KnownActualCostCents: &zero,
		AccountedCostCents:   &zero,
		SpendReconciled:      true,
		CompletedAt:          time.Now(),
	}); err != nil {
		log.Printf("extract: complete empty telemetry run=%s: %v", runID, err)
	}
}

func BuildAttemptTelemetry(attempts []extraction.Attempt, maxCalls int) ([]store.ExtractionAttempt, int, *int, error) {
	var contractErr error
	if len(attempts) > maxCalls {
		contractErr = fmt.Errorf("strategy reported %d attempts, MaxCalls is %d", len(attempts), maxCalls)
	}

	rows := make([]store.ExtractionAttempt, 0, len(attempts))
	accountedCents := 0
	knownActualCents := 0
	allCostsKnown := true
	maxInt := int(^uint(0) >> 1)

	for i, attempt := range attempts {
		if contractErr == nil && (attempt.Provider == "" || attempt.Model == "") {
			contractErr = fmt.Errorf("attempt %d is missing provider or model", i+1)
		}
		status := "success"
		var errMsg *string
		if attempt.Err != nil {
			status = "error"
			msg := attempt.Err.Error()
			errMsg = &msg
		}
		promptTok, completeTok := attempt.PromptTok, attempt.CompleteTok
		costCents := attempt.CostCents
		if costCents == nil || *costCents < 0 || accountedCents > maxInt-*costCents {
			if costCents != nil && *costCents < 0 && contractErr == nil {
				contractErr = fmt.Errorf("attempt %d reported a negative cost", i+1)
			}
			costCents = nil
			allCostsKnown = false
			accountedCents += extraction.ReservationCentsPerCall
		} else {
			knownActualCents += *costCents
			accountedCents += *costCents
		}
		rows = append(rows, store.ExtractionAttempt{
			Attempt:           i + 1,
			Provider:          attempt.Provider,
			Model:             attempt.Model,
			Status:            status,
			ErrorMessage:      errMsg,
			RawResponse:       attempt.RawJSON,
			PromptTokens:      &promptTok,
			CompletionTokens:  &completeTok,
			CostCents:         costCents,
			SubtotalMatched:   attempt.SubtotalMatched,
			SubtotalDiffCents: attempt.SubtotalDiffCents,
		})
	}

	if allCostsKnown {
		return rows, accountedCents, &knownActualCents, contractErr
	}
	return rows, accountedCents, nil, contractErr
}

// validatedReceipt rejects unsafe money/quantity values before any database mutation.
func validatedReceipt(receipt llm.ExtractedReceipt) ([]store.NewDish, store.SessionPatch, error) {
	const maxMoney = int64(500_000_000)
	dishes := make([]store.NewDish, 0, len(receipt.Items))
	patch := store.SessionPatch{}
	if currency := strings.TrimSpace(receipt.Currency); currency != "" && !strings.EqualFold(currency, "USD") {
		return nil, patch, ErrCurrencyReview
	}
	if len(receipt.Items) > 500 {
		return nil, patch, errors.New("too many items")
	}
	var subtotal int64
	for _, item := range receipt.Items {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 || math.IsNaN(item.Quantity) || math.IsInf(item.Quantity, 0) || math.Abs(item.Quantity) > 10000 || item.PriceCents < -100_000_000 || item.PriceCents > 100_000_000 {
			return nil, patch, errors.New("invalid item")
		}
		qty := math.Round(item.Quantity*100) / 100
		if qty <= 0 {
			qty = 1
		}
		if qty != 1 {
			name = formatQtyPrefix(qty) + name
		}
		total := math.Round(float64(item.PriceCents) * qty)
		if utf8.RuneCountInString(name) > 100 || math.Abs(total) > 100_000_000 {
			return nil, patch, errors.New("invalid line total")
		}
		subtotal += int64(total)
		if subtotal < -maxMoney || subtotal > maxMoney {
			return nil, patch, errors.New("invalid subtotal")
		}
		dishes = append(dishes, store.NewDish{Name: name, UnitPriceCents: int64(total), Source: "llm_extracted"})
	}
	if len(dishes) == 0 {
		return nil, patch, errors.New("empty receipt")
	}
	if name := strings.TrimSpace(receipt.RestaurantName); name != "" {
		if !utf8.ValidString(name) {
			return nil, patch, errors.New("invalid restaurant name")
		}
		for len(name) > 120 {
			_, n := utf8.DecodeLastRuneInString(name)
			name = name[:len(name)-n]
		}
		patch.RestaurantName = &name
	}
	if date, err := time.Parse("2006-01-02", receipt.Date); err == nil {
		patch.BillDate = &date
	}
	total := receipt.TotalPaidCents
	// Keep the existing subtotal + tip fallback. Only add fees if the
	// subtotal reconciles to purchases, so we can't count a fee twice.
	feesReconciled := receipt.FeesCents == 0 ||
		(receipt.FeesCents > 0 && receipt.FeesCents <= maxMoney && receipt.SubtotalCents == subtotal)
	if total <= 0 && feesReconciled && receipt.SubtotalCents > 0 && receipt.SubtotalCents <= maxMoney &&
		receipt.TipCents > 0 && receipt.TipCents <= maxMoney {
		total = receipt.SubtotalCents + receipt.TipCents + receipt.FeesCents
	}
	if total > 0 && total <= maxMoney {
		patch.TotalPaidCents = &total
		patch.TotalSource = "scanned"
		if receipt.TotalPaidCents <= 0 {
			patch.TotalSource = "derived"
		}
	}
	return dishes, patch, nil
}
