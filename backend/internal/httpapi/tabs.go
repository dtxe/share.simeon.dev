package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"share/backend/internal/store"
)

func tabError(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, errTabPersonInUse):
		writeJSONError(w, 422, "Reassign this person’s bills and remove their payments before combining them.")
	case errors.Is(err, errTabInvalid):
		writeJSONError(w, 400, "invalid request")
	case errors.Is(err, errTabConflict):
		writeJSONError(w, 409, "stale revision")
	case errors.Is(err, pgx.ErrNoRows):
		writeJSONError(w, 404, "not found")
	case errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01"):
		writeJSONError(w, 409, "stale revision")
	default:
		writeJSONError(w, 500, "internal error")
	}
}
func validUUID(s string) bool { _, err := uuid.Parse(s); return err == nil }
func tabDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		writeJSONError(w, 400, "invalid request body")
		return false
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		writeJSONError(w, 400, "invalid request body")
		return false
	}
	return true
}
func validTabString(s string, max int) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\x00') && utf8.RuneCountInString(s) > 0 && utf8.RuneCountInString(s) <= max
}
func tabIDs(ids []string, min int) bool {
	if ids == nil || len(ids) < min || len(ids) > 50 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		parsed, err := uuid.Parse(id)
		if err != nil || seen[parsed.String()] {
			return false
		}
		seen[parsed.String()] = true
	}
	return true
}
func (s *Server) tabBegin(ctx context.Context, write bool) (pgx.Tx, error) {
	level := pgx.RepeatableRead
	if write {
		level = pgx.Serializable
	}
	return s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: level})
}
func lockTab(ctx context.Context, tx pgx.Tx, id, owner string) error {
	if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, owner); err != nil {
		return err
	}
	var found string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM tabs WHERE id=$1 AND owner_user_id=$2 AND ($3::text IS NULL OR edit_token=$3) FOR UPDATE`, id, owner, store.GuestToken(ctx)).Scan(&found); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT b.id FROM bill_sessions b JOIN tab_bills tb ON tb.bill_id=b.id WHERE tb.tab_id=$1 ORDER BY b.id FOR UPDATE OF b`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT p.id FROM people p JOIN tab_bills tb ON tb.bill_id=p.session_id WHERE tb.tab_id=$1 ORDER BY p.id FOR UPDATE OF p`, id)
	return err
}
func ownedBills(ctx context.Context, tx pgx.Tx, owner string, ids []string) error {
	for _, id := range ids {
		var x string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM bill_sessions WHERE id=$1 AND owner_user_id=$2 FOR UPDATE`, id, owner).Scan(&x); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return pgx.ErrNoRows
			}
			return err
		}
	}
	return nil
}

