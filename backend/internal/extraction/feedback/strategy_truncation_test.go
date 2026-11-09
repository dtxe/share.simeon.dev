package feedback

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"share/backend/internal/extraction"
	"share/backend/internal/llm/openaicompat"
)

func TestRunSharesFourCallBudgetAcrossCalculatorFeedbackAndRecovery(t *testing.T) {
	for _, tt := range []struct {
		name      string
		turns     []string
		wantMatch bool
		wantErr   bool
	}{
		{"feedback calculator final recovered", []string{"mismatch", "calc", "length", "match"}, true, false},
		{"recovery in both operations", []string{"length", "mismatch", "length", "match"}, true, false},
		{"calculator then truncation exhausts shared budget", []string{"calc", "mismatch", "calc", "length"}, false, false},
		{"first uses three calls leaving forced final", []string{"calc", "length", "mismatch", "match"}, true, false},
		{"last slot truncation falls back", []string{"calc", "length", "mismatch", "length"}, false, false},
		{"feedback recovery failure falls back", []string{"mismatch", "length", "fail"}, false, false},
		{"first recovery failure is terminal", []string{"calc", "length", "length"}, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests []map[string]any
			var responses []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				_ = json.NewDecoder(r.Body).Decode(&request)
				requests = append(requests, request)
				if len(requests) > len(tt.turns) {
					t.Error("exceeded approved upstream budget")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				turn := tt.turns[len(requests)-1]
				if turn == "fail" {
					responses = append(responses, `{"error":"recovery unavailable"}`)
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(responses[len(responses)-1]))
					return
				}
				message := map[string]any{}
				finish, completion := "tool_calls", 80
				if turn == "length" {
					finish, completion = "length", 6000
					message["reasoning_content"] = "partial receipt notes"
				} else {
					name, args := "extract_receipt", `{"items":[{"name":"Item","priceCents":100,"quantity":1}],"subtotalCents":100}`
					if turn == "calc" {
						name, args = "interim_calculation", `{"item":[{"p":100,"n":1}]}`
					} else if turn == "mismatch" {
						args = `{"items":[{"name":"Item","priceCents":100,"quantity":2}],"subtotalCents":100}`
					}
					message["tool_calls"] = []any{map[string]any{"id": fmt.Sprintf("call_%d", len(requests)), "function": map[string]any{"name": name, "arguments": args}}}
				}
				body, _ := json.Marshal(map[string]any{
					"choices": []any{map[string]any{"message": message, "finish_reason": finish}},
					"usage":   map[string]int{"prompt_tokens": 500, "completion_tokens": completion},
				})
				responses = append(responses, string(body))
				_, _ = w.Write(body)
			}))
			defer srv.Close()
			strategy := New(openaicompat.New(srv.URL, "test-key", fakeMinimaxModel), "fireworks", fakeMinimaxModel, 1, 1)
			if strategy.MaxCalls() != 4 || strategy.MaxCalls()*extraction.ReservationCentsPerCall != 8 {
				t.Fatal("feedback admission reservation changed")
			}
			result, err := strategy.Run(context.Background(), []byte("image"), "image/jpeg")
			if (err != nil) != tt.wantErr || len(requests) != len(tt.turns) || len(result.Attempts) != len(requests) || len(requests) > strategy.MaxCalls() {
				t.Fatalf("Run: err=%v calls=%d attempts=%d", err, len(requests), len(result.Attempts))
			}
			if !tt.wantErr {
				if result.SubtotalMatched == nil || *result.SubtotalMatched != tt.wantMatch {
					t.Fatalf("subtotal match = %v, want %v", result.SubtotalMatched, tt.wantMatch)
				}
				wantQty := float64(2)
				if tt.wantMatch {
					wantQty = 1
				}
				if len(result.Receipt.Items) != 1 || result.Receipt.Items[0].Quantity != wantQty {
					t.Fatalf("wrong corrected/fallback receipt: %+v", result.Receipt)
				}
			}
			for i, attempt := range result.Attempts {
				if string(attempt.RawJSON) != responses[i] {
					t.Fatalf("turn %d raw response changed", i+1)
				}
				if tt.turns[i] == "fail" {
					if attempt.CostCents != nil || attempt.Err == nil {
						t.Fatalf("unknown failed call cost: %+v", attempt)
					}
				} else {
					completion, cost := 80, 1
					if tt.turns[i] == "length" {
						completion, cost = 6000, 7
					}
					if attempt.PromptTok != 500 || attempt.CompleteTok != completion || attempt.CostCents == nil || *attempt.CostCents != cost {
						t.Fatalf("turn %d lost usage/cost: %+v", i+1, attempt)
					}
				}
			}
			if strings.Contains(tt.name, "falls back") || tt.wantErr || strings.Contains(tt.name, "exhausts") {
				if result.Attempts[len(result.Attempts)-1].Err == nil {
					t.Fatal("terminal operation failure missing from telemetry")
				}
			}
			if tt.name == "first uses three calls leaving forced final" || tt.name == "last slot truncation falls back" {
				choice, _ := requests[3]["tool_choice"].(map[string]any)
				function, _ := choice["function"].(map[string]any)
				if function["name"] != "extract_receipt" {
					t.Fatalf("last slot did not force final extraction: %v", requests[3]["tool_choice"])
				}
			}
		})
	}
}
