package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type tabPersonResolve struct {
	Revision    string  `json:"revision"`
	PersonID    string  `json:"personId"`
	TabPersonID *string `json:"tabPersonId"`
	Name        *string `json:"name"`
}

func (b *tabPersonResolve) UnmarshalJSON(data []byte) error {
	type plain tabPersonResolve
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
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

func (s *Server) handleTabPersonResolve(w http.ResponseWriter, r *http.Request) {
	owner, ok := requireUser(w, r)
	if !ok {
		return
	}
	id := chi.URLParam(r, "id")
	var b tabPersonResolve
	if !validUUID(id) {
		tabError(w, errTabInvalid)
		return
	}
	id = uuid.MustParse(id).String()
	if !tabDecode(w, r, &b) {
		return
	}
	if b.Revision == "" || !validUUID(b.PersonID) || (b.TabPersonID != nil && (!validUUID(*b.TabPersonID) || b.Name != nil)) {
		tabError(w, errTabInvalid)
		return
	}
	b.PersonID = uuid.MustParse(b.PersonID).String()
	if b.TabPersonID != nil {
		v := uuid.MustParse(*b.TabPersonID).String()
		b.TabPersonID = &v
	}
	if b.Name != nil {
		v := strings.TrimSpace(*b.Name)
		b.Name = &v
		if !validTabString(v, 50) {
			tabError(w, errTabInvalid)
			return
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
	var source *tabBillPerson
	if err == nil {
		for i := range d.BillPeople {
			if d.BillPeople[i].ID == b.PersonID {
				source = &d.BillPeople[i]
				break
			}
		}
		if source == nil {
			err = pgx.ErrNoRows
		} else if source.TabPersonID != nil {
			err = errTabConflict
		}
	}
	var target string
	if err == nil && b.TabPersonID != nil {
		err = tx.QueryRow(ctx, `SELECT id::text FROM tab_people WHERE tab_id=$1 AND id=$2`, id, *b.TabPersonID).Scan(&target)
	} else if err == nil {
		name := source.Name
		if b.Name != nil {
			name = *b.Name
		}
		name = strings.TrimSpace(name)
		if !validTabString(name, 50) {
			err = errTabInvalid
		} else {
			err = tx.QueryRow(ctx, `INSERT INTO tab_people(tab_id,name,sort_order) SELECT $1,$2,COALESCE(MAX(sort_order)+1,0) FROM tab_people WHERE tab_id=$1 RETURNING id::text`, id, name).Scan(&target)
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO tab_person_mappings(tab_id,bill_id,person_id,tab_person_id) VALUES($1,$2,$3,$4)`, id, source.BillID, b.PersonID, target)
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
	writeJSON(w, 200, d)
}
