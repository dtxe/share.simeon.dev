package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/extraction"
	"share/backend/internal/llm"
	"share/backend/internal/store"
)

type largeNormalizedReceipt struct{ data []byte }

func (r *largeNormalizedReceipt) Save(context.Context, string, io.Reader) (string, error) {
	return "bill/normalized.jpg", nil
}
func (r *largeNormalizedReceipt) Open(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(r.data)), nil
}
func (*largeNormalizedReceipt) Delete(context.Context, string) error { return nil }
func (*largeNormalizedReceipt) Compress(context.Context, string) (string, int, int, error) {
	return "", 0, 0, errors.New("not needed in size regression")
}

type normalizedSizeExtractor struct{ size int }

func (*normalizedSizeExtractor) Name() string  { return "size-regression" }
func (*normalizedSizeExtractor) MaxCalls() int { return 1 }
func (s *normalizedSizeExtractor) Run(_ context.Context, image []byte, mimeType string) (extraction.RunResult, error) {
	s.size = len(image)
	zero := 0
	return extraction.RunResult{
		Receipt:  llm.ExtractedReceipt{Items: []llm.ExtractedItem{{Name: "Lunch", PriceCents: 100, Quantity: 1}}},
		Attempts: []extraction.Attempt{{Provider: "test", Model: "test", CostCents: &zero}},
	}, nil
}

func TestUploadThenExtractAllowsLargeNormalizedOutput(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := &config.Config{AnonAccountsEnabled: true, AnonIdentityTransport: "cookie", AnonSessionCookieName: "share_sid", AnonSessionTTLDays: 30, PublicBaseURL: "http://localhost:5173", CORSAllowedOrigin: "http://localhost:5173"}
	manager, _ := auth.NewManager(pool, cfg)
	var owner string
	if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	bill, err := st.CreateSession(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := manager.CreateSessionFor(ctx, httptest.NewRequest("GET", "/", nil), owner)
	if err != nil {
		t.Fatal(err)
	}
	storage := &largeNormalizedReceipt{data: make([]byte, (10<<20)+1)}
	extractor := &normalizedSizeExtractor{}
	router := NewRouter(&Server{Cfg: cfg, Auth: manager, Store: st, Receipts: storage, Extractor: extractor})
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	file, _ := form.CreateFormFile("receipt", "source.png")
	_, _ = file.Write([]byte("small source; normalization is the storage boundary"))
	_ = form.Close()
	for _, step := range []struct {
		path, contentType string
		data              []byte
	}{
		{"receipt", form.FormDataContentType(), upload.Bytes()},
		{"extract", "application/json", []byte(`{}`)},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/sessions/"+bill.ID+"/"+step.path, bytes.NewReader(step.data))
		r.Header.Set("Content-Type", step.contentType)
		r.Header.Set("Origin", cfg.CORSAllowedOrigin)
		r.Header.Set("X-Requested-With", "fetch")
		r.AddCookie(&http.Cookie{Name: cfg.AnonSessionCookieName, Value: raw})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", step.path, w.Code, w.Body.String())
		}
	}
	if extractor.size != len(storage.data) {
		t.Fatalf("extractor received %d normalized bytes, want %d", extractor.size, len(storage.data))
	}
}
