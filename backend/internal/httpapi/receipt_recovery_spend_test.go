package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"share/backend/internal/extraction"
	"share/backend/internal/extraction/baseline"
	"share/backend/internal/extraction/feedback"
	"share/backend/internal/llm/fireworks"
	"share/backend/internal/llm/openaicompat"
)

func TestBuildAttemptTelemetryTruncationRecoveryReservation(t *testing.T) {
	for _, tt := range []struct {
		name      string
		strategy  string
		turns     []string
		maxCalls  int
		reserved  int
		accounted int
		known     bool
	}{
		{"baseline maximum", "baseline", []string{"calc", "length", "match"}, 3, 6, 3, true},
		{"baseline unused recovery slot released", "baseline", []string{"match"}, 3, 6, 1, true},
		{"baseline unknown recovery cost retained", "baseline", []string{"length", "fail"}, 3, 6, 3, false},
		{"feedback maximum", "feedback", []string{"mismatch", "calc", "length", "match"}, 4, 8, 4, true},
		{"feedback budget exhaustion", "feedback", []string{"calc", "mismatch", "calc", "length"}, 4, 8, 4, true},
		{"feedback unused slots released", "feedback", []string{"match"}, 4, 8, 1, true},
		{"feedback unknown recovery cost retained", "feedback", []string{"mismatch", "length", "fail"}, 4, 8, 4, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var count int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count++
				if count > len(tt.turns) {
					t.Error("unexpected extra upstream call")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				turn := tt.turns[count-1]
				if turn == "fail" {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(`{"error":"failed"}`))
					return
				}
				if turn == "length" {
					_, _ = w.Write([]byte(`{"choices":[{"message":{"reasoning_content":"partial"},"finish_reason":"length"}],"usage":{"prompt_tokens":500,"completion_tokens":6000}}`))
					return
				}
				name, args := "extract_receipt", `{"items":[{"name":"item","priceCents":100,"quantity":1}],"subtotalCents":100}`
				if turn == "calc" {
					name, args = "interim_calculation", `{"item":[{"p":100,"n":1}]}`
				} else if turn == "mismatch" {
					args = `{"items":[{"name":"item","priceCents":100,"quantity":2}],"subtotalCents":100}`
				}
				_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"tool_calls":[{"id":"call_%d","function":{"name":%q,"arguments":%q}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":500,"completion_tokens":80}}`, count, name, args)
			}))
			defer srv.Close()
			var strategy extraction.Strategy = baseline.New(fireworks.New(srv.URL, "test-key", "model"), "model", 1, 0.1)
			if tt.strategy == "feedback" {
				strategy = feedback.New(openaicompat.New(srv.URL, "test-key", "model"), "fireworks:model", "model", 1, 0.1)
			}
			reserved := strategy.MaxCalls() * extraction.ReservationCentsPerCall
			if strategy.MaxCalls() != tt.maxCalls || reserved != tt.reserved || reserved > 8 {
				t.Fatalf("reservation = %d calls/%d cents, want %d/%d within unchanged cap", strategy.MaxCalls(), reserved, tt.maxCalls, tt.reserved)
			}
			result, _ := strategy.Run(context.Background(), []byte("image"), "image/jpeg")
			rows, accounted, known, err := buildAttemptTelemetry(result.Attempts, strategy.MaxCalls())
			if err != nil || accounted != tt.accounted || (known != nil) != tt.known || count != len(tt.turns) || len(rows) != count {
				t.Fatalf("accounting: err=%v cost=%d known=%v rows=%d calls=%d", err, accounted, known, len(rows), count)
			}
			if known != nil && *known != accounted {
				t.Fatalf("known cost = %d, want %d", *known, accounted)
			}
		})
	}
}
