package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"share/backend/internal/auth"
	"share/backend/internal/store"
)

// Keep these browser routes outside Identify. Listing and revocation remain
// available while the agent API is disabled.
func (s *Server) agentTokenRoutes(r chi.Router) {
	r.Route("/api/me/agent-tokens", func(tokens chi.Router) {
		tokens.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				next.ServeHTTP(w, r)
			})
		}, requireSameOrigin(s.Cfg), s.globalRateLimit)
		tokens.Get("/", s.handleAgentTokens)
		tokens.Post("/", s.handleAgentTokens)
		tokens.Delete("/{id}", s.handleAgentTokens)
	})
}

func (s *Server) handleAgentTokens(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID, err := s.Auth.ExistingUserID(ctx, r)
	if errors.Is(err, auth.ErrNoSession) {
		writeJSONError(w, 401, "sign in required")
		return
	}
	if err != nil {
		writeJSONError(w, 500, "internal error")
		return
	}
	if len(r.Header.Values("Authorization")) != 0 || r.URL.RawQuery != "" {
		writeJSONError(w, 400, "unexpected credentials or parameters")
		return
	}
	var linked bool
	if err := s.Pool.QueryRow(ctx, `
		SELECT email IS NOT NULL OR EXISTS (SELECT 1 FROM webauthn_credentials WHERE user_id=$1)
		FROM users WHERE id=$1`, userID).Scan(&linked); err != nil {
		writeJSONError(w, 500, "internal error")
		return
	}
	if !linked {
		writeJSONError(w, 403, "link an email or passkey first")
		return
	}

	switch r.Method {
	case http.MethodGet:
		tokens, err := s.Store.ListAgentTokens(ctx, userID)
		if err != nil {
			writeJSONError(w, 500, "internal error")
			return
		}
		writeJSON(w, 200, tokens)
	case http.MethodPost:
		s.createAgentToken(w, r, userID)
	case http.MethodDelete:
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			writeJSONError(w, 404, "token not found")
			return
		}
		err = s.Store.RevokeAgentToken(ctx, userID, id.String())
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeJSONError(w, 404, "token not found")
		case err != nil:
			writeJSONError(w, 500, "internal error")
		default:
			w.WriteHeader(204)
		}
	}
}

var agentTokenLifetimes = map[string]time.Duration{
	"1h": time.Hour, "30d": 30 * 24 * time.Hour,
	"90d": 90 * 24 * time.Hour, "365d": 365 * 24 * time.Hour,
}

func (s *Server) createAgentToken(w http.ResponseWriter, r *http.Request, userID string) {
	if !s.Cfg.AgentEnabled {
		writeJSONError(w, 404, "agent access is disabled")
		return
	}
	var in struct {
		Label       string `json:"label"`
		Access      string `json:"access"`
		AllowDelete bool   `json:"allowDelete"`
		Lifetime    string `json:"lifetime"`
	}
	if !tabDecode(w, r, &in) {
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	lifetime := agentTokenLifetimes[in.Lifetime]
	if in.Label == "" || utf8.RuneCountInString(in.Label) > 64 || strings.IndexFunc(in.Label, unicode.IsControl) >= 0 ||
		(in.Access != "read" && in.Access != "manage") || (in.AllowDelete && in.Access != "manage") || lifetime == 0 {
		writeJSONError(w, 400, "invalid token settings")
		return
	}
	if s.Cfg.RateLimitsEnabled {
		ok, err := s.RL.Allow(r.Context(), "rl:agent_tokens:"+userID, 10, time.Hour)
		if err != nil {
			writeJSONError(w, 503, "could not check issuance limit")
			return
		}
		if !ok {
			writeJSONError(w, 429, "too many tokens generated, try again in an hour")
			return
		}
	}
	metadata, token, err := s.Store.CreateAgentToken(r.Context(), userID, in.Label, in.Access, in.AllowDelete, lifetime)
	if err != nil {
		writeJSONError(w, 500, "internal error")
		return
	}
	writeJSON(w, 201, map[string]any{"token": token, "metadata": metadata})
}
