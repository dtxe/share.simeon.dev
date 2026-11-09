package feedback

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"share/backend/internal/llm"
	"share/backend/internal/llm/openaicompat"
)

func TestRunDocumentFeedbackRecoveryRetainsAllPages(t *testing.T) {
	input := llm.ReceiptInput{Text: "original receipt text", Images: []llm.ReceiptImage{{Data: []byte("first page"), MIMEType: "image/jpeg"}, {Data: []byte("second page"), MIMEType: "image/jpeg"}}}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		for _, index := range []int{0, 3} {
			if index == 3 && calls == 1 {
				continue
			}
			if len(body.Messages) <= index {
				t.Errorf("missing feedback document at %d", index)
				continue
			}
			content := string(body.Messages[index].Content)
			if !strings.Contains(content, input.Text) {
				t.Errorf("missing text at %d", index)
			}
			for _, image := range input.Images {
				if !strings.Contains(content, base64.StdEncoding.EncodeToString(image.Data)) {
					t.Errorf("missing page at %d", index)
				}
			}
		}
		switch calls {
		case 1:
			writeToolCallResponse(w, "first", `{"items":[{"name":"tea","priceCents":100,"quantity":2}],"subtotalCents":100}`)
		case 2:
			fmt.Fprint(w, `{"choices":[{"finish_reason":"length","message":{"reasoning_content":"partial notes"}}]}`)
		case 3:
			writeToolCallResponse(w, "final", `{"items":[{"name":"tea","priceCents":100,"quantity":1}],"subtotalCents":100}`)
		default:
			t.Error("exceeded call bound")
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	strategy := New(openaicompat.New(server.URL, "key", fakeMinimaxModel), "fake", fakeMinimaxModel, 1, 1)
	result, err := strategy.RunDocument(context.Background(), input)
	if err != nil || calls != 3 || len(result.Attempts) != 3 || result.SubtotalMatched == nil || !*result.SubtotalMatched {
		t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
	}
}
