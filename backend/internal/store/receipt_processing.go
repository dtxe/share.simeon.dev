package store

import (
	"context"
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
	if err := ApplyExtractedReceiptTx(ctx, tx, sessionID, ownerUserID, dishes, patch); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ApplyExtractedReceiptTx allows the worker to finish the scan job and write
// all dishes in one transaction, retaining any existing total and provenance.
func ApplyExtractedReceiptTx(ctx context.Context, tx pgx.Tx, sessionID, ownerUserID string, dishes []NewDish, patch SessionPatch) error {
	if _, err := LockBill(ctx, tx, sessionID, ownerUserID); err != nil {
		return err
	}
	if err := clearBillItems(ctx, tx, sessionID); err != nil {
		return err
	}
	var subtotal int64
	for i, d := range dishes {
		if _, err := tx.Exec(ctx, `INSERT INTO dishes (session_id,name,unit_price_cents,quantity,sort_order,source) VALUES ($1,$2,$3,1,$4,'llm_extracted')`, sessionID, d.Name, d.UnitPriceCents, i); err != nil {
			return err
		}
		subtotal += d.UnitPriceCents
	}
	_, err := tx.Exec(ctx, `UPDATE bill_sessions SET subtotal_cents=$2,
        restaurant_name=COALESCE($3,restaurant_name), bill_date=COALESCE($4,bill_date),
        total_source=CASE WHEN total_paid_cents IS NULL AND $5::bigint IS NOT NULL
            THEN COALESCE(NULLIF($6,''),'unknown') ELSE total_source END,
        total_paid_cents=COALESCE(total_paid_cents,$5),items_need_review=false,updated_at=now()
        WHERE id=$1`, sessionID, subtotal, patch.RestaurantName, patch.BillDate, patch.TotalPaidCents, patch.TotalSource)
	return err
}

// MarkCurrencyReview blocks rescans for the current image even after the
// extraction telemetry expires. No provider amounts or metadata are saved.
func (s *Store) MarkCurrencyReview(ctx context.Context, id, owner string) error {
	return s.withBillLock(ctx, owner, billByID, id, func(tx pgx.Tx, id string) error {
		_, err := tx.Exec(ctx, `UPDATE bill_sessions SET currency_review=true,
            items_need_review=true,total_needs_review=true,updated_at=now() WHERE id=$1`, id)
		return err
	})
}
