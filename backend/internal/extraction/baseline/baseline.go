// Package baseline is the strategy-shaped skin around today's extraction
// behavior: one llm.Provider.ExtractReceipt operation (up to three provider
// turns including calculator and truncation recovery), subtotal check reported
// via the shared extraction.CheckSubtotal helper.
package baseline

import (
	"context"
	"encoding/json"
	"errors"

	"share/backend/internal/extraction"
	"share/backend/internal/llm"
	"share/backend/internal/llm/openaicompat"
)

type Strategy struct {
	LLM                        llm.Provider
	ModelName                  string
	InputCostPer1KTokensCents  float64
	OutputCostPer1KTokensCents float64
}

func New(provider llm.Provider, modelName string, inputCostPer1KTokensCents, outputCostPer1KTokensCents float64) *Strategy {
	return &Strategy{
		LLM:                        provider,
		ModelName:                  modelName,
		InputCostPer1KTokensCents:  inputCostPer1KTokensCents,
		OutputCostPer1KTokensCents: outputCostPer1KTokensCents,
	}
}

func (s *Strategy) Name() string { return "baseline" }

func (s *Strategy) MaxCalls() int { return openaicompat.MaxExtractionCalls }

func (s *Strategy) Run(ctx context.Context, image []byte, mimeType string) (extraction.RunResult, error) {
	return s.RunDocument(ctx, llm.ReceiptInput{Images: []llm.ReceiptImage{{Data: image, MIMEType: mimeType}}})
}
func (s *Strategy) RunDocument(ctx context.Context, input llm.ReceiptInput) (extraction.RunResult, error) {
	if err := llm.ValidateReceiptInput(input); err != nil {
		return extraction.RunResult{}, err
	}
	var result *llm.Result
	var err error
	if provider, ok := s.LLM.(llm.DocumentProvider); ok {
		result, err = provider.ExtractDocument(ctx, input)
	} else if input.Text == "" && len(input.Images) == 1 {
		result, err = s.LLM.ExtractReceipt(ctx, input.Images[0].Data, input.Images[0].MIMEType)
	} else {
		return extraction.RunResult{}, errors.New("provider does not support receipt documents")
	}
	if err != nil {
		var responseErr *llm.ResponseError
		if errors.As(err, &responseErr) && len(responseErr.Attempts) > 0 {
			attempts := make([]extraction.Attempt, 0, len(responseErr.Attempts))
			for i, call := range responseErr.Attempts {
				var callErr error
				if i == len(responseErr.Attempts)-1 {
					callErr = err
				}
				attempts = append(attempts, s.buildCallAttempt(call, callErr))
			}
			return extraction.RunResult{Attempts: attempts}, err
		}
		return extraction.RunResult{
			Attempts: []extraction.Attempt{{
				Provider: s.LLM.Name(),
				Model:    s.ModelName,
				Err:      err,
			}},
		}, err
	}

	callResults := result.Attempts
	if len(callResults) == 0 {
		raw := result.RawResponse
		if len(raw) == 0 { // legacy providers do not expose upstream bytes.
			raw, _ = json.Marshal(result.Receipt)
		}
		callResults = []llm.Attempt{{RawResponse: raw, Usage: result.Usage}}
	}
	extraction.ExcludeFees(&result.Receipt)
	matched, diffCents := extraction.CheckSubtotal(result.Receipt.Items, result.Receipt.SubtotalCents)
	attempts := make([]extraction.Attempt, 0, len(callResults))
	for i, call := range callResults {
		var callErr error
		if i == len(callResults)-1 {
			callErr = err
		}
		attempt := s.buildCallAttempt(call, callErr)
		if i == len(callResults)-1 {
			attempt.SubtotalMatched = &matched
			attempt.SubtotalDiffCents = &diffCents
		}
		attempts = append(attempts, attempt)
	}

	return extraction.RunResult{
		Receipt:           result.Receipt,
		Attempts:          attempts,
		SubtotalMatched:   &matched,
		SubtotalDiffCents: &diffCents,
	}, nil
}

func (s *Strategy) buildCallAttempt(call llm.Attempt, err error) extraction.Attempt {
	var cost *int
	if err == nil || call.Usage.PromptTokens > 0 || call.Usage.CompletionTokens > 0 {
		value := extraction.EstimateCostCents(call.Usage.PromptTokens, call.Usage.CompletionTokens, s.InputCostPer1KTokensCents, s.OutputCostPer1KTokensCents)
		cost = &value
	}
	return extraction.Attempt{Provider: s.LLM.Name(), Model: s.ModelName, PromptTok: call.Usage.PromptTokens, CompleteTok: call.Usage.CompletionTokens, CostCents: cost, RawJSON: call.RawResponse, Err: err}
}
