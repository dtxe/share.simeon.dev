package httpapi

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"os"
	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/store"
	"testing"
)

func TestDeleteSessionRequiresUser(t *testing.T) {
	w := httptest.NewRecorder()
	(&Server{}).handleDeleteSession(w, httptest.NewRequest(http.MethodDelete, "/sessions/test", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestDeleteSessionHandlerIntegration(t *testing.T) {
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
	var owner, other, bill, path string
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1,$2)`, owner, other)
	if err = pool.QueryRow(ctx, `INSERT INTO bill_sessions (owner_user_id,receipt_image_path) VALUES ($1,gen_random_uuid()::text) RETURNING id,receipt_image_path`, owner).Scan(&bill, &path); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE id=$1`, bill)
	defer pool.Exec(ctx, `DELETE FROM receipt_deletion_queue WHERE path=$1`, path)
	cfg := &config.Config{AnonIdentityTransport: "header", AnonSessionHeaderName: "X-Test-Session", AnonSessionTTLDays: 1}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	token := func(id string) string {
		raw, _, err := manager.CreateSessionFor(ctx, httptest.NewRequest("GET", "/", nil), id)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	ownerToken, otherToken := token(owner), token(other)
	s := &Server{Store: store.New(pool)}
	router := chi.NewRouter()
	router.With(manager.Identify).Delete("/sessions/{id}", s.handleDeleteSession)
	request := func(id, tok string, want int) {
		t.Helper()
		r := httptest.NewRequest("DELETE", "/sessions/"+id, nil)
		r.Header.Set("X-Test-Session", tok)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", id, w.Code, want, w.Body.String())
		}
	}
	request("invalid", ownerToken, http.StatusBadRequest)
	request(bill, otherToken, http.StatusNotFound)
	request("urn:uuid:"+bill, ownerToken, http.StatusNoContent)
	request(bill, ownerToken, http.StatusNotFound)
	var queued int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM receipt_deletion_queue WHERE path=$1`, path).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("queued=%d err=%v", queued, err)
	}
}
