package feedback

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"share/backend/internal/llm/openaicompat"
)

const fakeMinimaxModel = "accounts/fireworks/models/minimax-m3"

func writeToolCallResponse(w http.ResponseWriter, id, args string) {
	resp := map[string]any{
		"choices": []map[string]any{
			{
				"message": map[string]any{
					"tool_calls": []map[string]any{
						{"id": id, "function": map[string]any{"name": "extract_receipt", "arguments": args}},
					},
				},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]any{"prompt_tokens": 500, "completion_tokens": 80},
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func TestRunSkipsRetryWhenSubtotalMatches(t *testing.T) {
	var callCount int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		args := `{"items":[{"name":"Pad Thai","priceCents":1200,"quantity":1}],"subtotalCents":1200}`
		writeToolCallResponse(w, "call_1", args)
	}))
	defer srv.Close()

	client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
	strategy := New(client, "fireworks:"+fakeMinimaxModel, fakeMinimaxModel, 1, 1)

	result, err := strategy.Run(context.Background(), []byte("fake-jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if callCount != 1 {
		t.Fatalf("expected exactly 1 LLM call when the first attempt already matches, got %d", callCount)
	}
	if len(result.Attempts) != 1 {
		t.Fatalf("expected 1 attempt, got %d", len(result.Attempts))
	}
	if result.SubtotalMatched == nil || !*result.SubtotalMatched {
		t.Fatalf("SubtotalMatched = %v, want true", result.SubtotalMatched)
	}
}

func TestRunReconcilesMandateWithoutRetry(t *testing.T) {
	for _, args := range []string{
		`{"items":[{"name":"Lunch","priceCents":2000,"quantity":1},{"name":"5% SF Employee Mandate","priceCents":100,"quantity":1}],"subtotalCents":2000,"totalPaidCents":2300}`,
		`{"items":[{"name":"Lunch","priceCents":2000,"quantity":1}],"subtotalCents":2100,"feesCents":100,"totalPaidCents":2300}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeToolCallResponse(w, "call_1", args)
		}))
		client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
		result, err := New(client, "fireworks", fakeMinimaxModel, 1, 1).Run(t.Context(), []byte("image"), "image/jpeg")
		srv.Close()
		if err != nil || len(result.Attempts) != 1 || result.SubtotalMatched == nil || !*result.SubtotalMatched {
			t.Fatalf("expected one reconciled attempt, got %+v, err=%v", result, err)
		}
		got := result.Receipt
		if len(got.Items) != 1 || got.Items[0].Name != "Lunch" || got.SubtotalCents != 2000 || got.FeesCents != 100 || got.TotalPaidCents != 2300 {
			t.Fatalf("unexpected receipt: %+v", got)
		}
	}
}

func TestRunRetriesOnMismatchWithFullHistoryAndUsesSecondAttempt(t *testing.T) {
	var callCount int
	var gotBodies []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decoding request body: %v", err)
		}
		gotBodies = append(gotBodies, body)

		if callCount == 1 {
			// Items sum to 2400 but subtotal says 1200 — a mismatch that
			// should trigger the retry.
			args := `{"items":[{"name":"Pad Thai","priceCents":1200,"quantity":2}],"subtotalCents":1200}`
			writeToolCallResponse(w, "call_1", args)
			return
		}
		args := `{"items":[{"name":"Pad Thai","priceCents":1200,"quantity":1}],"subtotalCents":1200}`
		writeToolCallResponse(w, "call_2", args)
	}))
	defer srv.Close()

	client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
	strategy := New(client, "fireworks:"+fakeMinimaxModel, fakeMinimaxModel, 1, 1)

	result, err := strategy.Run(context.Background(), []byte("fake-jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if callCount != 2 {
		t.Fatalf("expected exactly 2 LLM calls on a first-attempt mismatch, got %d", callCount)
	}
	if len(result.Attempts) != 2 {
		t.Fatalf("expected 2 attempts, got %d", len(result.Attempts))
	}
	if result.SubtotalMatched == nil || !*result.SubtotalMatched {
		t.Fatalf("SubtotalMatched = %v, want true (from the corrected second attempt)", result.SubtotalMatched)
	}
	if len(result.Receipt.Items) != 1 || result.Receipt.Items[0].Quantity != 1 {
		t.Fatalf("expected the final receipt to be the second attempt's corrected data, got %+v", result.Receipt.Items)
	}

	// The second request must carry the first attempt as real conversation
	// history: original user turn, replayed assistant tool call, tool
	// result, then a new user turn with feedback text and the image again.
	secondMessages, _ := gotBodies[1]["messages"].([]any)
	if len(secondMessages) != 4 {
		t.Fatalf("expected 4 messages on the retry call, got %d: %+v", len(secondMessages), secondMessages)
	}
	assistantMsg, _ := secondMessages[1].(map[string]any)
	if assistantMsg["role"] != "assistant" {
		t.Fatalf("message 1 role = %v, want assistant", assistantMsg["role"])
	}
	toolCalls, _ := assistantMsg["tool_calls"].([]any)
	if len(toolCalls) != 1 {
		t.Fatalf("expected replayed tool call, got %+v", assistantMsg["tool_calls"])
	}
	replayedCall, _ := toolCalls[0].(map[string]any)
	if replayedCall["id"] != "call_1" {
		t.Fatalf("replayed tool_call id = %v, want call_1", replayedCall["id"])
	}

	toolMsg, _ := secondMessages[2].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" {
		t.Fatalf("message 2 = %+v, want tool result acking call_1", toolMsg)
	}

	feedbackMsg, _ := secondMessages[3].(map[string]any)
	if feedbackMsg["role"] != "user" {
		t.Fatalf("message 3 role = %v, want user", feedbackMsg["role"])
	}
	content, _ := feedbackMsg["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected feedback message to carry text+image, got %+v", content)
	}
	part0, _ := content[0].(map[string]any)
	feedbackText, _ := part0["text"].(string)
	if !strings.Contains(feedbackText, "$24.00") || !strings.Contains(feedbackText, "$12.00") {
		t.Fatalf("expected feedback text to quote the specific computed/printed amounts, got: %q", feedbackText)
	}
}

func TestRunFallsBackToFirstAttemptWhenRetryCallFails(t *testing.T) {
	var callCount int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			args := `{"items":[{"name":"Pad Thai","priceCents":1200,"quantity":2}],"subtotalCents":1200}`
			writeToolCallResponse(w, "call_1", args)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
	strategy := New(client, "fireworks:"+fakeMinimaxModel, fakeMinimaxModel, 1, 1)

	result, err := strategy.Run(context.Background(), []byte("fake-jpeg-bytes"), "image/jpeg")
	if err != nil {
		t.Fatalf("Run: %v, want no error (retry failure should fall back to the first attempt)", err)
	}
	if len(result.Attempts) != 2 {
		t.Fatalf("expected 2 attempts (first success, second failed), got %d", len(result.Attempts))
	}
	if result.Attempts[1].Err == nil {
		t.Fatal("expected the second attempt to record its error")
	}
	if len(result.Receipt.Items) != 1 || result.Receipt.Items[0].Quantity != 2 {
		t.Fatalf("expected the fallback receipt to be the first attempt's data, got %+v", result.Receipt.Items)
	}
	if result.SubtotalMatched == nil || *result.SubtotalMatched {
		t.Fatalf("SubtotalMatched = %v, want false (first attempt's own verdict)", result.SubtotalMatched)
	}
}

func TestRunReportsFailedFirstAttempt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer srv.Close()

	client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
	strategy := New(client, "fireworks:"+fakeMinimaxModel, fakeMinimaxModel, 1, 1)

	result, err := strategy.Run(context.Background(), []byte("x"), "image/jpeg")
	if err == nil {
		t.Fatal("expected an error when the first call fails")
	}
	if len(result.Attempts) != 1 || result.Attempts[0].Err == nil {
		t.Fatalf("expected 1 failed attempt, got %+v", result.Attempts)
	}
}

func TestRunKeepsCalculatorTurnSuccessfulWhenFinalTurnFails(t *testing.T) {
	var callCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			resp := map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"tool_calls": []map[string]any{{"id": "calc_1", "function": map[string]any{"name": "interim_calculation", "arguments": `{"item":[{"p":1200,"n":1}]}`}}}}, "finish_reason": "stop"}},
				"usage":   map[string]any{"prompt_tokens": 20, "completion_tokens": 5},
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"final failed"}`))
	}))
	defer srv.Close()

	client := openaicompat.New(srv.URL, "test-key", fakeMinimaxModel)
	strategy := New(client, "fireworks", fakeMinimaxModel, 1, 1)
	result, err := strategy.Run(context.Background(), []byte("image"), "image/jpeg")
	if err == nil || len(result.Attempts) != 2 {
		t.Fatalf("expected two turns and an error, got err=%v attempts=%d", err, len(result.Attempts))
	}
	if result.Attempts[0].Err != nil || result.Attempts[1].Err == nil {
		t.Fatalf("turn errors = %v, %v; only final turn should fail", result.Attempts[0].Err, result.Attempts[1].Err)
	}
}
