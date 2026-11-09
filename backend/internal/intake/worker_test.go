package intake

import (
	"context"
	"errors"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestConfiguredAcceptsIPv6Loopback(t *testing.T) {
	s := webhookService()
	s.opts.PublicBaseURL = "http://[::1]:5173"
	if !s.configured() {
		t.Fatal("IPv6 loopback accepted by config must also enable the runtime")
	}
}

func TestSMTPClassificationAndBackoff(t *testing.T) {
	if !permanentSMTP(&textproto.Error{Code: 550, Msg: "rejected"}) || permanentSMTP(&textproto.Error{Code: 421, Msg: "later"}) || permanentSMTP(errors.New("network")) {
		t.Fatal("SMTP failure classification")
	}
	if retryDelay(1) != time.Minute || retryDelay(2) != 2*time.Minute || retryDelay(999) != 16*time.Minute {
		t.Fatal("backoff not bounded")
	}
}
func TestReplyPrivateLoginAndManualInstructions(t *testing.T) {
	s := webhookService()
	o := &outbound{to: "alice@example.com", messageID: "<stable@share.example>", inReplyTo: "<original@example.com>", token: "secret-safe", manual: true}
	m := s.message(o)
	if m.To != o.to || m.MessageID != o.messageID || m.InReplyTo != o.inReplyTo || !m.AutoSubmitted || !strings.Contains(m.Text, "https://share.example/email-link#token=secret-safe") || !strings.Contains(m.Text, "manual entry") || !strings.Contains(m.Text, "confirm explicitly") || !strings.Contains(m.Text, "20 minutes") || strings.Contains(m.Text, "/s/") {
		t.Fatal("incorrect private login reply")
	}
}

// The callback contract requires cancellation support. Its deadline is shorter
// than the durable lease, preventing a normally functioning callback from being
// overlapped by conservative recovery on another worker.
func TestProcessingTimeoutFitsLease(t *testing.T) {
	if workTimeout >= workLease {
		t.Fatal("callback can overlap recovery")
	}
	ctx, cancel := context.WithTimeout(context.Background(), workTimeout)
	defer cancel()
	if _, ok := ctx.Deadline(); !ok {
		t.Fatal("missing deadline")
	}
}
