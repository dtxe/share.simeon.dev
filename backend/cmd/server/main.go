package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"share/backend/internal/auth"
	"share/backend/internal/cleanup"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/document"
	"share/backend/internal/email"
	"share/backend/internal/extraction"
	"share/backend/internal/extraction/baseline"
	"share/backend/internal/extraction/feedback"
	"share/backend/internal/httpapi"
	"share/backend/internal/imageconverter"
	"share/backend/internal/intake"
	"share/backend/internal/llm"
	"share/backend/internal/llm/fireworks"
	"share/backend/internal/llm/openai"
	"share/backend/internal/llm/openaicompat"
	"share/backend/internal/ratelimit"
	"share/backend/internal/receiptprocessing"
	"share/backend/internal/receipts"
	"share/backend/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if err := db.Migrate(cfg.DatabaseURL); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	ctx := context.Background()
	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer pool.Close()

	authManager, err := auth.NewManager(pool, cfg)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	limiter, err := ratelimit.New(cfg.RedisURL)
	if err != nil {
		log.Fatalf("ratelimit: %v", err)
	}
	if err := limiter.Ping(ctx); err != nil {
		log.Fatalf("ratelimit: redis ping: %v", err)
	}

	var emailProvider email.Provider
	switch cfg.EmailProvider {
	case "smtp":
		emailProvider = &email.SMTPProvider{
			Host:     cfg.SMTPHost,
			Port:     cfg.SMTPPort,
			User:     cfg.SMTPUser,
			Pass:     cfg.SMTPPass,
			From:     cfg.SMTPFrom,
			TLSMode:  cfg.SMTPTLSMode,
			AuthMode: cfg.SMTPAuthMode,
		}
	default:
		log.Fatalf("unknown EMAIL_PROVIDER %q", cfg.EmailProvider)
	}

	var llmProvider llm.Provider
	switch cfg.LLMProvider {
	case "fireworks":
		llmProvider = fireworks.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
	case "openai":
		llmProvider = openai.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
	default:
		log.Fatalf("unknown LLM_PROVIDER %q", cfg.LLMProvider)
	}

	var extractor extraction.Strategy
	switch cfg.ExtractionStrategy {
	case "baseline":
		extractor = baseline.New(llmProvider, cfg.LLMModel, cfg.LLMInputCostPer1KTokensCents, cfg.LLMOutputCostPer1KTokensCents)
	case "feedback_retry":
		llmClient := openaicompat.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
		extractor = feedback.New(llmClient, llmProvider.Name(), cfg.LLMModel, cfg.LLMInputCostPer1KTokensCents, cfg.LLMOutputCostPer1KTokensCents)
	default:
		log.Fatalf("unknown EXTRACTION_STRATEGY %q", cfg.ExtractionStrategy)
	}
	if extractor.MaxCalls() <= 0 {
		log.Fatalf("extraction strategy %q has invalid MaxCalls %d", extractor.Name(), extractor.MaxCalls())
	}
	if extractor.MaxCalls() > cfg.LLMMaxSpendPerReceiptCents/extraction.ReservationCentsPerCall {
		log.Fatalf("extraction strategy %q requires %d cents but per-receipt cap is %d cents",
			extractor.Name(), extractor.MaxCalls()*extraction.ReservationCentsPerCall, cfg.LLMMaxSpendPerReceiptCents)
	}
	st := store.New(pool)
	normalizer := imageconverter.NewClient(cfg.ImageConverterURL, time.Duration(cfg.ImageConverterTimeoutSeconds)*time.Second)
	var rs receipts.ReceiptStorage
	if cfg.ReceiptStorage == "local" {
		rs = receipts.New(cfg.UploadDir, normalizer)
	} else {
		awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
			awsconfig.WithRegion(cfg.S3Region),
			awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
				cfg.S3Credentials.AccessKey, cfg.S3Credentials.SecretKey, "",
			)),
			awsconfig.WithBaseEndpoint(cfg.S3Endpoint),
		)
		if err != nil {
			log.Fatalf("s3 config: %v", err)
		}
		client := s3.NewFromConfig(awsCfg, func(o *s3.Options) { o.UsePathStyle = false })
		rs = receipts.NewS3(client, s3.NewPresignClient(client), cfg.S3Bucket, cfg.S3Prefix, normalizer)
	}

	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	defer stopCleanup()
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		cleanup.Run(cleanupCtx, st, rs)
	}()

	var inbound http.Handler
	if cfg.EmailIntakeEnabled {
		documents := document.NewClient(cfg.DocumentRendererURL, 30*time.Second)
		processing := &receiptprocessing.Service{Cfg: cfg, Store: st, RL: limiter, Extractor: extractor, Receipts: rs}
		service := intake.New(pool, intake.Options{
			Enabled:            true,
			Recipient:          cfg.EmailIntakeRecipient,
			WebhookKey:         cfg.ForwardEmailWebhookKey,
			PreviousWebhookKey: cfg.ForwardEmailPreviousWebhookKey,
			PublicBaseURL:      cfg.PublicBaseURL,
			From:               cfg.SMTPFrom,
		}, authManager, emailProvider.(email.Sender),
			func(ctx context.Context, billID, text string, data []byte, mimeType string) (llm.ReceiptInput, string, error) {
				return document.Prepare(ctx, rs, documents, billID, text, data, mimeType)
			},
			func(ctx context.Context, billID, ownerID string, input llm.ReceiptInput) error {
				_, err := processing.ProcessDocument(ctx, billID, ownerID, input)
				return err
			})
		inbound = http.HandlerFunc(service.HandleWebhook)
		workers.Add(1)
		go func() {
			defer workers.Done()
			service.Run(cleanupCtx)
		}()
	}

	api := &httpapi.Server{
		Pool:      pool,
		Cfg:       cfg,
		Auth:      authManager,
		Email:     emailProvider,
		RL:        limiter,
		Extractor: extractor,
		Store:     st,
		Receipts:  rs,
		Inbound:   inbound,
	}
	router := httpapi.NewRouter(api)
	workers.Add(1)
	go func() {
		defer workers.Done()
		api.RunAgentReceipts(cleanupCtx)
	}()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      90 * time.Second, // covers the 60s LLM extraction call

		IdleTimeout: 120 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	<-sigCh
	stopCleanup()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-shutdownCtx.Done():
		log.Printf("shutdown: background workers exceeded deadline")
	}
}
