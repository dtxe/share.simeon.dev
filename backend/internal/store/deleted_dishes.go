package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrRestoreConflict = errors.New("store: item can no longer be restored")

// RemovedDish is the owner-only projection. Saved assignments never leave the database.
type RemovedDish struct {
	DeletionID     string    `json:"deletionId"`
	DishID         string    `json:"dishId"`
	Name           string    `json:"name"`
	UnitPriceCents int64     `json:"unitPriceCents"`
	Quantity       float64   `json:"quantity"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

func (s *Store) RecentlyRemoved(ctx context.Context, billID, owner string) ([]RemovedDish, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT r.id::text,r.dish_id::text,r.name,r.unit_price_cents,r.quantity,r.expires_at
		FROM deleted_dishes r JOIN bill_sessions b ON b.id=r.session_id
		WHERE r.session_id=$1 AND b.owner_user_id=$2 AND r.expires_at > statement_timestamp()
		ORDER BY r.deletion_order DESC
	`, billID, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RemovedDish])
}

// Snapshot before the portions cascade. The bill lock serializes assignment
// writes and makes pruning deterministic even for two deletes at once.
func saveRemovedDish(ctx context.Context, tx pgx.Tx, billID, dishID string) error {
	tag, err := tx.Exec(ctx, `
		INSERT INTO deleted_dishes (session_id,dish_id,name,unit_price_cents,quantity,sort_order,source,portions)
		SELECT session_id,id,name,unit_price_cents,quantity,sort_order,source,
			   COALESCE((SELECT jsonb_object_agg(person_id,shares) FROM portions WHERE dish_id=d.id),'{}')
		FROM dishes d WHERE d.session_id=$1 AND d.id=$2
	`, billID, dishID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(ctx, `
		DELETE FROM deleted_dishes WHERE id IN (
			SELECT id FROM deleted_dishes WHERE session_id=$1 ORDER BY deletion_order DESC OFFSET 5
		)
	`, billID)
	return err
}

// RestoreDish uses a fresh dish ID so stale writes targeting the removed item
// cannot modify its replacement. A failed restore leaves the snapshot intact.
func (s *Store) RestoreDish(ctx context.Context, billID, owner, deletionID string) error {
	return s.withBillLock(ctx, owner, billByID, billID, func(tx pgx.Tx, billID string) error {
		var valid bool
		err := tx.QueryRow(ctx, `
			SELECT expires_at > clock_timestamp() AND NOT EXISTS (
				SELECT 1 FROM jsonb_object_keys(r.portions) AS saved(person_id)
				WHERE NOT EXISTS (
					SELECT 1 FROM people WHERE id=saved.person_id::uuid AND session_id=r.session_id
				)
			)
			FROM deleted_dishes r WHERE id=$1 AND session_id=$2 FOR UPDATE
		`, deletionID, billID).Scan(&valid)
		if err != nil {
			return noRows(err)
		}
		if !valid {
			return ErrRestoreConflict
		}

		var dishID string
		err = tx.QueryRow(ctx, `
			INSERT INTO dishes (session_id,name,unit_price_cents,quantity,sort_order,source)
			SELECT session_id,name,unit_price_cents,quantity,sort_order,source
			FROM deleted_dishes WHERE id=$1 AND session_id=$2 RETURNING id::text
		`, deletionID, billID).Scan(&dishID)
		if err != nil {
			return err
		}
		// Restore the edit chain without extending its deadlines. Fresh IDs
		// prevent a stale Undo request from targeting the replacement.
		if _, err = tx.Exec(ctx, `
			UPDATE dish_edits e SET dish_id=$3,id=gen_random_uuid()
			FROM deleted_dishes r WHERE r.id=$1 AND r.session_id=$2
			AND e.session_id=r.session_id AND e.dish_id=r.dish_id
		`, deletionID, billID, dishID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			WITH saved AS (
				DELETE FROM deleted_dishes WHERE id=$1 AND session_id=$2 RETURNING portions
			)
			INSERT INTO portions (dish_id,person_id,shares)
			SELECT $3,p.key::uuid,p.value::numeric FROM saved, jsonb_each_text(saved.portions) p
		`, deletionID, billID, dishID)
		if err != nil {
			return err
		}
		return recalculateSubtotal(ctx, tx, billID)
	})
}

func (s *Store) CleanupDeletedDishes(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM deleted_dishes WHERE expires_at <= statement_timestamp()`)
	return err
}