// The caller has locked the Tab and appended a fresh bill in this transaction.
func seedTabBillPeople(ctx context.Context, tx pgx.Tx, id, bill string) error {
	// Copy each confirmed participant once, excluding identities left over
	// from removed bills. Tab sort positions are unique even when names match.
	_, err := tx.Exec(ctx, `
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
	return err
}

func replaceTabBills(ctx context.Context, tx pgx.Tx, id string, ids []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM tab_bills WHERE tab_id=$1 AND NOT (bill_id=ANY($2::uuid[]))`, id, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tab_bills SET sort_order=-sort_order-1 WHERE tab_id=$1`, id); err != nil {
		return err
	}
	for i, b := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO tab_bills(tab_id,bill_id,sort_order) VALUES($1,$2,$3) ON CONFLICT(tab_id,bill_id) DO UPDATE SET sort_order=EXCLUDED.sort_order`, id, b, i); err != nil {
			return err
		}
	}
	return nil
}
func (s *Server) handleTabList(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT t.id::text,t.title,count(b.id),t.created_at,t.updated_at FROM tabs t LEFT JOIN tab_bills tb ON tb.tab_id=t.id LEFT JOIN bill_sessions b ON b.id=tb.bill_id AND b.owner_user_id=t.owner_user_id WHERE t.owner_user_id=$1 GROUP BY t.id ORDER BY t.updated_at DESC,t.id`, owner)
	if err != nil {
		tabError(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, title string
		var count int
		var created, updated any
		if err = rows.Scan(&id, &title, &count, &created, &updated); err != nil {
			tabError(w, err)
			return
		}
		out = append(out, map[string]any{"id": id, "title": title, "billCount": count, "createdAt": created, "updatedAt": updated})
	}
	if err = rows.Err(); err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}
func (s *Server) handleTabCreate(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Title   string   `json:"title"`
		BillIDs []string `json:"billIds"`
	}
	if !tabDecode(w, r, &body) {
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	if !validTabString(body.Title, 100) || !tabIDs(body.BillIDs, 1) {
		tabError(w, errTabInvalid)
		return
	}
	for i, id := range body.BillIDs {
		body.BillIDs[i] = uuid.MustParse(id).String()
	}
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, true)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, owner); err == nil {
		err = ownedBills(ctx, tx, owner, body.BillIDs)
	}
	var id string
	if err == nil {
		err = tx.QueryRow(ctx, `INSERT INTO tabs(owner_user_id,title) VALUES($1,$2) RETURNING id::text`, owner, body.Title).Scan(&id)
	}
	if err == nil {
		err = replaceTabBills(ctx, tx, id, body.BillIDs)
	}
	var d *tabDetail
	if err == nil {
		d, err = tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, d)
}
func (s *Server) handleTabGet(w http.ResponseWriter, r *http.Request) {
	id, owner, ok := requireTabEditor(w, r)
	if !ok {
		return
	}
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, false)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	d, err := tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeTabDetail(w, r, d)
}

type tabPatch struct {
	Payer           *tabPayerInput   `json:"payer"`
	Payment         *tabPaymentInput `json:"payment"`
	RemovePaymentID *string          `json:"removePaymentId"`
	Revision        string           `json:"revision"`
	Title           *string          `json:"title"`
	Notes           *string          `json:"notes"`
	BillIDs         *[]string        `json:"billIds"`
}

func (b *tabPatch) UnmarshalJSON(data []byte) error {
	type plain tabPatch
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw == nil {
		return errTabInvalid
	}
	for _, v := range raw {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return errTabInvalid
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*plain)(b))
}

func (s *Server) handleTabPatch(w http.ResponseWriter, r *http.Request) {
	id, owner, ok := requireTabEditor(w, r)
	if !ok {
		return
	}
	var b tabPatch
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	if !tabDecode(w, r, &b) {
		return
	}
	actions := 0
	for _, present := range []bool{b.Payer != nil, b.Payment != nil, b.RemovePaymentID != nil, b.Title != nil || b.Notes != nil || b.BillIDs != nil} {
		if present {
			actions++
		}
	}
	if b.Revision == "" || actions != 1 {
		tabError(w, errTabInvalid)
		return
	}
	if b.Title != nil {
		v := strings.TrimSpace(*b.Title)
		b.Title = &v
		if !validTabString(v, 100) {
			tabError(w, errTabInvalid)
			return
		}
	}
	if b.Notes != nil {
		v := strings.TrimSpace(*b.Notes)
		b.Notes = &v
		if !utf8.ValidString(v) || strings.ContainsRune(v, '\x00') || utf8.RuneCountInString(v) > 500 {
			tabError(w, errTabInvalid)
			return
		}
	}
	if _, guest := store.Guest(r.Context()); guest && (b.BillIDs != nil || b.Payer != nil || b.Payment != nil || b.RemovePaymentID != nil) {
		tabError(w, errTabInvalid)
		return
	}
	if b.BillIDs != nil && !tabIDs(*b.BillIDs, 0) {
		tabError(w, errTabInvalid)
		return
	}
	if b.BillIDs != nil {
		for i, id := range *b.BillIDs {
			(*b.BillIDs)[i] = uuid.MustParse(id).String()
		}
	}
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, true)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	err = lockTab(ctx, tx, id, owner)
	var d *tabDetail
	if err == nil {
		d, err = tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	}
	if err == nil && d.Revision != b.Revision {
		err = errTabConflict
	}
	if err == nil {
		err = b.applyPaymentChange(ctx, tx, d)
	}
	if err == nil && b.BillIDs != nil {
		err = ownedBills(ctx, tx, owner, *b.BillIDs)
		if err == nil {
			err = replaceTabBills(ctx, tx, id, *b.BillIDs)
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE tabs SET title=COALESCE($2,title),notes=CASE WHEN $3::text IS NULL THEN notes ELSE NULLIF($3,'') END,version=version+1,updated_at=now() WHERE id=$1`, id, b.Title, b.Notes)
	}
	if err == nil {
		d, err = tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeTabDetail(w, r, d)
}

type tabGroupInput struct {
	ID        *string  `json:"id"`
	Name      string   `json:"name"`
	PersonIDs []string `json:"personIds"`
}

func (g *tabGroupInput) UnmarshalJSON(data []byte) error {
	type plain tabGroupInput
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw == nil {
		return errTabInvalid
	}
	for _, v := range raw {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return errTabInvalid
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*plain)(g))
}

