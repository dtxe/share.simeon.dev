// Package document prepares receipt text, normalized images and bounded PDF pages.
package document

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"time"

	"share/backend/internal/llm"
	"share/backend/internal/receipts"
)

const (
	MaxPDFBytes      = 10 << 20
	MaxPages         = 5
	MaxPageBytes     = 10 << 20
	MaxResponseBytes = MaxPages*MaxPageBytes*4/3 + 1024
	MaxPageSide      = 3000
	MaxPagePixels    = 9_000_000
	RenderTimeout    = 30 * time.Second
)

var ErrInvalid = errors.New("invalid receipt document")
var ErrUnavailable = errors.New("document renderer unavailable")

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(url string, timeout time.Duration) *Client {
	if timeout <= 0 || timeout > RenderTimeout {
		timeout = RenderTimeout
	}
	return &Client{BaseURL: strings.TrimRight(url, "/"), HTTP: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type renderResponse struct {
	Pages [][]byte `json:"pages"`
}

func (c *Client) Render(ctx context.Context, pdf []byte) ([][]byte, error) {
	if !validPDF(pdf) {
		return nil, ErrInvalid
	}
	if c == nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, RenderTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/render", bytes.NewReader(pdf))
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/pdf")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest {
		return nil, ErrInvalid
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		return nil, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil || len(data) > MaxResponseBytes {
		return nil, ErrUnavailable
	}
	var result renderResponse
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || !validPages(result.Pages) {
		return nil, ErrUnavailable
	}
	return result.Pages, nil
}
func validPDF(data []byte) bool {
	return len(data) > 0 && len(data) <= MaxPDFBytes && bytes.HasPrefix(data, []byte("%PDF-"))
}
func validPages(pages [][]byte) bool {
	if len(pages) == 0 || len(pages) > MaxPages {
		return false
	}
	for _, page := range pages {
		if !validPage(page) {
			return false
		}
	}
	return true
}
func validPage(page []byte) bool {
	if len(page) == 0 || len(page) > MaxPageBytes {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(page))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxPageSide || cfg.Height > MaxPageSide || int64(cfg.Width)*int64(cfg.Height) > MaxPagePixels {
		return false
	}
	// Decode fully before forwarding, rather than accepting a plausible JPEG header.
	_, err = jpeg.Decode(bytes.NewReader(page))
	return err == nil
}

// Prepare stores only the first PDF page as the receipt preview. All pages are
// sent together to the extractor. The caller owns the returned preview path and
// must attach it to the bill or compensate it on failure; no PDF is retained.
func Prepare(ctx context.Context, rs receipts.ReceiptStorage, renderer *Client, billID, text string, data []byte, mimeType string) (llm.ReceiptInput, string, error) {
	input := llm.ReceiptInput{Text: text}
	if len(text) > llm.MaxReceiptTextBytes || len(data) > MaxPDFBytes {
		return input, "", ErrInvalid
	}
	if len(data) == 0 {
		if llm.ValidateReceiptInput(input) != nil {
			return input, "", ErrInvalid
		}
		return input, "", nil
	}
	isPDF := bytes.HasPrefix(data, []byte("%PDF-"))
	if mimeType == "application/pdf" && !isPDF {
		return input, "", ErrInvalid
	}
	if isPDF {
		pages, err := renderer.Render(ctx, data)
		if err != nil {
			return input, "", err
		}
		for _, page := range pages {
			input.Images = append(input.Images, llm.ReceiptImage{Data: page, MIMEType: "image/jpeg"})
		}
		path, err := rs.Save(ctx, billID, bytes.NewReader(pages[0]))
		return input, path, err
	}
	path, err := rs.Save(ctx, billID, bytes.NewReader(data))
	if err != nil {
		return input, "", err
	}
	f, err := rs.Open(ctx, path)
	if err == nil {
		var normalized []byte
		normalized, err = io.ReadAll(io.LimitReader(f, llm.MaxReceiptImageBytes+1))
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil && (len(normalized) == 0 || len(normalized) > llm.MaxReceiptImageBytes) {
			err = ErrInvalid
		}
		if err == nil {
			input.Images = []llm.ReceiptImage{{Data: normalized, MIMEType: "image/jpeg"}}
			return input, path, nil
		}
	}
	// Keep the path on cleanup failure so the caller can durably queue deletion.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if cleanupErr := rs.Delete(cleanupCtx, path); cleanupErr != nil {
		return input, path, errors.Join(err, cleanupErr)
	}
	return input, "", err
}
