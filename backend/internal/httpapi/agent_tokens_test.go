package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/ratelimit"
	"share/backend/internal/store"
)

func TestAgentTokenValidation(t *testing.T) {
	s := &Server{Cfg: &config.Config{AgentEnabled: true}}
	for _, body := range []string{
		`{"label":"  ","access":"read","lifetime":"1h"}`,
		`{"label":"bad\u0000","access":"read","lifetime":"1h"}`,
		`{"label":"` + strings.Repeat("x", 65) + `","access":"read","lifetime":"1h"}`,
		`{"label":"x","access":"read","lifetime":"1d"}`,
		`{"label":"x","access":"admin","lifetime":"1h"}`,
		`{"label":"x","access":"read","lifetime":"1h","allowDelete":true}`,
		`{"label":"x","access":"read","lifetime":"1h","userId":"other"}`,
		`{"label":"x","access":"read","lifetime":"1h"}{}`,
	} {
		w := httptest.NewRecorder()
		s.createAgentToken(w, httptest.NewRequest("POST", "/", strings.NewReader(body)), "owner")
		if w.Code != 400 {
			t.Fatalf("accepted invalid token settings %s", body)
		}
	}
}

func TestAgentTokenManagement(t *testing.T) {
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
	t.Cleanup(pool.Close)
	cfg := &config.Config{AgentEnabled: true, AnonAccountsEnabled: true, CORSAllowedOrigin: "https://app.test",
		AnonSessionCookieName: "share_sid", AnonIdentityTransport: "cookie", AnonSessionTTLDays: 30}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Cfg: cfg, Pool: pool, Store: store.New(pool), Auth: manager}
	router := NewRouter(s)
	newUser := func() (id, session string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id) })
		session, _, err := manager.CreateSessionFor(ctx, httptest.NewRequest("GET", "/", nil), id)
		if err != nil {
			t.Fatal(err)
		}
		return id, session
	}
	owner, ownerSession := newUser()
	source, sourceSession := newUser()
	email := uuid.NewString() + "@example.test"
	if _, err := pool.Exec(ctx, `UPDATE users SET email=$1 WHERE id=$2`, email, owner); err != nil {
		t.Fatal(err)
	}
	call := func(session, method, suffix, body string, want int, modify ...func(*http.Request)) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/me/agent-tokens"+suffix, strings.NewReader(body))
		if session != "" {
			r.AddCookie(&http.Cookie{Name: cfg.AnonSessionCookieName, Value: session})
		}
		r.Header.Set("Origin", cfg.CORSAllowedOrigin)
		r.Header.Set("X-Requested-With", "test")
		r.Header.Set("Content-Type", "application/json")
		for _, f := range modify {
			f(r)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s: status %d, expected %d, no-store and no session creation", method, w.Code, want)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const chat = `{"label":" Trip ","access":"manage","allowDelete":false,"lifetime":"1h"}`
	const script = `{"label":"Script","access":"read","lifetime":"90d"}`
	call("", "POST", "", chat, 401)
	call(sourceSession, "POST", "", chat, 403)
	call(sourceSession, "GET", "", "", 403)
	call(ownerSession, "POST", "", chat, 403, func(r *http.Request) { r.Header.Del("X-Requested-With") })
	call(ownerSession, "POST", "", chat, 403, func(r *http.Request) { r.Header.Set("Origin", "https://other.test") })
	call(ownerSession, "POST", "", chat, 400, func(r *http.Request) { r.Header.Set("Authorization", "Bearer unexpected") })
	call(ownerSession, "GET", "?userId=other", "", 400)
	if _, err := pool.Exec(ctx, `INSERT INTO webauthn_credentials(user_id, credential_id, credential_json)
		VALUES ($1,$2,'{}')`, source, []byte(source)); err != nil {
		t.Fatal(err)
	}

	type issued struct {
		Token    string
		Metadata store.AgentToken
	}
	issue := func(session, body string) issued {
		t.Helper()
		var out issued
		if err := json.Unmarshal([]byte(call(session, "POST", "", body, 201)), &out); err != nil {
			t.Fatal(err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(out.Token, "share_agent_"))
		if err != nil || len(raw) != 32 || !strings.HasPrefix(out.Token, "share_agent_") ||
			!strings.HasSuffix(out.Token, out.Metadata.LastFour) || len(out.Metadata.LastFour) != 4 ||
			out.Metadata.UserID != "" || out.Metadata.Status != "active" {
			t.Fatal("invalid secret or metadata")
		}
		return out
	}
	a := issue(sourceSession, script)
	if call(ownerSession, "GET", "", "", 200) != "[]" {
		t.Fatal("foreign metadata visible")
	}
	b := issue(ownerSession, chat)
	c := issue(ownerSession, script)
	d := issue(ownerSession, `{"label":"Deletion","access":"manage","lifetime":"30d","allowDelete":true}`)
	if !d.Metadata.AllowDelete || b.Metadata.AllowDelete || c.Metadata.AllowDelete {
		t.Fatal("deletion must be an explicit management permission")
	}
	if b.Metadata.Label != "Trip" || b.Metadata.Access != "manage" || b.Metadata.ExpiresAt.Sub(b.Metadata.CreatedAt) != time.Hour ||
		c.Metadata.Access != "read" || c.Metadata.ExpiresAt.Sub(c.Metadata.CreatedAt) != 90*24*time.Hour {
		t.Fatal("wrong scope, label or expiry")
	}
	hash := sha256.Sum256([]byte(b.Token))
	var found bool
	if err := pool.QueryRow(ctx, `SELECT token_hash=$2 FROM agent_tokens WHERE id=$1`, b.Metadata.ID, hash[:]).Scan(&found); err != nil || !found {
		t.Fatal("token lookup digest missing")
	}
	if _, err := s.Store.AuthenticateAgentToken(ctx, b.Token+"x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("bad token accepted")
	}
	if token, err := s.Store.AuthenticateAgentToken(ctx, b.Token); err != nil || token.UserID != owner || token.ID != b.Metadata.ID {
		t.Fatal("owner lookup failed")
	}
	metadata := call(ownerSession, "GET", "", "", 200)
	if strings.Contains(metadata, "share_agent_") || strings.Contains(metadata, owner) || strings.Contains(metadata, "hash") ||
		strings.Contains(metadata, a.Metadata.ID) || !strings.Contains(metadata, b.Metadata.ID) || !strings.Contains(metadata, c.Metadata.ID) {
		t.Fatal("unsafe or incomplete token listing")
	}
	live, err := s.Store.LiveAgentToken(ctx, b.Metadata.ID)
	if err != nil || live.LastUsedAt == nil {
		t.Fatal("last use not recorded")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if locked, err := store.LockAgentToken(ctx, tx, b.Metadata.ID); err != nil || !locked.LastUsedAt.Equal(*live.LastUsedAt) {
		t.Fatal("failed to recheck token or last use was not throttled")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	cfg.AgentEnabled = false
	call(ownerSession, "POST", "", chat, 404)
	call(sourceSession, "DELETE", "/"+b.Metadata.ID, "", 404)
	call(ownerSession, "DELETE", "/"+b.Metadata.ID, "", 204)
	call(ownerSession, "DELETE", "/"+b.Metadata.ID, "", 204)
	if _, err := s.Store.LiveAgentToken(ctx, b.Metadata.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("revoked token accepted")
	}
	if _, err := s.Store.LiveAgentToken(ctx, c.Metadata.ID); err != nil {
		t.Fatal("independent token revoked")
	}
	if _, err := pool.Exec(ctx, `UPDATE agent_tokens SET expires_at=now() WHERE id=$1`, c.Metadata.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.AuthenticateAgentToken(ctx, c.Token); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("expired token accepted")
	}
	metadata = call(ownerSession, "GET", "", "", 200)
	if !strings.Contains(metadata, `"status":"revoked"`) || !strings.Contains(metadata, `"status":"expired"`) {
		t.Fatal("inactive token statuses missing")
	}
	if id, err := manager.AttachEmailOrMerge(ctx, source, email); err != nil || id != owner {
		t.Fatalf("merge failed: %v", err)
	}
	if _, err := s.Store.LiveAgentToken(ctx, a.Metadata.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("source credential survived merge")
	}
	if call(ownerSession, "GET", "", "", 200) != metadata {
		t.Fatal("merge affected target metadata")
	}
	if redisURL := os.Getenv("TEST_REDIS_URL"); redisURL != "" {
		s.RL, err = ratelimit.New(redisURL)
		if err != nil {
			t.Fatal(err)
		}
		cfg.AgentEnabled, cfg.RateLimitsEnabled = true, true
		// Use an isolated client address for the global window.
		isolate := func(r *http.Request) { r.RemoteAddr = owner }
		for range 10 {
			call(ownerSession, "POST", "", chat, 201, isolate)
		}
		call(ownerSession, "POST", "", chat, 429, func(r *http.Request) { r.RemoteAddr = source })
	}
}