func (s *Server) handleTabPeople(w http.ResponseWriter, r *http.Request) {
	id, owner, ok := requireTabEditor(w, r)
	if !ok {
		return
	}
	var b struct {
		Revision string          `json:"revision"`
		People   []tabGroupInput `json:"people"`
	}
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	if !tabDecode(w, r, &b) {
		return
	}
	if b.Revision == "" || b.People == nil || len(b.People) > 10000 {
		tabError(w, errTabInvalid)
		return
	}
	for i := range b.People {
		g := &b.People[i]
		g.Name = strings.TrimSpace(g.Name)
		if !validTabString(g.Name, 50) || len(g.PersonIDs) == 0 || (g.ID != nil && !validUUID(*g.ID)) {
			tabError(w, errTabInvalid)
			return
		}
		if g.ID != nil {
			normalized := uuid.MustParse(*g.ID).String()
			g.ID = &normalized
		}
		for j, p := range g.PersonIDs {
			if !validUUID(p) {
				tabError(w, errTabInvalid)
				return
			}
			g.PersonIDs[j] = uuid.MustParse(p).String()
		}
	}
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, true)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	err = lockTab(ctx, tx, id, owner)
	var d *tabDetail
	if err == nil {
		d, err = tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	}
	if err == nil && d.Revision != b.Revision {
		err = errTabConflict
	}
	source := map[string]string{}
	existing := map[string]bool{}
	if err == nil {
		for _, p := range d.BillPeople {
			source[p.ID] = p.BillID
		}
		for _, p := range d.People {
			existing[p.ID] = true
		}
		seen := map[string]bool{}
		groups := map[string]bool{}
		for _, g := range b.People {
			if g.ID != nil {
				if !existing[*g.ID] || groups[*g.ID] {
					err = errTabConflict
				}
				groups[*g.ID] = true
			}
			for _, p := range g.PersonIDs {
				if _, ok := source[p]; !ok || seen[p] {
					err = errTabConflict
				}
				seen[p] = true
			}
		}
		// Never discard or silently transfer payments when combining people.
		// Keep a payer even after their last source bill has been removed.
		used := d.financialPeople()
		for _, p := range d.People {
			if used[p.ID] && !groups[p.ID] {
				if len(p.Contributions) > 0 {
					err = errTabPersonInUse
					break
				}
				b.People = append(b.People, tabGroupInput{ID: &p.ID, Name: p.Name})
			}
		}
		if len(seen) != len(source) {
			err = errTabConflict
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `DELETE FROM tab_person_mappings WHERE tab_id=$1`, id)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE tab_people SET sort_order=-sort_order-1 WHERE tab_id=$1`, id)
	}
	kept := []string{}
	if err == nil {
		for i, g := range b.People {
			var gid string
			if g.ID == nil {
				err = tx.QueryRow(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) VALUES($1,$2,$3) RETURNING id::text`, id, g.Name, i).Scan(&gid)
			} else {
				gid = *g.ID
				_, err = tx.Exec(ctx, `UPDATE tab_people SET name=$3,sort_order=$4 WHERE tab_id=$1 AND id=$2`, id, gid, g.Name, i)
			}
			if err != nil {
				break
			}
			kept = append(kept, gid)
			for _, p := range g.PersonIDs {
				_, err = tx.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, id, source[p], p, gid)
				if err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `DELETE FROM tab_people WHERE tab_id=$1 AND NOT (id=ANY($2::uuid[]))`, id, kept)
	}
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE tabs SET version=version+1,updated_at=now() WHERE id=$1`, id)
	}
	if err == nil {
		d, err = tabSnapshot(ctx, tx, id, owner, s.Cfg.PublicBaseURL)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	s.writeTabDetail(w, r, d)
}
func (s *Server) handleTabDelete(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	result, err := s.Pool.Exec(r.Context(), `DELETE FROM tabs WHERE id=$1 AND owner_user_id=$2`, id, owner)
	if err == nil && result.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) handleTabShare(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	ctx := r.Context()
	tx, err := s.tabBegin(ctx, true)
	if err != nil {
		tabError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var token *string
	err = tx.QueryRow(ctx, `SELECT share_token FROM tabs WHERE id=$1 AND owner_user_id=$2 FOR UPDATE`, id, owner).Scan(&token)
	if err == nil && r.Method == http.MethodDelete {
		_, err = tx.Exec(ctx, `UPDATE tabs SET share_token=NULL,view_token_hash=NULL WHERE id=$1 AND (share_token IS NOT NULL OR view_token_hash IS NOT NULL)`, id)
	} else if err == nil && (token == nil || strings.HasSuffix(r.URL.Path, "/rotate")) {
		buf := make([]byte, 16)
		_, err = rand.Read(buf)
		if err == nil {
			t := "tv_" + base64.RawURLEncoding.EncodeToString(buf)
			token = &t
			hash := sha256.Sum256([]byte(t))
			_, err = tx.Exec(ctx, `UPDATE tabs SET share_token=$2,view_token_hash=$3 WHERE id=$1`, id, t, hash[:])
		}
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		tabError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodDelete {
		w.WriteHeader(204)
		return
	}
	writeJSON(w, 200, map[string]any{"viewToken": *token, "shareUrl": s.Cfg.PublicBaseURL + "/t/" + *token, "shareLinkExists": true, "shareLinkAvailable": true})
}
