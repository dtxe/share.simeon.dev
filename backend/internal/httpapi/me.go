package httpapi

import (
	"encoding/json"
	"net/http"

	"share/backend/internal/auth"
)

type meResponse struct {
	AgentEnabled      bool    `json:"agentEnabled"`
	Email             *string `json:"email"`
	HasEmail          bool    `json:"hasEmail"`
	HasBills          bool    `json:"hasBills"`
	HasPasskey        bool    `json:"hasPasskey"`
	PasskeysEnabled   bool    `json:"passkeysEnabled"`
	EmailLinksEnabled bool    `json:"emailLinksEnabled"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var email *string
	var hasBills, hasPasskey bool
	if err := s.Pool.QueryRow(r.Context(), `
		SELECT email,
		       EXISTS(SELECT 1 FROM bill_sessions WHERE owner_user_id = $1),
		       EXISTS(SELECT 1 FROM webauthn_credentials WHERE user_id = $1)
		FROM users WHERE id = $1
	`, userID).Scan(&email, &hasBills, &hasPasskey); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(meResponse{
		AgentEnabled:      s.Cfg.AgentEnabled,
		Email:             email,
		HasEmail:          email != nil,
		HasBills:          hasBills,
		HasPasskey:        hasPasskey,
		PasskeysEnabled:   s.Cfg.PasskeyAccountsEnabled,
		EmailLinksEnabled: s.Cfg.EmailIntakeEnabled,
	})
}
