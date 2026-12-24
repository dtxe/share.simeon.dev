package store

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/jackc/pgx/v5"
)

var ErrBillConflict = errors.New("stale bill revision")
var ErrAssignment = errors.New("invalid assignment")

type billRevisionKey struct{}

func WithBillRevision(ctx context.Context, revision string) context.Context {
	return context.WithValue(ctx, billRevisionKey{}, revision)
}

func ExpectedBillRevision(ctx context.Context) string {
	v, _ := ctx.Value(billRevisionKey{}).(string)
	return v
}

// BillEditor is bound to an authorized, locked parent row. The revision is
// compared once for the entire batch, before any child is touched.
type BillEditor struct {
	tx pgx.Tx
	id string
}

func LockBill(ctx context.Context, tx pgx.Tx, id, owner string) (*BillEditor, error) {
	return lockBill(ctx, tx, id, owner, billByID)
}

func lockBill(ctx context.Context, tx pgx.Tx, id, owner, lookup string) (*BillEditor, error) {
	var revision string
	err := tx.QueryRow(ctx, `SELECT id::text,bill_revision::text FROM bill_sessions WHERE id=`+lookup+` AND `+billAccess+` FOR UPDATE`, id, owner, GuestToken(ctx)).Scan(&id, &revision)
	if err != nil {
		return nil, noRows(err)
	}
	if expected := ExpectedBillRevision(ctx); expected != "" && expected != revision {
		return nil, ErrBillConflict
	}
	return &BillEditor{tx, id}, nil
}

func (b *BillEditor) Patch(ctx context.Context, p SessionPatch) error {
	if p.Notes != nil {
		if _, guest := Guest(ctx); guest {
			return ErrNotFound
		}
		notes := strings.TrimSpace(*p.Notes)
		p.Notes = &notes
	}
	_, err := b.tx.Exec(ctx, `UPDATE bill_sessions SET
 title=COALESCE($2,title), notes=CASE WHEN $3::text IS NULL THEN notes ELSE NULLIF($3,'') END,
 restaurant_name=COALESCE($4,restaurant_name),bill_date=COALESCE($5,bill_date),
 total_paid_cents=COALESCE($6,total_paid_cents),
 total_source=CASE WHEN $6::bigint IS NULL THEN total_source ELSE 'entered' END,
 total_needs_review=total_needs_review AND $6::bigint IS NULL,
 items_need_review=items_need_review AND NOT $7,updated_at=now() WHERE id=$1`,
		b.id, p.Title, p.Notes, p.RestaurantName, p.BillDate, p.TotalPaidCents, p.ConfirmItems)
	return err
}

func (b *BillEditor) AddPerson(ctx context.Context, name string) (*Person, error) {
	p := &Person{SessionID: b.id, Name: name}
	err := b.tx.QueryRow(ctx, `INSERT INTO people(session_id,name,sort_order) SELECT $1,$2,COALESCE(max(sort_order),-1)+1 FROM people WHERE session_id=$1 RETURNING id::text,sort_order`, b.id, name).Scan(&p.ID, &p.SortOrder)
	return p, err
}

