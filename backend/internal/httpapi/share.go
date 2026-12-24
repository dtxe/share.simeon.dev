package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"share/backend/internal/auth"
	"share/backend/internal/store"
)

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	sessionID := chi.URLParam(r, "id")

	if !s.requireShareReady(w, r, sessionID, userID) {
		return
	}
	link, err := s.Store.GetOrCreateShareToken(r.Context(), sessionID, userID)
	if err != nil {
		storeErrToStatus(w, err)
		return
	}
	writeShareLink(w, s.Cfg.PublicBaseURL, link)
}

func (s *Server) handleRotateShare(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	if !s.requireShareReady(w, r, chi.URLParam(r, "id"), userID) {
		return
	}
	token, err := s.Store.RotateShareToken(r.Context(), chi.URLParam(r, "id"), userID)
	if err != nil {
		storeErrToStatus(w, err)
		return
	}
	writeShareLink(w, s.Cfg.PublicBaseURL, store.ShareLink{Token: &token, Exists: true, Available: true})
}

func (s *Server) requireShareReady(w http.ResponseWriter, r *http.Request, sessionID, userID string) bool {
	sess, result, err := s.Store.GetBreakdown(r.Context(), sessionID, userID)
	if err != nil {
		storeErrToStatus(w, err)
		return false
	}
	if !result.ReadyToShare(sess.TotalPaidCents) {
		writeJSONError(w, http.StatusConflict, "Finish the split before sharing: add items and people, enter total paid, and assign every item.")
		return false
	}
	return true
}

// Revocation must remain possible even after editing makes a shared bill
// incomplete. Unlike rotation this does not publish a replacement URL.
func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUser(w, r)
	if !ok {
		return
	}
	if err := s.Store.RevokeShareToken(r.Context(), chi.URLParam(r, "id"), userID); err != nil {
		storeErrToStatus(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeShareLink(w http.ResponseWriter, baseURL string, link store.ShareLink) {
	response := map[string]any{"shareLinkExists": link.Exists, "shareLinkAvailable": link.Available, "viewToken": nil, "shareUrl": nil}
	if link.Token != nil {
		response["viewToken"] = *link.Token
		response["shareUrl"] = baseURL + "/s/" + *link.Token
	}
	writeJSON(w, http.StatusOK, response)
}

// PublicRouter is mounted separately from the main /api group in
// NewRouter — deliberately outside the Identify middleware, so a
// public/view-token request never has session/auth machinery in its
// call path and can never reach a mutating handler.
func (s *Server) handlePublicView(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)

	sess, result, err := s.Store.GetBreakdownByViewToken(r.Context(), token)
	if err != nil {
		if s.Cfg.RateLimitsEnabled {
			if allowed, rlErr := s.RL.AllowInvalidViewTokenPerIP(r.Context(), ip); rlErr == nil && !allowed {
				writeJSONError(w, http.StatusTooManyRequests, "too many requests")
				return
			}
		}
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}

	people, err := s.Store.ListPeoplePublic(r.Context(), sess.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Map to a minimal public shape — store.Person also carries sessionId,
	// which is exactly the internal id this endpoint must never leak.
	publicPeople := make([]map[string]any, 0, len(people))
	for _, p := range people {
		publicPeople = append(publicPeople, map[string]any{
			"id":        p.ID,
			"name":      p.Name,
			"sortOrder": p.SortOrder,
		})
	}

	dishes, err := s.Store.ListDishesPublic(r.Context(), sess.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Minimal shape — store.Dish also carries sessionId; never leak it here.
	publicDishes := make([]map[string]any, 0, len(dishes))
	for _, d := range dishes {
		publicDishes = append(publicDishes, map[string]any{
			"id":             d.ID,
			"name":           d.Name,
			"unitPriceCents": d.UnitPriceCents,
		})
	}

	portions, err := s.Store.ListPortionsPublic(r.Context(), sess.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal error")
		return
	}
	publicPortions := make([]map[string]any, 0, len(portions))
	for _, p := range portions {
		publicPortions = append(publicPortions, map[string]any{
			"dishId":   p.DishID,
			"personId": p.PersonID,
			"shares":   p.Shares,
		})
	}

	current, err := s.Store.GetByViewToken(r.Context(), token)
	if err != nil || current.ID != sess.ID {
		writeJSONError(w, 404, "not found")
		return
	}
	if current.BillRevision != sess.BillRevision {
		storeErrToStatus(w, store.ErrBillConflict)
		return
	}
	// Deliberately built by hand (not sessionSummary()) so the internal
	// session UUID and any future field added to the owner-facing summary
	// don't leak here just because someone forgot to update this endpoint.
	writeJSON(w, http.StatusOK, map[string]any{
		"title":          sess.Title,
		"notes":          sess.Notes,
		"restaurantName": sess.RestaurantName,
		"billDate":       sess.BillDate,
		"subtotalCents":  sess.SubtotalCents,
		"totalPaidCents": sess.TotalPaidCents,
		"receiptVersion": sess.ReceiptRevision,
		"provisional":    sess.TotalSource == "derived" || sess.ItemsNeedReview || sess.TotalNeedsReview,
		"hasReceipt":     sess.ReceiptImagePath != nil,
		"people":         publicPeople,
		"dishes":         publicDishes,
		"portions":       publicPortions,
		"result":         result,
	})
}

func (s *Server) handlePublicReceipt(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sess, err := s.Store.GetByViewToken(r.Context(), token)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	s.serveReceipt(w, r.Context(), sess)
}
