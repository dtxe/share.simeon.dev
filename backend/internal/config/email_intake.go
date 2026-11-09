package config

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
)

func validateSMTP(c *Config) error {
	if c.EmailProvider != "smtp" {
		return fmt.Errorf("EMAIL_PROVIDER must be 'smtp', got %q", c.EmailProvider)
	}
	if c.SMTPHost == "" || strings.ContainsAny(c.SMTPHost, "/\\ \t\r\n") {
		return fmt.Errorf("SMTP_HOST is required and must be a hostname")
	}
	if strings.ContainsAny(c.SMTPFrom, "\r\n") {
		return fmt.Errorf("SMTP_FROM must be a valid email address")
	}
	if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
		return fmt.Errorf("SMTP_FROM must be a valid email address")
	}
	if c.SMTPPort <= 0 || c.SMTPPort > 65535 {
		return fmt.Errorf("SMTP_PORT must be between 1 and 65535")
	}
	if c.SMTPTLSMode != "starttls" && c.SMTPTLSMode != "smtps" {
		return fmt.Errorf("SMTP_TLS_MODE must be 'starttls' or 'smtps'")
	}
	switch c.SMTPAuthMode {
	case "auto":
		if c.SMTPUser == "" || c.SMTPPass == "" {
			return fmt.Errorf("SMTP_USER and SMTP_PASS[_FILE] are required with SMTP_AUTH_MODE=auto")
		}
	case "none":
		if c.SMTPUser != "" || c.SMTPPass != "" {
			return fmt.Errorf("SMTP_USER and SMTP_PASS must be empty with SMTP_AUTH_MODE=none")
		}
	default:
		return fmt.Errorf("SMTP_AUTH_MODE must be 'auto' or 'none'")
	}
	return nil
}

func validateEmailIntake(c *Config) error {
	addr, err := mail.ParseAddress(c.EmailIntakeRecipient)
	if err != nil || addr.Address != c.EmailIntakeRecipient || strings.ContainsAny(c.EmailIntakeRecipient, "\r\n") {
		return fmt.Errorf("EMAIL_INTAKE_RECIPIENT must be a single bare email address")
	}
	if len(c.ForwardEmailWebhookKey) < 32 {
		return fmt.Errorf("FORWARDEMAIL_WEBHOOK_KEY[_FILE] must contain at least 32 bytes when EMAIL_INTAKE_ENABLED=true")
	}
	if c.ForwardEmailPreviousWebhookKey != "" && len(c.ForwardEmailPreviousWebhookKey) < 32 {
		return fmt.Errorf("FORWARDEMAIL_PREVIOUS_WEBHOOK_KEY[_FILE] must contain at least 32 bytes when set")
	}
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("PUBLIC_BASE_URL must be an absolute origin URL for email sign-in links")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return fmt.Errorf("PUBLIC_BASE_URL must use HTTPS (HTTP is allowed only on loopback for development)")
	}
	if c.CORSAllowedOrigin == "" || c.CORSAllowedOrigin != strings.TrimRight(c.PublicBaseURL, "/") {
		return fmt.Errorf("CORS_ALLOWED_ORIGIN must match PUBLIC_BASE_URL when email intake is enabled")
	}
	if err := validateImageConverterURL(c.DocumentRendererURL); err != nil {
		return fmt.Errorf("DOCUMENT_RENDERER_URL must be an HTTP origin URL without credentials, path, query or fragment")
	}
	return nil
}
