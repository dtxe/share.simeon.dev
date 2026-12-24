package receiptprocessing

import (
	"context"
	"errors"
	"github.com/redis/go-redis/v9"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/extraction"
	"share/backend/internal/llm"
	"share/backend/internal/ratelimit"
	"share/backend/internal/store"
)

func TestValidatedReceiptIncludesFeesOnce(t *testing.T) {
	receipt := llm.ExtractedReceipt{
		Items:         []llm.ExtractedItem{{Name: "Lunch", PriceCents: 2000, Quantity: 1}},
		SubtotalCents: 2000, FeesCents: 100, TipCents: 400,
	}
	for _, tc := range []struct{ charged, want int64 }{{2700, 2700}, {0, 2500}} {
		receipt.TotalPaidCents = tc.charged
		dishes, patch, err := validatedReceipt(receipt)
		if err != nil || len(dishes) != 1 || dishes[0].UnitPriceCents != 2000 || patch.TotalPaidCents == nil || *patch.TotalPaidCents != tc.want {
			t.Fatalf("charged=%d: dishes=%+v patch=%+v err=%v", tc.charged, dishes, patch, err)
		}
	}
	receipt.TotalPaidCents = 0
	receipt.SubtotalCents = 2200
	if _, patch, err := validatedReceipt(receipt); err != nil || patch.TotalPaidCents != nil {
		t.Fatalf("unexpected total with unreconciled fees: patch=%+v err=%v", patch, err)
	}
}

func TestValidatedReceipt(t *testing.T) {
	receipt := llm.ExtractedReceipt{RestaurantName: strings.Repeat("é", 80), Date: "2026-07-01", SubtotalCents: 1200, TipCents: 200, Items: []llm.ExtractedItem{{Name: "tea", PriceCents: 200, Quantity: 2.504}, {Name: "discount", PriceCents: -100, Quantity: 1}}}
	dishes, patch, err := validatedReceipt(receipt)
	if err != nil || len(dishes) != 2 || dishes[0].Name != "2.5x tea" || dishes[0].UnitPriceCents != 500 || dishes[1].UnitPriceCents != -100 || patch.TotalPaidCents == nil || *patch.TotalPaidCents != 1400 || len(*patch.RestaurantName) > 120 {
		t.Fatalf("dishes=%+v patch=%+v err=%v", dishes, patch, err)
	}
	for _, item := range []llm.ExtractedItem{{Name: "bad", Quantity: math.NaN()}, {Name: "bad", Quantity: math.Inf(1)}, {Name: "bad", PriceCents: 100_000_001, Quantity: 1}, {Name: strings.Repeat("x", 101), Quantity: 1}, {Name: "bad", PriceCents: 100_000_000, Quantity: 2}} {
		if _, _, err := validatedReceipt(llm.ExtractedReceipt{Items: []llm.ExtractedItem{item}}); err == nil {
			t.Errorf("accepted %+v", item)
		}
	}
	if _, _, err := validatedReceipt(llm.ExtractedReceipt{}); err == nil {
		t.Fatal("empty receipt accepted")
	}
}

type documentStrategy struct {
	calls    int
	input    llm.ReceiptInput
	invalid  bool
	currency string
	observe  func()
}

