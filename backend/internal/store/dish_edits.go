package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrEditConflict = errors.New("store: edit can no longer be undone")

// DishEdit shows the current item and only the fields this undo would change.
type DishEdit struct {
	EditID                 string    `json:"editId"`
	DishID                 string    `json:"dishId"`
	Name                   string    `json:"name"`
	UnitPriceCents         int64     `json:"unitPriceCents"`
	PreviousName           *string   `json:"previousName"`
	PreviousUnitPriceCents *int64    `json:"previousUnitPriceCents"`
	ExpiresAt              time.Time `json:"expiresAt"`
}

// Compare both the saved value and the edit order. A price changing from A to
// B to C to B must not make the first edit eligible again. Independent edits
// (e.g. a rename after a price change) can be undone in either order.
const undoableEdit = `
	e.expires_at > statement_timestamp()
	AND (e.new_name IS NULL OR e.new_name = d.name)
	AND (e.new_price IS NULL OR e.new_price = d.unit_price_cents)
	AND NOT EXISTS (
		SELECT 1 FROM dish_edits newer
		WHERE newer.session_id=e.session_id AND newer.dish_id=e.dish_id
		  AND newer.edit_order > e.edit_order
		  AND ((e.new_name IS NOT NULL AND newer.new_name IS NOT NULL)
		    OR (e.new_price IS NOT NULL AND newer.new_price IS NOT NULL))
	)`

func (s *Store) RecentDishEdits(ctx context.Context, billID, owner string) ([]DishEdit, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT e.id::text,d.id::text,d.name,d.unit_price_cents,e.old_name,e.old_price,e.expires_at
		FROM dish_edits e
		JOIN dishes d ON d.id=e.dish_id AND d.session_id=e.session_id
		JOIN bill_sessions b ON b.id=e.session_id
		WHERE b.id=$1 AND b.owner_user_id=$2 AND `+undoableEdit+`
		ORDER BY e.edit_order DESC
	`, billID, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DishEdit])
}

// UpdateDish returns the edit ID for the quick Undo button, or "" for a no-op.
func (s *Store) UpdateDish(ctx context.Context, dishID, owner string, name *string, price *int64) (string, error) {
	var editID string
	err := s.withBillLock(ctx, owner, billForDish, dishID, func(tx pgx.Tx, billID string) error {
		return (&BillEditor{tx, billID}).UpdateDish(ctx, dishID, name, price, &editID)
	})
	return editID, err
}

func (b *BillEditor) UpdateDish(ctx context.Context, dishID string, name *string, price *int64, editID *string) error {
	tx, billID := b.tx, b.id
	if editID == nil {
		editID = new(string)
	}
	var oldName string
	var oldPrice int64
	err := tx.QueryRow(ctx, `SELECT name,unit_price_cents FROM dishes WHERE id=$1 AND session_id=$2`, dishID, billID).Scan(&oldName, &oldPrice)
	if err != nil {
		return noRows(err)
	}
	var previousName *string
	var previousPrice *int64
	if name != nil && *name != oldName {
		previousName = &oldName
	} else {
		name = nil
	}
	if price != nil && *price != oldPrice {
		previousPrice = &oldPrice
	} else {
		price = nil
	}
	if name == nil && price == nil {
		return nil
	}
	err = tx.QueryRow(ctx, `
			INSERT INTO dish_edits(session_id,dish_id,old_name,new_name,old_price,new_price)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text
		`, billID, dishID, previousName, name, previousPrice, price).Scan(editID)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
			DELETE FROM dish_edits WHERE id IN (
				SELECT id FROM dish_edits WHERE session_id=$1 ORDER BY edit_order DESC OFFSET 5
			)
		`, billID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
			UPDATE dishes SET name=COALESCE($3,name),unit_price_cents=COALESCE($4,unit_price_cents)
			WHERE id=$1 AND session_id=$2
		`, dishID, billID, name, price); err != nil {
		return err
	}
	return recalculateSubtotal(ctx, tx, billID)
}

func (s *Store) UndoDishEdit(ctx context.Context, billID, owner, editID string) error {
	return s.withBillLock(ctx, owner, billByID, billID, func(tx pgx.Tx, billID string) error {
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM dish_edits WHERE id=$1 AND session_id=$2 FOR UPDATE`, editID, billID).Scan(&id)
		if err != nil {
			return noRows(err)
		}
		tag, err := tx.Exec(ctx, `
			UPDATE dishes d SET name=COALESCE(e.old_name,d.name),
				unit_price_cents=COALESCE(e.old_price,d.unit_price_cents)
			FROM dish_edits e WHERE e.id=$1 AND e.session_id=$2
				AND d.id=e.dish_id AND d.session_id=e.session_id AND `+undoableEdit, id, billID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrEditConflict
		}
		if _, err := tx.Exec(ctx, `DELETE FROM dish_edits WHERE id=$1`, id); err != nil {
			return err
		}
		return recalculateSubtotal(ctx, tx, billID)
	})
}

func (s *Store) CleanupDishEdits(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM dish_edits WHERE expires_at <= statement_timestamp()`)
	return err
}
