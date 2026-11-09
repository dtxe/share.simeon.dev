package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func emailIntakeEnv(t *testing.T) {
	t.Helper()
	setRequiredEnv(t)
	t.Setenv("EMAIL_INTAKE_ENABLED", "true")
	t.Setenv("EMAIL_INTAKE_RECIPIENT", "receipts@example.com")
	t.Setenv("FORWARDEMAIL_WEBHOOK_KEY", strings.Repeat("k", 32))
	t.Setenv("FORWARDEMAIL_WEBHOOK_KEY_FILE", "")
	t.Setenv("FORWARDEMAIL_PREVIOUS_WEBHOOK_KEY", "")
	t.Setenv("FORWARDEMAIL_PREVIOUS_WEBHOOK_KEY_FILE", "")
	t.Setenv("PUBLIC_BASE_URL", "https://share.example.com")
	t.Setenv("CORS_ALLOWED_ORIGIN", "https://share.example.com")
	t.Setenv("DOCUMENT_RENDERER_URL", "http://document-renderer:8080")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "Share <share@example.com>")
	t.Setenv("SMTP_AUTH_MODE", "auto")
	t.Setenv("SMTP_USER", "user")
	t.Setenv("SMTP_PASS", "password")
	t.Setenv("SMTP_PASS_FILE", "")
	t.Setenv("SMTP_TLS_MODE", "starttls")
}

func TestEmailIntakeWorksWithoutOTP(t *testing.T) {
	emailIntakeEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.EmailIntakeEnabled || cfg.EmailOTPEnabled {
		t.Fatal("intake should be independent from OTP")
	}
}

func TestEmailIntakeValidation(t *testing.T) {
	cases := []struct{ key, value, want string }{
		{"EMAIL_INTAKE_RECIPIENT", "Someone <receipts@example.com>", "EMAIL_INTAKE_RECIPIENT"},
		{"EMAIL_INTAKE_RECIPIENT", "a@example.com,b@example.com", "EMAIL_INTAKE_RECIPIENT"},
		{"FORWARDEMAIL_WEBHOOK_KEY", "short", "FORWARDEMAIL_WEBHOOK_KEY"},
		{"FORWARDEMAIL_PREVIOUS_WEBHOOK_KEY", "short", "FORWARDEMAIL_PREVIOUS"},
		{"PUBLIC_BASE_URL", "http://share.example.com", "PUBLIC_BASE_URL"},
		{"PUBLIC_BASE_URL", "https://user:pass@share.example.com", "PUBLIC_BASE_URL"},
		{"PUBLIC_BASE_URL", "https://share.example.com?x=y", "PUBLIC_BASE_URL"},
		{"CORS_ALLOWED_ORIGIN", "https://other.example.com", "CORS_ALLOWED_ORIGIN"},
		{"DOCUMENT_RENDERER_URL", "http://user:pass@renderer:8080", "DOCUMENT_RENDERER_URL"},
		{"SMTP_HOST", "", "SMTP_HOST"},
		{"SMTP_FROM", "invalid", "SMTP_FROM"},
		{"SMTP_TLS_MODE", "none", "SMTP_TLS_MODE"},
		{"SMTP_AUTH_MODE", "none", "SMTP_USER"},
		{"SMTP_PASS", "", "SMTP_PASS"},
		{"SMTP_PORT", "0", "SMTP_PORT"},
	}
	for _, tc := range cases {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			emailIntakeEnv(t)
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v; want %s", err, tc.want)
			}
		})
	}
}

func TestEmailIntakeKeyFileAndUnauthenticatedTLSRelay(t *testing.T) {
	emailIntakeEnv(t)
	key := filepath.Join(t.TempDir(), "webhook-key")
	if err := os.WriteFile(key, []byte(strings.Repeat("s", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FORWARDEMAIL_WEBHOOK_KEY_FILE", key)
	t.Setenv("SMTP_AUTH_MODE", "none")
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_PASS", "")
	t.Setenv("PUBLIC_BASE_URL", "http://localhost:5173")
	t.Setenv("CORS_ALLOWED_ORIGIN", "http://localhost:5173")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ForwardEmailWebhookKey != strings.Repeat("s", 32) || cfg.SMTPAuthMode != "none" {
		t.Fatal("secret/auth config not loaded")
	}
}
