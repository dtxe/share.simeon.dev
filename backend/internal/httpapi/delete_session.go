package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	parsed, err := uuid.Parse(id)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid bill id")
		return
	}
	if err := s.Store.DeleteSession(r.Context(), parsed.String(), userID); err != nil {
		storeErrToStatus(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
