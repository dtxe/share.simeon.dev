package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"share/backend/internal/auth"
	"share/backend/internal/store"
)

// Only the owner can enable, replace or revoke the independent guest link.
func (s *Server) handleTabEditLink(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	var next *string
	if r.Method != http.MethodDelete {
		raw := make([]byte, 32)
		rand.Read(raw)
		t := "te_" + base64.RawURLEncoding.EncodeToString(raw)
		next = &t
	}
	replace := next == nil || strings.HasSuffix(r.URL.Path, "/rotate")
	var token *string
	err := s.Pool.QueryRow(r.Context(), `
		UPDATE tabs SET edit_token = CASE WHEN $3 OR edit_token IS NULL THEN $4 ELSE edit_token END
		WHERE id=$1 AND owner_user_id=$2 RETURNING edit_token`, id, owner, replace, next).Scan(&token)
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if token == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, map[string]string{"editUrl": s.Cfg.PublicBaseURL + "/edit/" + *token})
}

// This mount never identifies a browser or falls back to a user's cookies.
func (s *Server) identifyTabGuest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		g := store.TabGuest{Token: chi.URLParam(r, "editToken")}
		err := pgx.ErrNoRows
		if len(g.Token) == 46 && strings.HasPrefix(g.Token, "te_") {
			err = s.Pool.QueryRow(ctx, `SELECT id::text, owner_user_id::text FROM tabs WHERE edit_token=$1`, g.Token).Scan(&g.TabID, &g.OwnerID)
		}
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) && s.Cfg.RateLimitsEnabled {
				ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)
				if allowed, e := s.RL.AllowInvalidViewTokenPerIP(ctx, ip); e == nil && !allowed {
					writeJSONError(w, 429, "too many requests")
					return
				}
			}
			tabError(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(store.WithTabGuest(ctx, g)))
	})
}

func requireTabEditor(w http.ResponseWriter, r *http.Request) (id, owner string, ok bool) {
	if g, guest := store.Guest(r.Context()); guest {
		return g.TabID, g.OwnerID, true
	}
	owner, ok = requireUser(w, r)
	return chi.URLParam(r, "id"), owner, ok
}

func requireBillEditor(w http.ResponseWriter, r *http.Request) (string, bool) {
	if g, guest := store.Guest(r.Context()); guest {
		return g.OwnerID, true
	}
	return requireUser(w, r)
}

// Create and append atomically. Never accept an existing bill ID from a guest.
func (s *Server) handleTabAddBill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, owner, ok := requireTabEditor(w, r)
	if !ok || !s.allowCreateSession(w, r) {
		return
	}
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	ctx := r.Context()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	// Recheck access and serialize the capacity check and roster snapshot.
	err = lockTab(ctx, tx, id, owner)
	var count, order int
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT count(*), COALESCE(max(sort_order),-1)+1 FROM tab_bills WHERE tab_id=$1`, id).Scan(&count, &order)
	}
	if err == nil && count >= 50 {
		writeJSONError(w, 409, "This Tab already has 50 bills.")
		return
	}
	var bill string
	if err == nil {
		err = tx.QueryRow(ctx, `INSERT INTO bill_sessions(owner_user_id) VALUES($1) RETURNING id::text`, owner).Scan(&bill)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO tab_bills(tab_id,bill_id,sort_order) VALUES($1,$2,$3)`, id, bill, order)
	}
	if err == nil {
		// Copy each confirmed participant once, excluding identities left over
		// from removed bills. Tab sort positions are unique even when names match.
		_, err = tx.Exec(ctx, `
			WITH added AS (
				INSERT INTO people(session_id, name, sort_order)
				SELECT $2, name, sort_order FROM tab_people
				WHERE tab_id=$1 AND id IN (
					SELECT tab_person_id FROM tab_person_mappings WHERE tab_id=$1
				)
				RETURNING id, sort_order
			)
			INSERT INTO tab_person_mappings(tab_id, bill_id, person_id, tab_person_id)
			SELECT $1, $2, a.id, p.id FROM added a
			JOIN tab_people p ON p.tab_id=$1 AND p.sort_order=a.sort_order`, id, bill)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE tabs SET version=version+1, updated_at=now() WHERE id=$1`, id)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": bill})
}

// Select guest fields explicitly so future owner controls stay private.
func (s *Server) writeTabDetail(w http.ResponseWriter, r *http.Request, d *tabDetail) {
	d.AgentEnabled = s.Cfg.AgentEnabled
	if _, guest := store.Guest(r.Context()); !guest {
		writeJSON(w, 200, d)
		return
	}
	// Keep editable names separate from the labels shown in the summary.
	type guestPerson struct {
		tabPerson
		DisplayName string `json:"displayName"`
	}
	names := d.sharedNames()
	people := make([]guestPerson, len(d.People))
	for i, p := range d.People {
		people[i] = guestPerson{p, names[p.ID]}
	}
	writeJSON(w, 200, map[string]any{
		"agentEnabled": d.AgentEnabled, "id": d.ID, "title": d.Title, "notes": d.Notes, "revision": d.Revision,
		"bills": d.Bills, "people": people, "billPeople": d.BillPeople,
		"suggestedPeople": d.Suggestions, "totals": d.Totals, "paymentHistory": d.sharedPayments(names),
	})
}