func (f *documentStrategy) Name() string  { return "document-test" }
func (f *documentStrategy) MaxCalls() int { return 3 }
func (f *documentStrategy) Run(context.Context, []byte, string) (extraction.RunResult, error) {
	panic("image API used for document")
}
func (f *documentStrategy) RunDocument(_ context.Context, input llm.ReceiptInput) (extraction.RunResult, error) {
	f.calls++
	if f.observe != nil {
		f.observe()
	}
	f.input = input
	cost := 1
	receipt := llm.ExtractedReceipt{Currency: f.currency, RestaurantName: "Tea shop", TotalPaidCents: 250, Items: []llm.ExtractedItem{{Name: "tea", PriceCents: 200, Quantity: 1}}}
	if f.invalid {
		receipt.Items[0].Quantity = math.NaN()
	}
	return extraction.RunResult{Receipt: receipt, Attempts: []extraction.Attempt{{Provider: "fake", Model: "fake", CostCents: &cost, RawJSON: []byte(`{"upstream":"exact"}`)}}}, nil
}
func TestProcessDocumentPersistsAndAccounts(t *testing.T) {
	url := os.Getenv("DOCUMENT_DATABASE_URL")
	if url == "" {
		t.Skip("set DOCUMENT_DATABASE_URL to disposable Postgres")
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
	var user string
	if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, user)
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE owner_user_id=$1`, user)
	st := store.New(pool)
	sess, err := st.CreateSession(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	strategy := &documentStrategy{}
	service := Service{Cfg: &config.Config{LLMMaxSpendPerReceiptCents: 8}, Store: st, Extractor: strategy}
	for _, input := range []llm.ReceiptInput{{Text: "tea $2"}, {Images: []llm.ReceiptImage{{Data: []byte("page1"), MIMEType: "image/jpeg"}, {Data: []byte("page2"), MIMEType: "image/jpeg"}}}} {
		if _, err := service.ProcessDocument(ctx, sess.ID, user, input); err != nil {
			t.Fatal(err)
		}
	}
	dishes, err := st.ListDishes(ctx, sess.ID, user)
	if err != nil {
		t.Fatal(err)
	}
	sess, err = st.GetSession(ctx, sess.ID, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(dishes) != 1 || dishes[0].Name != "tea" || sess.RestaurantName == nil || *sess.RestaurantName != "Tea shop" || sess.TotalPaidCents == nil || *sess.TotalPaidCents != 250 || sess.SubtotalCents != 200 || len(strategy.input.Images) != 2 {
		t.Fatalf("dishes=%+v session=%+v", dishes, sess)
	}
	var attempts, reserved, accounted int
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT r.attempt_count,r.reserved_cents,r.accounted_cost_cents,a.raw_response FROM extraction_runs r JOIN extraction_attempts a ON a.run_id=r.id WHERE r.session_id=$1 ORDER BY r.created_at DESC LIMIT 1`, sess.ID).Scan(&attempts, &reserved, &accounted, &raw); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || reserved != 6 || accounted != 1 || string(raw) != `{"upstream":"exact"}` {
		t.Fatalf("attempts=%d reserved=%d accounted=%d raw=%s", attempts, reserved, accounted, raw)
	}
	// Validation errors must preserve the previous receipt and be terminal telemetry errors.
	strategy.invalid = true
	if _, err := service.ProcessDocument(ctx, sess.ID, user, llm.ReceiptInput{Text: "invalid result"}); err == nil {
		t.Fatal("invalid receipt accepted")
	}
	after, _ := st.ListDishes(ctx, sess.ID, user)
	if len(after) != 1 || after[0].ID != dishes[0].ID {
		t.Fatal("invalid receipt mutated items")
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM extraction_runs WHERE session_id=$1 ORDER BY created_at DESC LIMIT 1`, sess.ID).Scan(&status); err != nil || status != "error" {
		t.Fatalf("status=%s err=%v", status, err)
	}
	// Bounds apply even when development rate limits are disabled.
	calls := strategy.calls
	if _, err := service.ProcessDocument(ctx, sess.ID, user, llm.ReceiptInput{Text: strings.Repeat("x", llm.MaxReceiptTextBytes+1)}); err == nil || strategy.calls != calls {
		t.Fatal("input bound bypass")
	}
	t.Run("foreign currency blocks repeated extraction", func(t *testing.T) {
		foreign, err := st.CreateSession(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		strategy := &documentStrategy{currency: "EUR"}
		svc := Service{Cfg: service.Cfg, Store: st, Extractor: strategy}
		for i := 0; i < 2; i++ {
			if _, err := svc.ProcessDocument(ctx, foreign.ID, user, llm.ReceiptInput{Text: "Tea €2"}); !errors.Is(err, ErrCurrencyReview) {
				t.Fatalf("scan %d: %v", i, err)
			}
		}
		saved, err := st.GetSession(ctx, foreign.ID, user)
		if err != nil || strategy.calls != 1 || !saved.CurrencyReview || !saved.ItemsNeedReview || !saved.TotalNeedsReview || saved.TotalPaidCents != nil || saved.RestaurantName != nil {
			t.Fatalf("currency review did not preserve manual draft: %+v %v", saved, err)
		}
	})
	// Paid admission fails closed when Redis is unavailable.
	service.RL, err = ratelimit.New("redis://127.0.0.1:1?dial_timeout=10ms&read_timeout=10ms&write_timeout=10ms&max_retries=0")
	if err != nil {
		t.Fatal(err)
	}
	service.Cfg.RateLimitsEnabled = true
	service.Cfg.LLMDailySpendCapCents = 100
	_, err = service.ProcessDocument(ctx, sess.ID, user, llm.ReceiptInput{Text: "tea"})
	var typed *Error
	if !errors.As(err, &typed) || strategy.calls != calls {
		t.Fatalf("Redis failure called extractor: %v", err)
	}
	t.Run("Redis reservation reconciliation and rejection", func(t *testing.T) {
		redisURL := os.Getenv("DOCUMENT_REDIS_URL")
		if redisURL == "" {
			t.Skip("set DOCUMENT_REDIS_URL to disposable Redis database")
		}
		limiter, err := ratelimit.New(redisURL)
		if err != nil {
			t.Fatal(err)
		}
		before, err := limiter.PeekLLMSpend(ctx)
		if err != nil {
			t.Fatal(err)
		}
		opts, err := redis.ParseURL(redisURL)
		if err != nil {
			t.Fatal(err)
		}
		rdb := redis.NewClient(opts)
		defer rdb.Close()
		// Restore only this test's known cost, not another test's reservations.
		charged := false
		defer func() {
			if charged {
				rdb.DecrBy(ctx, "rl:llm_spend:{"+time.Now().UTC().Format("2006-01-02")+"}", 1)
			}
		}()
		strategy.invalid = false
		strategy.observe = func() {
			spend, err := limiter.PeekLLMSpend(ctx)
			if err != nil || spend != before+6 {
				t.Errorf("upfront reservation=%d err=%v", spend, err)
			}
		}
		defer func() { strategy.observe = nil }()
		service.RL = limiter
		service.Cfg.LLMDailySpendCapCents = before + 100
		if _, err := service.ProcessDocument(ctx, sess.ID, user, llm.ReceiptInput{Text: "paid tea"}); err != nil {
			t.Fatal(err)
		}
		charged = true
		spend, err := limiter.PeekLLMSpend(ctx)
		if err != nil || spend != before+1 {
			t.Fatalf("reconciled spend=%d err=%v", spend, err)
		}
		var reconciled bool
		if err := pool.QueryRow(ctx, `SELECT spend_reconciled FROM extraction_runs WHERE session_id=$1 ORDER BY created_at DESC LIMIT 1`, sess.ID).Scan(&reconciled); err != nil || !reconciled {
			t.Fatalf("reconciled telemetry=%v err=%v", reconciled, err)
		}
		calls := strategy.calls
		service.Cfg.LLMDailySpendCapCents = spend + 5
		_, err = service.ProcessDocument(ctx, sess.ID, user, llm.ReceiptInput{Text: "rejected tea"})
		var typed *Error
		if !errors.As(err, &typed) || typed.Status != 503 || strategy.calls != calls {
			t.Fatalf("daily cap: err=%v calls=%d", err, strategy.calls)
		}
		after, err := limiter.PeekLLMSpend(ctx)
		if err != nil || after != spend {
			t.Fatalf("rejected spend=%d err=%v", after, err)
		}
	})

}

func TestTotalSourceAndCurrencyEvidence(t *testing.T) {
	r := llm.ExtractedReceipt{Currency: "usd", Items: []llm.ExtractedItem{{Name: "coffee", PriceCents: 300, Quantity: 1}}, SubtotalCents: 300, TipCents: 45}
	if _, patch, err := validatedReceipt(r); err != nil || patch.TotalSource != "derived" {
		t.Fatalf("derived: %+v %v", patch, err)
	}
	r.TotalPaidCents = 345
	if _, patch, err := validatedReceipt(r); err != nil || patch.TotalSource != "scanned" {
		t.Fatalf("scanned: %+v %v", patch, err)
	}
	r.Currency = "CAD"
	if dishes, patch, err := validatedReceipt(r); !errors.Is(err, ErrCurrencyReview) || len(dishes) > 0 || patch.TotalPaidCents != nil {
		t.Fatalf("foreign amounts accepted: %+v %v", patch, err)
	}
}
