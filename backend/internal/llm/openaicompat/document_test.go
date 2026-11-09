package openaicompat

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
)

func TestExtractDocumentTextAndOrderedPagesSurviveRecovery(t *testing.T) {
	for _, images := range []int{0, 1, 5} {
		t.Run(fmt.Sprint(images), func(t *testing.T) {
			input := llm.ReceiptInput{Text: "receipt text special marker"}
			for i := 0; i < images; i++ {
				input.Images = append(input.Images, llm.ReceiptImage{Data: []byte(fmt.Sprintf("page-%d", i)), MIMEType: "image/jpeg"})
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body struct {
					Messages []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				var parts []contentPart
				if len(body.Messages) == 0 || json.Unmarshal(body.Messages[0].Content, &parts) != nil {
					t.Error("missing original document")
					w.WriteHeader(500)
					return
				}
				if len(parts) != 2+images || !strings.Contains(parts[1].Text, input.Text) {
					t.Errorf("original parts=%+v", parts)
				}
				for i, image := range input.Images {
					if len(parts) <= i+2 || parts[i+2].ImageURL == nil || parts[i+2].ImageURL.URL != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(image.Data) {
						t.Errorf("page %d missing/reordered", i)
					}
				}
				if calls == 1 {
					fmt.Fprint(w, `{"choices":[{"finish_reason":"length","message":{"reasoning_content":"partial notes"}}]}`)
					return
				}
				fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"tool_calls":[{"id":"receipt","function":{"name":"extract_receipt","arguments":"{\"items\":[{\"name\":\"tea\",\"priceCents\":100,\"quantity\":1}]}"}}]}}]}`)
			}))
			defer server.Close()
			result, err := New(server.URL, "key", "model").ExtractDocument(context.Background(), input)
			if err != nil || calls != 2 || len(result.Attempts) != 2 || result.Receipt.Items[0].Name != "tea" {
				t.Fatalf("result=%+v err=%v calls=%d", result, err, calls)
			}
		})
	}
}

func TestExtractDocumentRejectsBoundsBeforeCallingProvider(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer server.Close()
	for _, input := range []llm.ReceiptInput{{}, {Text: strings.Repeat("x", llm.MaxReceiptTextBytes+1)}, {Images: make([]llm.ReceiptImage, 6)}, {Images: []llm.ReceiptImage{{Data: make([]byte, llm.MaxReceiptImageBytes+1), MIMEType: "image/jpeg"}}}} {
		if _, err := New(server.URL, "", "model").ExtractDocument(context.Background(), input); err == nil {
			t.Error("accepted invalid document")
		}
	}
	if calls != 0 {
		t.Fatalf("calls=%d", calls)
	}
}
