package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"share/backend/internal/auth"
	"share/backend/internal/store"
)

func (s *Server) handleTabPublic(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token := chi.URLParam(r, "token")
	raw, decodeErr := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, "tv_"))
	valid := strings.HasPrefix(token, "tv_") && decodeErr == nil && len(raw) == 16 && len(token) == 25
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, false)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var id string
	if valid {
		hash := sha256.Sum256([]byte(token))
		err = tx.QueryRow(ctx, `SELECT id::text FROM tabs WHERE view_token_hash=$1`, hash[:]).Scan(&id)
	} else {
		err = pgx.ErrNoRows
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if s.Cfg.RateLimitsEnabled {
			ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)
			if allowed, e := s.RL.AllowInvalidViewTokenPerIP(ctx, ip); e == nil && !allowed {
				writeJSONError(w, 429, "too many requests")
				return
			}
		}
		writeJSONError(w, 404, "not found")
		return
	}
	if err != nil {
		tabError(w, err)
		return
	}
	if key := chi.URLParam(r, "key"); key != "" {
		var path string
		err = tx.QueryRow(ctx, `SELECT b.receipt_image_path FROM tabs t
			JOIN tab_bills tb ON tb.tab_id=t.id
			JOIN bill_sessions b ON b.id=tb.bill_id AND b.owner_user_id=t.owner_user_id
			WHERE t.id=$1 AND `+tabReceiptKey+`=$2`, id, key).Scan(&path)
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			tabError(w, err)
			return
		}
		s.serveReceipt(w, ctx, &store.BillSession{ReceiptImagePath: &path})
		return
	}
	d, err := tabSnapshot(ctx, tx, id, "", "")
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	bills := []map[string]any{}
	keys := map[string]string{}
	names := map[string]string{}
	for _, p := range d.People {
		names[p.ID] = p.Name
	}
	for i, b := range d.Bills {
		var payer *string
		if b.PayerID != nil {
			name := names[*b.PayerID]
			payer = &name
		}
		k := fmt.Sprintf("b%d", i+1)
		keys[b.ID] = k
		bills = append(bills, map[string]any{"key": k, "payerName": payer, "receiptKey": b.ReceiptKey, "title": b.Title, "billDate": b.Date, "subtotalCents": b.Subtotal, "totalPaidCents": b.Total, "allocatedCents": b.Allocated, "allocationGapCents": b.Gap, "dishCount": b.DishCount, "peopleCount": b.PeopleCount, "unassignedDishCount": b.Unassigned, "missingTotal": b.Missing, "totalSource": b.TotalSource, "itemsNeedReview": b.ItemsNeedReview, "totalNeedsReview": b.TotalNeedsReview})
	}
	people := []map[string]any{}
	for _, p := range d.People {
		if len(p.Contributions) == 0 && (p.Balance == nil || *p.Balance == 0) {
			continue
		}
		cs := []map[string]any{}
		for _, c := range p.Contributions {
			cs = append(cs, map[string]any{"billKey": keys[c.BillID], "owedCents": c.Owed})
		}
		people = append(people, map[string]any{"key": fmt.Sprintf("p%d", len(people)+1), "name": p.Name, "owedCents": p.Owed, "pending": false, "balanceCents": p.Balance, "contributions": cs})
	}
	for _, p := range d.BillPeople {
		if p.TabPersonID != nil {
			continue
		}
		people = append(people, map[string]any{"key": fmt.Sprintf("p%d", len(people)+1), "name": p.Name, "owedCents": p.Owed, "pending": true, "contributions": []map[string]any{{"billKey": keys[p.BillID], "owedCents": p.Owed}}})
	}
	writeJSON(w, 200, map[string]any{"title": d.Title, "notes": d.Notes, "bills": bills, "people": people, "totals": d.Totals})
}