func (b *BillEditor) change(ctx context.Context, query string, args ...any) error {
	tag, err := b.tx.Exec(ctx, query, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (b *BillEditor) RenamePerson(ctx context.Context, id, name string) error {
	return b.change(ctx, `UPDATE people SET name=$3 WHERE session_id=$1 AND id=$2`, b.id, id, name)
}

func (b *BillEditor) DeletePerson(ctx context.Context, id string) error {
	if _, err := b.tx.Exec(ctx, `DELETE FROM deleted_dishes WHERE session_id=$1 AND portions ? ($2::uuid)::text`, b.id, id); err != nil {
		return err
	}
	return b.change(ctx, `DELETE FROM people WHERE session_id=$1 AND id=$2`, b.id, id)
}

func (b *BillEditor) AddDish(ctx context.Context, d NewDish) (*Dish, error) {
	if d.Source == "" {
		d.Source = "manual"
	}
	row := &Dish{SessionID: b.id, Name: d.Name, UnitPriceCents: d.UnitPriceCents, Quantity: 1, Source: d.Source}
	err := b.tx.QueryRow(ctx, `INSERT INTO dishes(session_id,name,unit_price_cents,source,sort_order)
 SELECT $1,$2,$3,$4,COALESCE(max(sort_order),-1)+1 FROM (
 SELECT sort_order FROM dishes WHERE session_id=$1 UNION ALL
 SELECT sort_order FROM deleted_dishes WHERE session_id=$1 AND expires_at > statement_timestamp()
 ) positions RETURNING id::text,sort_order`, b.id, d.Name, d.UnitPriceCents, d.Source).Scan(&row.ID, &row.SortOrder)
	return row, err
}

func (b *BillEditor) DeleteDish(ctx context.Context, id string) error {
	if err := saveRemovedDish(ctx, b.tx, b.id, id); err != nil {
		return err
	}
	return b.change(ctx, `DELETE FROM dishes WHERE session_id=$1 AND id=$2`, b.id, id)
}

func (b *BillEditor) RefreshSubtotal(ctx context.Context) error {
	return recalculateSubtotal(ctx, b.tx, b.id)
}

func (b *BillEditor) upsert(ctx context.Context, dishID, personID string, shares float64) error {
	return b.change(ctx, `INSERT INTO portions(dish_id,person_id,shares) SELECT d.id,p.id,$4
 FROM dishes d JOIN people p ON p.session_id=d.session_id WHERE d.session_id=$1 AND d.id=$2 AND p.id=$3
 ON CONFLICT(dish_id,person_id) DO UPDATE SET shares=$4,updated_at=now()`, b.id, dishID, personID, shares)
}

type Assignment struct {
	DishID string    `json:"dishId"`
	Shares []Portion `json:"shares"`
}

func (b *BillEditor) ReplaceAssignments(ctx context.Context, assignments []Assignment) error {
	seen := map[string]bool{}
	for _, a := range assignments {
		if a.Shares == nil || seen[a.DishID] {
			return ErrAssignment
		}
		seen[a.DishID] = true
		var found bool
		if err := b.tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM dishes WHERE id=$1 AND session_id=$2)`, a.DishID, b.id).Scan(&found); err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		if _, err := b.tx.Exec(ctx, `DELETE FROM portions WHERE dish_id=$1`, a.DishID); err != nil {
			return err
		}
		people := map[string]bool{}
		for _, p := range a.Shares {
			if people[p.PersonID] || (p.DishID != "" && p.DishID != a.DishID) || p.Shares < 0 || p.Shares > 100 || math.Round(p.Shares*100)/100 != p.Shares {
				return ErrAssignment
			}
			people[p.PersonID] = true
			if err := b.upsert(ctx, a.DishID, p.PersonID, p.Shares); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) ReplaceAssignments(ctx context.Context, billID, ownerID string, assignments []Assignment) error {
	return s.withBillLock(ctx, ownerID, billByID, billID, func(tx pgx.Tx, id string) error { return (&BillEditor{tx, id}).ReplaceAssignments(ctx, assignments) })
}

func SetReceiptTx(ctx context.Context, tx pgx.Tx, id, ownerID, path, kind string, digest []byte) (string, error) {
	if _, err := LockBill(ctx, tx, id, ownerID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO receipt_deletion_queue(path) SELECT receipt_image_path FROM bill_sessions WHERE id=$1 AND receipt_image_path IS NOT NULL AND receipt_image_path<>$2 ON CONFLICT(path) DO NOTHING`, id, path); err != nil {
		return "", err
	}
	var revision string
	err := tx.QueryRow(ctx, `UPDATE bill_sessions SET receipt_image_path=$2,receipt_kind=$3,photo_digest=$4,
 receipt_image_compressed=false,updated_at=now(),
 items_need_review=EXISTS(SELECT FROM dishes WHERE session_id=$1),
 total_needs_review=total_paid_cents IS NOT NULL WHERE id=$1 RETURNING bill_revision::text`, id, path, kind, digest).Scan(&revision)
	return revision, err
}

func (s *Store) SetReceipt(ctx context.Context, id, ownerID, path, kind string, digest []byte) (string, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,9062))`, ownerID); err != nil {
		return "", err
	}
	revision, err := SetReceiptTx(ctx, tx, id, ownerID, path, kind, digest)
	if err != nil {
		return "", err
	}
	return revision, tx.Commit(ctx)
}
