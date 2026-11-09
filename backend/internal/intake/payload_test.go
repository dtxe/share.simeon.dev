package intake

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Synthetic sanitized fixture matching the provider's public on-data-mx.js
// serializer and mailauth 4.12.0 result shape, not a captured production email.
func fixture() map[string]any {
	return map[string]any{
		"from":       map[string]any{"value": []any{map[string]any{"address": "Alice@Example.com"}}},
		"recipients": []any{"receipts@share.example"},
		"messageId":  "<receipt-123@example.com>", "text": "Market receipt\nSoup 12.00\nBread 3.00\nTotal 15.00",
		"html": false, "headers": map[string]any{"From": "Alice <Alice@Example.com>", "To": "Someone else <elsewhere@example.com>"},
		"session":     map[string]any{"sender": "alice@example.com", "arrivalTime": 100},
		"dmarc":       map[string]any{"status": map[string]any{"result": "pass", "header": map[string]any{"from": "example.com", "d": "example.com"}}},
		"attachments": []any{},
	}
}
func encoded(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func parsed(t *testing.T, v any) normalized {
	t.Helper()
	return parsePayload(encoded(t, v), "receipts@share.example", "Share <noreply@share.example>")
}
func headers(p map[string]any) map[string]any { return p["headers"].(map[string]any) }
func part(data []byte, disposition string) map[string]any {
	a := make([]int, len(data))
	for i, b := range data {
		a[i] = int(b)
	}
	return map[string]any{"content": map[string]any{"type": "Buffer", "data": a}, "contentType": "untrusted/type", "contentDisposition": disposition}
}

func TestParsePayloadProviderShape(t *testing.T) {
	n := parsed(t, fixture())
	if n.Rejected || n.Reason != "" || n.Sender != "alice@example.com" || n.MIME != "text/plain" || !strings.Contains(n.Text, "Soup") {
		t.Fatalf("bad normalized result: rejected=%v reason=%s mime=%s", n.Rejected, n.Reason, n.MIME)
	}
}
func TestParsePayloadTrustAndSuppression(t *testing.T) {
	cases := map[string]func(map[string]any){
		"wrong recipient":       func(p map[string]any) { p["recipients"] = []any{"other@share.example"} },
		"to alone not delivery": func(p map[string]any) { delete(p, "recipients"); headers(p)["To"] = "receipts@share.example" },
		"false dmarc":           func(p map[string]any) { p["dmarc"] = false },
		"forged inner auth": func(p map[string]any) {
			delete(p, "dmarc")
			headers(p)["Authentication-Results"] = "mx; dmarc=pass header.from=example.com"
		},
		"unaligned domain": func(p map[string]any) {
			p["dmarc"] = map[string]any{"status": map[string]any{"result": "pass", "header": map[string]any{"from": "evil.example"}}}
		},
		"arc alone": func(p map[string]any) {
			delete(p, "dmarc")
			p["arc"] = map[string]any{"status": map[string]any{"result": "pass"}}
		},
		"multiple senders": func(p map[string]any) {
			p["from"] = map[string]any{"value": []any{map[string]any{"address": "alice@example.com"}, map[string]any{"address": "bob@example.com"}}}
		},
		"ambiguous header": func(p map[string]any) { headers(p)["From"] = "alice@example.com,bob@example.com" },
		"missing envelope": func(p map[string]any) { delete(p, "session") },
		"bounce":           func(p map[string]any) { p["session"] = map[string]any{"sender": ""} },
		"automatic":        func(p map[string]any) { headers(p)["Auto-Submitted"] = "auto-replied" },
		"list":             func(p map[string]any) { headers(p)["List-ID"] = "list.example" },
		"bulk":             func(p map[string]any) { headers(p)["Precedence"] = "bulk" },
		"delivery report":  func(p map[string]any) { headers(p)["Content-Type"] = "multipart/report; report-type=delivery-status" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := fixture()
			mutate(p)
			n := parsed(t, p)
			if !n.Rejected {
				t.Fatal("unsafe mail admitted")
			}
		})
	}
}
func TestAlignedDMARCProviderVersions(t *testing.T) {
	for _, tc := range []struct {
		from, d, outer string
		want           bool
	}{
		{"example.com", "mail.example.com", "alice@mail.example.com", true},
		{"mail.example.com", "example.com", "alice@mail.example.com", true},
		{"example.com", "", "alice@mail.example.com", false},
		{"example.com", "other.example.com", "alice@mail.example.com", false},
		{"example.com", "evil-example.com", "alice@evil-example.com", false},
	} {
		raw := encoded(t, map[string]any{"status": map[string]any{"result": "pass", "header": map[string]any{"from": tc.from, "d": tc.d}}})
		if got := alignedDMARC(raw, tc.outer); got != tc.want {
			t.Fatalf("from=%s d=%s outer=%s got=%v", tc.from, tc.d, tc.outer, got)
		}
	}
}

