package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"

	"share/backend/internal/auth"
	"share/backend/internal/email"
)

func decodeEmailLinkBody(w http.ResponseWriter, r *http.Request, body any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(body); err != nil {
		return false
	}
	return dec.Decode(new(any)) == io.EOF
}

func (s *Server) handleEmailLinkVerify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.Cfg.EmailIntakeEnabled {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Token         string `json:"token"`
		ConfirmSwitch bool   `json:"confirmSwitch"`
	}
	if !decodeEmailLinkBody(w, r, &body) || len(body.Token) != 43 {
		writeJSONError(w, http.StatusBadRequest, "invalid or expired email link")
		return
	}
	billID, err := s.Auth.VerifyEmailLink(r.Context(), w, r, body.Token, body.ConfirmSwitch)
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			BillID string `json:"billId,omitempty"`
		}{billID})
	case errors.Is(err, auth.ErrAccountSwitchRequired):
		writeJSONError(w, http.StatusConflict, "account_switch_required")
	case errors.Is(err, auth.ErrEmailLinkInvalid):
		writeJSONError(w, http.StatusBadRequest, "invalid or expired email link")
	default:
		writeJSONError(w, http.StatusInternalServerError, "could not sign in; please try again")
	}
}

// Request intentionally returns the same response for every syntactically
// valid mailbox/token, including cooldowns, missing accounts, and send failures.
// The route's IP limiter and the durable per-mailbox cooldown bound abuse.
func (s *Server) handleEmailLinkRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.Cfg.EmailIntakeEnabled {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Email      string `json:"email"`
		PriorToken string `json:"priorToken"`
	}
	if !decodeEmailLinkBody(w, r, &body) {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.PriorToken == "" {
		addr, err := mail.ParseAddress(strings.TrimSpace(body.Email))
		if err != nil || len(body.Email) > maxEmailLen {
			writeJSONError(w, http.StatusBadRequest, "invalid email")
			return
		}
		body.Email = addr.Address
	}
	if sender, ok := s.Email.(email.Sender); ok && (body.PriorToken == "" || len(body.PriorToken) == 43) {
		// Never log tokens, mailbox addresses, or SMTP errors that may echo them.
		_ = s.Auth.RequestEmailLink(r.Context(), sender, body.Email, body.PriorToken)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("{}\n"))
}
