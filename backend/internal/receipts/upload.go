// Package receipts handles receipt image uploads: validating what was
// actually sent (not what the client claims it sent), guarding against
// decompression bombs, and re-encoding everything to a normalized JPEG
// before it ever touches disk or gets served back out.
package receipts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	MaxUploadBytes    = 10 << 20 // 10 MiB
	MultipartOverhead = 64 << 10
	MaxImagePixels    = 4096 * 2160
	MaxImageSide      = 4096
)

type ReceiptStorage interface {
	Save(context.Context, string, io.Reader) (string, error)
	Open(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
	Compress(context.Context, string) (string, int, int, error)
}
type Normalizer interface {
	Normalize(context.Context, io.Reader) ([]byte, error)
}

// Presigner is the capability used by the private S3 proxy authorizer.
type Presigner interface {
	PresignGet(context.Context, string, time.Duration) (string, error)
	PresignHead(context.Context, string, time.Duration) (string, error)
}

type LocalStorage struct {
	Dir        string
	normalizer Normalizer
}
type Storage = LocalStorage // retained for local callers; ReceiptStorage is the runtime abstraction.

func New(dir string, normalizer Normalizer) *LocalStorage {
	if normalizer == nil {
		panic("receipts: nil normalizer")
	}
	return &LocalStorage{Dir: dir, normalizer: normalizer}
}

// AllocatePath lets an upload reserve a private path durably before writing
// to object storage. No part of a client-provided filename is used.
func AllocatePath(sessionID string) (string, error) {
	name, err := randomFilename()
	if err != nil {
		return "", err
	}
	return NormalizePath(sessionID + "/" + name)
}

// Only normalized JPEGs reach either backend. Keep this interface private so
// callers cannot accidentally bypass normalization for a preallocated key.
type imageWriter interface {
	converter() Normalizer
	writeJPEG(context.Context, string, []byte) error
}

func SaveAt(ctx context.Context, storage ReceiptStorage, path string, r io.Reader) ([]byte, int, error) {
	if _, err := NormalizePath(path); err != nil {
		return nil, 0, err
	}
	writer, ok := storage.(imageWriter)
	if !ok {
		return nil, 0, fmt.Errorf("receipts: preallocated paths unavailable")
	}
	data, err := writer.converter().Normalize(ctx, r)
	if err != nil {
		return nil, 0, err
	}
	if err := writer.writeJPEG(ctx, path, data); err != nil {
		return nil, 0, err
	}
	digest := sha256.Sum256(data)
	return digest[:], len(data), nil
}

func SaveWithDigest(ctx context.Context, storage ReceiptStorage, sessionID string, r io.Reader) (string, []byte, error) {
	// Custom storage can implement Save without the private path reservation API.
	if _, ok := storage.(imageWriter); !ok {
		path, err := storage.Save(ctx, sessionID, r)
		return path, nil, err
	}
	path, err := AllocatePath(sessionID)
	if err != nil {
		return "", nil, err
	}
	digest, _, err := SaveAt(ctx, storage, path, r)
	if err != nil {
		return "", nil, err
	}
	return path, digest, nil
}

func (s *LocalStorage) Save(ctx context.Context, sessionID string, r io.Reader) (string, error) {
	path, _, err := SaveWithDigest(ctx, s, sessionID, r)
	return path, err
}

func (s *LocalStorage) converter() Normalizer { return s.normalizer }

func (s *LocalStorage) writeJPEG(ctx context.Context, relPath string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fullPath := filepath.Join(s.Dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return fmt.Errorf("receipts: creating storage dir: %w", err)
	}

	f, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return fmt.Errorf("receipts: creating file: %w", err)
	}
	committed := false
	defer func() {
		_ = f.Close()
		if !committed {
			_ = os.Remove(fullPath)
		}
	}()

	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("receipts: writing normalized jpeg: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("receipts: closing file: %w", err)
	}
	committed = true
	return nil
}

// Open returns the stored, re-encoded JPEG bytes for serving.
func (s *LocalStorage) Open(ctx context.Context, relPath string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := NormalizePath(relPath)
	if err != nil {
		return nil, err
	}
	return os.Open(filepath.Join(s.Dir, filepath.FromSlash(clean)))
}

// Delete removes a queued receipt and best-effort removes the now-possibly-empty per-session
// directory it lived in.
func (s *LocalStorage) Delete(ctx context.Context, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := NormalizePath(relPath)
	if err != nil {
		return err
	}
	full := filepath.Join(s.Dir, filepath.FromSlash(clean))
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(filepath.Dir(full)) // no-op if not empty
	return nil
}

// NormalizePath validates the persisted path and returns its slash-normalized form.
func NormalizePath(p string) (string, error) {
	if p == "" || strings.ContainsAny(p, "\\\x00") || filepath.IsAbs(p) {
		return "", fmt.Errorf("receipts: invalid path")
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("receipts: invalid path")
	}
	parts := strings.Split(clean, "/")
	if len(parts) != 2 || !isSafePathComponent(parts[0]) || !strings.HasSuffix(parts[1], ".jpg") || !isSafePathComponent(parts[1][:len(parts[1])-4]) {
		return "", fmt.Errorf("receipts: invalid path")
	}
	return clean, nil
}

// isSafePathComponent rejects anything that could escape s.Dir when joined
// into a path — belt-and-suspenders on top of the caller already having
// resolved sessionID against an owner-scoped DB row.
func isSafePathComponent(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, "/\\")
}

func randomFilename() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b) + ".jpg", nil
}
