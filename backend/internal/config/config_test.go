package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMigrationBuildsDatabaseURL(t *testing.T) {
	setMigrationEnv(t)
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_USER", "user name")
	t.Setenv("DB_PASSWORD", "p@ss")
	t.Setenv("DB_NAME", "share")
	t.Setenv("DB_HOST", "db")
	c, err := LoadMigration()
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != "postgres://user+name:p%40ss@db:5432/share?sslmode=disable" {
		t.Fatalf("DatabaseURL = %q", c.DatabaseURL)
	}
}

func TestLoadMigrationCredentialFile(t *testing.T) {
	setMigrationEnv(t)
	f := filepath.Join(t.TempDir(), "credentials.json")
	if err := os.WriteFile(f, []byte(`{"userName":"u","accessKey":"a","secretKey":"s"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("S3_CREDENTIALS_FILE", f)
	c, err := LoadMigration()
	if err != nil {
		t.Fatal(err)
	}
	if c.S3Credentials.SecretKey != "s" {
		t.Fatal("credentials were not loaded")
	}
}

func TestLoadMigrationCredentialFileUnreadable(t *testing.T) {
	setMigrationEnv(t)
	t.Setenv("S3_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "missing"))
	if _, err := LoadMigration(); err == nil || !strings.Contains(err.Error(), "S3_CREDENTIALS_FILE") {
		t.Fatalf("error = %v", err)
	}
}

func setMigrationEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"DATABASE_URL", "DB_USER", "DB_PASSWORD", "DB_NAME", "DB_HOST", "DB_PORT", "S3_CREDENTIALS", "S3_CREDENTIALS_FILE"} {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://user:pass@db/share")
	t.Setenv("S3_CREDENTIALS", `{"userName":"u","accessKey":"a","secretKey":"s"}`)
}

func TestAgentPublicOrigin(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("AGENT_ENABLED", "true")
	for _, base := range []string{"http://share.example", "https://share.example/api", "https://user@share.example", "https://share.example?x"} {
		t.Setenv("PUBLIC_BASE_URL", base)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
			t.Errorf("accepted invalid guide origin %q: %v", base, err)
		}
	}
	for _, base := range []string{"https://share.example", "http://127.0.0.1:5173"} {
		t.Setenv("PUBLIC_BASE_URL", base+"/")
		if cfg, err := Load(); err != nil || cfg.PublicBaseURL != base {
			t.Errorf("cannot use guide origin %q: %v", base, err)
		}
	}
}

func TestLoadDefaultsToKimiK2P7Pricing(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.LLMModel != defaultLLMModel {
		t.Fatalf("LLMModel = %q, want %q", cfg.LLMModel, defaultLLMModel)
	}
	if cfg.LLMInputCostPer1KTokensCents != 0.095 || cfg.LLMOutputCostPer1KTokensCents != 0.4 {
		t.Fatalf("LLM costs = input %v output %v, want input 0.095 output 0.4",
			cfg.LLMInputCostPer1KTokensCents, cfg.LLMOutputCostPer1KTokensCents)
	}
}

func TestLoadRateLimitsEnabledDefaultsTrue(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RATE_LIMITS_ENABLED", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RateLimitsEnabled {
		t.Fatal("RateLimitsEnabled defaulted to false")
	}
}

func TestLoadRateLimitsEnabledCanBeDisabled(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RATE_LIMITS_ENABLED", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimitsEnabled {
		t.Fatal("RateLimitsEnabled remained true")
	}
}

func TestLoadUsesSupportedModelPricing(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("LLM_MODEL", "accounts/fireworks/models/kimi-k2p7-code")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.LLMInputCostPer1KTokensCents != 0.095 || cfg.LLMOutputCostPer1KTokensCents != 0.4 {
		t.Fatalf("LLM costs = input %v output %v, want input 0.095 output 0.4",
			cfg.LLMInputCostPer1KTokensCents, cfg.LLMOutputCostPer1KTokensCents)
	}
}

func TestLoadAllowsCustomPricingForUnsupportedModel(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("LLM_MODEL", "accounts/example/models/custom")
	t.Setenv("LLM_INPUT_COST_PER_1K_TOKENS_CENTS", "1.5")
	t.Setenv("LLM_OUTPUT_COST_PER_1K_TOKENS_CENTS", "2.5")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.LLMInputCostPer1KTokensCents != 1.5 || cfg.LLMOutputCostPer1KTokensCents != 2.5 {
		t.Fatalf("LLM costs = input %v output %v, want input 1.5 output 2.5",
			cfg.LLMInputCostPer1KTokensCents, cfg.LLMOutputCostPer1KTokensCents)
	}
}

func TestLoadRejectsUnsupportedModelWithoutPricing(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("LLM_MODEL", "accounts/example/models/custom")

	_, err := Load()
	if err == nil {
		t.Fatal("expected unsupported model without explicit pricing to fail")
	}
	if !strings.Contains(err.Error(), "has no built-in pricing") {
		t.Fatalf("error = %q, want no built-in pricing", err.Error())
	}
}

func TestLoadRequiresInputAndOutputPricingTogether(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("LLM_INPUT_COST_PER_1K_TOKENS_CENTS", "1.5")

	_, err := Load()
	if err == nil {
		t.Fatal("expected partial explicit pricing to fail")
	}
	if !strings.Contains(err.Error(), "must be set together") {
		t.Fatalf("error = %q, want must be set together", err.Error())
	}
}

func TestLoadDefaultsReceiptSpendCap(t *testing.T) {
	setRequiredEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LLMMaxSpendPerReceiptCents != 8 {
		t.Fatalf("LLMMaxSpendPerReceiptCents = %d, want 8", cfg.LLMMaxSpendPerReceiptCents)
	}
}

func TestLoadRejectsNonPositiveReceiptSpendCap(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("LLM_MAX_SPEND_PER_RECEIPT_CENTS", "0")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "LLM_MAX_SPEND_PER_RECEIPT_CENTS must be positive") {
		t.Fatalf("Load error = %v, want positive receipt spend cap error", err)
	}
}

func TestParseS3CredentialsRequiresExactFields(t *testing.T) {
	got, err := ParseS3Credentials(`{"userName":"u","accessKey":"a","secretKey":"s"}`)
	if err != nil || got.AccessKey != "a" {
		t.Fatalf("ParseS3Credentials = %#v, %v", got, err)
	}
	if _, err := ParseS3Credentials(`{"userName":"u","accessKey":"a"}`); err == nil {
		t.Fatal("expected missing secretKey error")
	}
	if _, err := ParseS3Credentials(`{"userName":"u","accessKey":"a","secretKey":"s","extra":"x"}`); err == nil {
		t.Fatal("expected unknown field error")
	}
	if _, err := ParseS3Credentials(`{"userName":"u","accessKey":"a","secretKey":"s"} {}`); err == nil {
		t.Fatal("expected trailing JSON error")
	}
}

func TestLoadRejectsInvalidS3Endpoint(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RECEIPT_STORAGE", "s3")
	t.Setenv("S3_CREDENTIALS", `{"userName":"u","accessKey":"a","secretKey":"s"}`)
	t.Setenv("S3_ENDPOINT", "http://localhost:9000")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HTTPS URL") {
		t.Fatalf("Load error = %v", err)
	}
}

func TestS3ValidationBothLoaders(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		proxy    string
		prefix   string
	}{
		{name: "proxy mismatch", endpoint: "https://s3.example.com", proxy: "other.s3.example.com", prefix: "receipts"},
		{name: "endpoint path", endpoint: "https://s3.example.com/api", proxy: "bucket.s3.example.com", prefix: "receipts"},
		{name: "endpoint query", endpoint: "https://s3.example.com?x=1", proxy: "bucket.s3.example.com", prefix: "receipts"},
		{name: "endpoint port", endpoint: "https://s3.example.com:443", proxy: "bucket.s3.example.com", prefix: "receipts"},
		{name: "unsafe prefix", endpoint: "https://s3.example.com", proxy: "bucket.s3.example.com", prefix: "receipts//private"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" Load", func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("RECEIPT_STORAGE", "s3")
			t.Setenv("S3_CREDENTIALS", `{"userName":"u","accessKey":"a","secretKey":"s"}`)
			t.Setenv("S3_ENDPOINT", tc.endpoint)
			t.Setenv("S3_BUCKET", "bucket")
			t.Setenv("S3_PROXY_HOST", tc.proxy)
			t.Setenv("S3_PREFIX", tc.prefix)
			if _, err := Load(); err == nil {
				t.Fatal("Load accepted invalid S3 configuration")
			}
		})
		t.Run(tc.name+" LoadMigration", func(t *testing.T) {
			setMigrationEnv(t)
			t.Setenv("S3_ENDPOINT", tc.endpoint)
			t.Setenv("S3_BUCKET", "bucket")
			t.Setenv("S3_PROXY_HOST", tc.proxy)
			t.Setenv("S3_PREFIX", tc.prefix)
			if _, err := LoadMigration(); err == nil {
				t.Fatal("LoadMigration accepted invalid S3 configuration")
			}
		})
	}
}

func setRequiredEnv(t *testing.T) {
	t.Helper()

	t.Setenv("DATABASE_URL", "postgres://share_app:password@localhost:5432/share?sslmode=disable")
	t.Setenv("RECEIPT_STORAGE", "local")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("EMAIL_OTP_ENABLED", "false")
	t.Setenv("LLM_MODEL", "")
	t.Setenv("LLM_MODEL_FILE", "")
	t.Setenv("LLM_INPUT_COST_PER_1K_TOKENS_CENTS", "")
	t.Setenv("LLM_INPUT_COST_PER_1K_TOKENS_CENTS_FILE", "")
	t.Setenv("LLM_OUTPUT_COST_PER_1K_TOKENS_CENTS", "")
	t.Setenv("LLM_OUTPUT_COST_PER_1K_TOKENS_CENTS_FILE", "")
	t.Setenv("LLM_MAX_SPEND_PER_RECEIPT_CENTS", "")
}
