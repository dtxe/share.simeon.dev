package document

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Runner is injectable for boundary tests. Production uses fixed executable
// paths and argv, a minimal environment, and bounded captured stdout/stderr.
type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}
type ExecRunner struct{}
type boundedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, ErrInvalid
	}
	return b.Buffer.Write(p)
}
func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, ErrInvalid
	}
	cmd := exec.CommandContext(ctx, name, args...)
	// The last argv entry is the server-generated input PDF. Fontconfig needs
	// a writable cache even when system font caches exist; keep it inside this
	// request's private tmpfs workspace so the read-only runtime stays usable
	// and the cache is removed with the PDF on every exit path.
	cacheDir := filepath.Dir(args[len(args)-1])
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C", "HOME=/nonexistent", "XDG_CACHE_HOME=" + cacheDir}
	cmd.WaitDelay = RenderTimeout
	stdout := &boundedBuffer{limit: MaxPageBytes}
	stderr := &boundedBuffer{limit: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// Poppler can repair malformed PDFs with exit status zero. Fail closed on
	// diagnostics too, rather than accepting a best-effort repaired document.
	if err := cmd.Run(); err != nil || stderr.Len() != 0 {
		return nil, ErrInvalid
	}
	return stdout.Bytes(), nil
}

type Renderer struct {
	runner Runner
	slot   chan struct{}
}

func NewRenderer(runner Runner) *Renderer {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Renderer{runner: runner, slot: make(chan struct{}, 1)}
}
func (s *Renderer) Render(ctx context.Context, pdf []byte) ([][]byte, error) {
	if !validPDF(pdf) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, RenderTimeout)
	defer cancel()
	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
	default:
		return nil, ErrUnavailable
	}
	dir, err := os.MkdirTemp("", "receipt-pdf-")
	if err != nil {
		return nil, ErrUnavailable
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "input.pdf")
	if os.WriteFile(path, pdf, 0600) != nil {
		return nil, ErrUnavailable
	}
	info, err := s.runner.Run(ctx, "/usr/bin/pdfinfo", "-isodates", path)
	if err != nil || len(info) > 64<<10 {
		return nil, ErrInvalid
	}
	pages, err := parseInfo(info)
	if err != nil {
		return nil, err
	}
	result := make([][]byte, 0, pages)
	for i := 1; i <= pages; i++ {
		page, err := s.runner.Run(ctx, "/usr/bin/pdftoppm", "-f", strconv.Itoa(i), "-l", strconv.Itoa(i), "-singlefile", "-r", "120", "-scale-to", strconv.Itoa(MaxPageSide), "-jpeg", "-jpegopt", "quality=95", path)
		if err != nil || !validPage(page) {
			return nil, ErrInvalid
		}
		result = append(result, page)
	}
	return result, nil
}
func parseInfo(info []byte) (int, error) {
	pages := 0
	encrypted := ""
	for _, line := range strings.Split(string(info), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch key {
		case "Pages":
			pages, _ = strconv.Atoi(strings.TrimSpace(value))
		case "Encrypted":
			encrypted = strings.TrimSpace(value)
		}
	}
	if pages < 1 || pages > MaxPages || encrypted != "no" {
		return 0, ErrInvalid
	}
	return pages, nil
}
func (s *Renderer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(405)
			return
		}
		w.WriteHeader(200)
	})
	mux.HandleFunc("/render", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Content-Type") != "application/pdf" {
			http.Error(w, "invalid document", 400)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPDFBytes+1))
		if err != nil || len(data) > MaxPDFBytes {
			http.Error(w, "invalid document", 400)
			return
		}
		pages, err := s.Render(r.Context(), data)
		if err != nil {
			status := 400
			if errors.Is(err, ErrUnavailable) {
				status = 503
			}
			http.Error(w, "document rendering failed", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(renderResponse{Pages: pages})
	})
	return mux
}
