package document

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"share/backend/internal/llm"
)

func testJPEG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, c)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type fakeRunner struct {
	info  string
	page  []byte
	calls [][]string
	paths []string
	err   error
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	f.paths = append(f.paths, args[len(args)-1])
	if f.err != nil {
		return nil, f.err
	}
	if name == "/usr/bin/pdfinfo" {
		return []byte(f.info), nil
	}
	return f.page, nil
}
func TestRendererBoundsFixedArgumentsAndCleanup(t *testing.T) {
	for _, tt := range []struct {
		name, info string
		wantCalls  int
		valid      bool
	}{
		{"two pages", "Pages: 2\nEncrypted: no\n", 3, true},
		{"five pages", "Pages: 5\nEncrypted: no\n", 6, true},
		{"six pages", "Pages: 6\nEncrypted: no\n", 1, false},
		{"encrypted", "Pages: 1\nEncrypted: yes (print:yes)\n", 1, false},
		{"missing encryption status", "Pages: 1\n", 1, false},
		{"corrupt", "broken", 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{info: tt.info, page: testJPEG(t, color.White)}
			pages, err := NewRenderer(runner).Render(context.Background(), []byte("%PDF-1.7\n"))
			if (err == nil) != tt.valid || len(runner.calls) != tt.wantCalls {
				t.Fatalf("pages=%d err=%v calls=%d", len(pages), err, len(runner.calls))
			}
			for i, call := range runner.calls {
				if i == 0 {
					if strings.Join(call[:2], " ") != "/usr/bin/pdfinfo -isodates" {
						t.Fatal(call)
					}
				} else {
					if len(call) != 14 || call[0] != "/usr/bin/pdftoppm" || call[1] != "-f" || call[5] != "-singlefile" || call[9] != "3000" || call[12] != "quality=95" {
						t.Fatalf("unsafe argv: %q", call)
					}
				}
			}
			for _, path := range runner.paths {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("staging path remains: %s", path)
				}
			}
		})
	}
}
func TestRendererRejectsInputAndInvalidOutput(t *testing.T) {
	runner := &fakeRunner{info: "Pages: 1\nEncrypted: no", page: []byte("bad jpeg")}
	renderer := NewRenderer(runner)
	for _, pdf := range [][]byte{nil, []byte("not pdf"), append([]byte("%PDF-"), make([]byte, MaxPDFBytes)...)} {
		if _, err := renderer.Render(context.Background(), pdf); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	if len(runner.calls) != 0 {
		t.Fatal("invalid input reached runner")
	}
	if _, err := renderer.Render(context.Background(), []byte("%PDF-1.7")); err == nil {
		t.Fatal("accepted corrupt output")
	}
}

type blockingRunner struct {
	entered chan struct{}
	once    sync.Once
}

func (f *blockingRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	f.once.Do(func() { close(f.entered) })
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestRendererConcurrencyAndCancellation(t *testing.T) {
	runner := &blockingRunner{entered: make(chan struct{})}
	renderer := NewRenderer(runner)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _, _ = renderer.Render(ctx, []byte("%PDF-1.7")) }()
	<-runner.entered
	if _, err := renderer.Render(context.Background(), []byte("%PDF-1.7")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("concurrent render: %v", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancellation ignored")
	}
}

type fakeStorage struct {
	saved              [][]byte
	normalized         []byte
	deleted            []string
	openErr, deleteErr error
}

func (f *fakeStorage) Save(_ context.Context, _ string, r io.Reader) (string, error) {
	b, e := io.ReadAll(r)
	f.saved = append(f.saved, b)
	return "bill/preview.jpg", e
}
func (f *fakeStorage) Open(context.Context, string) (io.ReadCloser, error) {
	if f.openErr != nil {
		return nil, f.openErr
	}
	return io.NopCloser(bytes.NewReader(f.normalized)), nil
}
func (f *fakeStorage) Delete(_ context.Context, p string) error {
	f.deleted = append(f.deleted, p)
	return f.deleteErr
}
func (f *fakeStorage) Compress(context.Context, string) (string, int, int, error) {
	panic("unexpected compress")
}
func TestPrepareTextImageAndPDF(t *testing.T) {
	normalized := testJPEG(t, color.White)
	second := testJPEG(t, color.Black)
	rs := &fakeStorage{normalized: normalized}
	text, path, err := Prepare(context.Background(), rs, nil, "bill", "tea 1.00", nil, "")
	if err != nil || path != "" || text.Text != "tea 1.00" || len(text.Images) != 0 || len(rs.saved) != 0 {
		t.Fatalf("text=%+v path=%s err=%v", text, path, err)
	}
	input, path, err := Prepare(context.Background(), rs, nil, "bill", "", []byte("source bytes"), "image/png")
	if err != nil || path == "" || !bytes.Equal(input.Images[0].Data, normalized) || string(rs.saved[0]) != "source bytes" {
		t.Fatalf("image normalization: %+v %s %v", input, path, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/render" || r.Header.Get("Content-Type") != "application/pdf" || string(b) != "%PDF-1.7" {
			t.Error("invalid render request")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(renderResponse{Pages: [][]byte{normalized, second}})
	}))
	defer server.Close()
	input, path, err = Prepare(context.Background(), rs, NewClient(server.URL, time.Second), "bill", "receipt context", []byte("%PDF-1.7"), "application/pdf")
	if err != nil || path == "" || len(input.Images) != 2 || input.Text != "receipt context" || !bytes.Equal(input.Images[1].Data, second) || len(rs.saved) != 2 || !bytes.Equal(rs.saved[1], normalized) {
		t.Fatalf("PDF input=%+v path=%s err=%v", input, path, err)
	}
}
func TestPrepareAcceptsNormalizedImageLargerThanSourceLimit(t *testing.T) {
	normalized := make([]byte, (10<<20)+1)
	rs := &fakeStorage{normalized: normalized}
	input, path, err := Prepare(context.Background(), rs, nil, "bill", "", []byte("small source"), "image/png")
	if err != nil || path == "" || len(input.Images) != 1 || len(input.Images[0].Data) != len(normalized) || len(rs.deleted) != 0 {
		t.Fatalf("normalized output rejected: path=%q images=%d err=%v", path, len(input.Images), err)
	}
	if err := llm.ValidateReceiptInput(input); err != nil {
		t.Fatalf("prepared normalized image cannot be extracted: %v", err)
	}
}

func TestPrepareBoundsAndCompensation(t *testing.T) {
	rs := &fakeStorage{openErr: errors.New("read failed")}
	if _, path, err := Prepare(context.Background(), rs, nil, "bill", "", []byte("image"), "image/jpeg"); err == nil || path != "" || len(rs.deleted) != 1 {
		t.Fatalf("cleanup path=%s err=%v", path, err)
	}
	rs.deleteErr = errors.New("delete failed")
	if _, path, err := Prepare(context.Background(), rs, nil, "bill", "", []byte("image"), "image/jpeg"); err == nil || path == "" {
		t.Fatalf("lost cleanup path=%s err=%v", path, err)
	}
	for _, tt := range []struct {
		text string
		data []byte
		mime string
	}{{text: strings.Repeat("x", llm.MaxReceiptTextBytes+1)}, {data: make([]byte, MaxPDFBytes+1)}, {data: []byte("not pdf"), mime: "application/pdf"}, {}} {
		if _, _, err := Prepare(context.Background(), rs, nil, "bill", tt.text, tt.data, tt.mime); err == nil {
			t.Fatal("accepted invalid document")
		}
	}
}
func TestClientRejectsInvalidResponses(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
	}{{"encrypted or corrupt", 400, "invalid"}, {"unavailable", 503, "unavailable"}, {"no pages", 200, `{"pages":[]}`}, {"six pages", 200, `{"pages":["","","","","",""]}`}, {"not JPEG", 200, `{"pages":["YmFk"]}`}, {"unknown fields", 200, `{"pages":[],"extra":1}`}, {"trailing body", 200, `{"pages":[]} {}`}} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer server.Close()
			if _, err := NewClient(server.URL, time.Second).Render(context.Background(), []byte("%PDF-1.7")); err == nil {
				t.Fatal("accepted invalid response")
			}
		})
	}
}

func TestJPEGAndCapturedOutputBounds(t *testing.T) {
	oversized := image.NewRGBA(image.Rect(0, 0, MaxPageSide+1, 1))
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, oversized, nil); err != nil {
		t.Fatal(err)
	}
	if validPage(encoded.Bytes()) {
		t.Fatal("oversized page accepted")
	}
	page := testJPEG(t, color.White)
	if validPage(page[:len(page)/2]) {
		t.Fatal("truncated JPEG accepted")
	}
	if validPage(make([]byte, MaxPageBytes+1)) {
		t.Fatal("overlarge JPEG accepted")
	}
	bounded := boundedBuffer{limit: 3}
	if _, err := bounded.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := bounded.Write([]byte("d")); err == nil || bounded.Len() != 3 {
		t.Fatal("captured output exceeded limit")
	}
}

func TestClientResponseByteLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		chunk := make([]byte, 1<<20)
		for written := 0; written <= MaxResponseBytes; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	if _, err := NewClient(server.URL, 5*time.Second).Render(context.Background(), []byte("%PDF-1.7")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("oversized response: %v", err)
	}
}
