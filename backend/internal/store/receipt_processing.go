package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// ApplyExtractedReceipt replaces items and fills receipt metadata atomically.
// Locking the owner row also prevents a concurrent total edit being overwritten.
func (s *Store) ApplyExtractedReceipt(ctx context.Context, sessionID, ownerUserID string, dishes []NewDish, patch SessionPatch) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `SELECT id::text FROM bill_sessions WHERE id=$1 AND owner_user_id=$2 FOR UPDATE`, sessionID, ownerUserID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM dishes WHERE session_id=$1`, sessionID); err != nil {
		return err
	}
	var subtotal int64
	for i, d := range dishes {
		if _, err = tx.Exec(ctx, `INSERT INTO dishes (session_id,name,unit_price_cents,quantity,sort_order,source) VALUES ($1,$2,$3,1,$4,'llm_extracted')`, sessionID, d.Name, d.UnitPriceCents, i); err != nil {
			return err
		}
		subtotal += d.UnitPriceCents
	}
	_, err = tx.Exec(ctx, `UPDATE bill_sessions SET subtotal_cents=$2, restaurant_name=COALESCE($3,restaurant_name), bill_date=COALESCE($4,bill_date),total_paid_cents=COALESCE(total_paid_cents,$5),updated_at=now(),expires_at=now()+interval '60 days' WHERE id=$1`, sessionID, subtotal, patch.RestaurantName, patch.BillDate, patch.TotalPaidCents)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