func TestParsePayloadIgnoresReplyToAndMerchant(t *testing.T) {
	p := fixture()
	headers(p)["Reply-To"] = "thief@evil.example"
	p["text"] = "From: merchant@evil.example\nReceipt total 42.00"
	n := parsed(t, p)
	if n.Rejected || n.Sender != "alice@example.com" {
		t.Fatal("did not retain single outer sender")
	}
}
func TestParsePayloadStableDedupe(t *testing.T) {
	p := fixture()
	first := parsed(t, p)
	p["session"] = map[string]any{"sender": "alice@example.com", "arrivalTime": 9000}
	p["subject"] = "Changed delivery subject"
	headers(p)["X-Delivery-Attempt"] = "2"
	second := parsed(t, p)
	if first.Dedupe != second.Dedupe || first.PayloadDigest == second.PayloadDigest {
		t.Fatal("delivery metadata affected content digest")
	}
	p["text"] = "Different receipt total 9.00"
	if first.Dedupe == parsed(t, p).Dedupe {
		t.Fatal("content mutation not distinguished")
	}
	p = fixture()
	p["messageId"] = "<receipt-456@example.com>"
	if first.Dedupe == parsed(t, p).Dedupe {
		t.Fatal("message id mutation not distinguished")
	}
}
func TestNodeBufferValidation(t *testing.T) {
	for _, raw := range []string{`"AQID"`, `{"type":"NotBuffer","data":[1]}`, `{"type":"Buffer","data":[256]}`, `{"type":"Buffer","data":[-1]}`, `{"type":"Buffer","data":[1.1]}`, `{"type":"Buffer","data":["4"]}`, `{"type":"Buffer","data":[null]}`} {
		var b nodeBuffer
		if err := json.Unmarshal([]byte(raw), &b); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	var b nodeBuffer
	if err := json.Unmarshal([]byte(`{"type":"Buffer","data":[0,255,10]}`), &b); err != nil || !bytes.Equal(b, []byte{0, 255, 10}) {
		t.Fatalf("buffer decode: %v", err)
	}
}
func TestNodeBufferOversizedNumericArray(t *testing.T) {
	raw := []byte(`{"type":"Buffer","data":[` + strings.Repeat("0,", maxAttachment) + `0]}`)
	var b nodeBuffer
	if err := json.Unmarshal(raw, &b); err == nil {
		t.Fatal("oversized numeric buffer accepted")
	}
}

func TestHandleWebhookMemoryConcurrencyBound(t *testing.T) {
	s := webhookService()
	s.webhookSlots <- struct{}{}
	s.webhookSlots <- struct{}{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", maxBody+1)))
	s.HandleWebhook(w, r)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Fatalf("busy webhook read oversized body: %d", w.Code)
	}
}

func TestSelectSourceDeterministic(t *testing.T) {
	pdf := []byte("%PDF-1.7 sample")
	image := append([]byte{255, 216, 255}, bytes.Repeat([]byte{1}, 9<<10)...)
	tests := []struct {
		name         string
		parts        []any
		mime, reason string
	}{
		{"single PDF", []any{part(pdf, "attachment")}, "application/pdf", ""},
		{"single image", []any{part(image, "attachment")}, "image/jpeg", ""},
		{"CID image", []any{part(image, "inline")}, "image/jpeg", ""},
		{"PDF wins inline", []any{part(pdf, "attachment"), part(image, "inline")}, "application/pdf", ""},
		{"two receipts", []any{part(pdf, "attachment"), part(image, "attachment")}, "", "ambiguous_sources"},
		{"two inline", []any{part(image, "inline"), part(image, "inline")}, "", "ambiguous_sources"},
		{"unsupported no body fallback", []any{part([]byte("ZIP unknown"), "attachment")}, "", "unsupported_attachment"},
		{"small inline decoration", []any{part([]byte{255, 216, 255}, "inline")}, "text/plain", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := fixture()
			p["attachments"] = tt.parts
			n := parsed(t, p)
			if n.Rejected || n.MIME != tt.mime || n.Reason != tt.reason {
				t.Fatalf("rejected=%v mime=%s reason=%s", n.Rejected, n.MIME, n.Reason)
			}
		})
	}
}
func TestPayloadBoundsAndHTML(t *testing.T) {
	p := fixture()
	p["text"] = strings.Repeat("x", maxText+1)
	if n := parsed(t, p); n.Rejected || n.Reason != "content_limits" {
		t.Fatal("oversized text not made manual")
	}
	p = fixture()
	p["attachments"] = make([]any, maxParts+1)
	for i := range p["attachments"].([]any) {
		p["attachments"].([]any)[i] = part([]byte{255, 216, 255}, "inline")
	}
	if parsed(t, p).Reason != "content_limits" {
		t.Fatal("part count limit ignored")
	}
	p = fixture()
	p["text"] = ""
	p["html"] = `<html><head><style>leak</style></head><body><script>fetch('secret')</script><table><tr><td>Soup &amp; bread</td><td>15.00</td></tr></table><img src="https://evil.example/pixel"><p>Total 15.00</p></body></html>`
	n := parsed(t, p)
	if n.Rejected || n.Reason != "" || !strings.Contains(n.Text, "Soup & bread") || strings.Contains(n.Text, "secret") || strings.Contains(n.Text, "evil.example") || strings.Contains(n.Text, "leak") {
		t.Fatalf("unsafe HTML conversion: %q", n.Text)
	}
	if htmlPlain("<script>never closed secret") != "" {
		t.Fatal("unterminated active block retained")
	}
}
func signature(raw []byte, key string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}
func TestWebhookSignatureExactBytesAndRotation(t *testing.T) {
	raw := []byte(`{"text":"receipt"}`)
	sig := signature(raw, "old")
	if !validSignature(raw, sig, "new", "old") || validSignature(append(raw, ' '), sig, "new", "old") || validSignature(raw, sig, "new", "") || validSignature(raw, "sha256="+sig, "old") || validSignature(raw, "xyz", "old") {
		t.Fatal("signature acceptance mismatch")
	}
}
func webhookService() *Service {
	return New(nil, Options{Enabled: true, Recipient: "receipts@share.example", From: "noreply@share.example", WebhookKey: "secret", PublicBaseURL: "https://share.example"}, nil, nil, nil, nil)
}
func TestHandleWebhookAuthenticatesBeforeJSON(t *testing.T) {
	for _, body := range []string{`not json`, `{"text":"receipt"}`} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		webhookService().HandleWebhook(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status %d", w.Code)
		}
	}
}
func TestHandleWebhookMethodAndSize(t *testing.T) {
	s := webhookService()
	w := httptest.NewRecorder()
	s.HandleWebhook(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	s.HandleWebhook(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", maxBody+1))))
	if w.Code != 413 {
		t.Fatal(w.Code)
	}
}
func TestThreadID(t *testing.T) {
	for _, s := range []string{"<x@example.com>\r\nBcc: bad", "not an id", "<a b@example.com>", "<a<b@example.com>>"} {
		if threadID(s) != "" {
			t.Fatal("unsafe thread id")
		}
	}
	if threadID("<id@example.com>") == "" {
		t.Fatal("valid id rejected")
	}
}
