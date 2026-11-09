package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"share/backend/internal/db"
)

func TestApplyExtractedReceiptAtomicAndOwnerScoped(t *testing.T) {
	url := os.Getenv("DOCUMENT_DATABASE_URL")
	if url == "" {
		t.Skip("set DOCUMENT_DATABASE_URL to disposable Postgres")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var user, other string
	for _, id := range []*string{&user, &other} {
		if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	defer pool.Exec(ctx, `DELETE FROM users WHERE id=$1 OR id=$2`, user, other)
	st := New(pool)
	sess, err := st.CreateSession(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM bill_sessions WHERE id=$1`, sess.ID)
	oldName := "old restaurant"
	oldTotal := int64(500)
	if err := st.ApplyExtractedReceipt(ctx, sess.ID, user, []NewDish{{Name: "old item", UnitPriceCents: 100}}, SessionPatch{RestaurantName: &oldName, TotalPaidCents: &oldTotal}); err != nil {
		t.Fatal(err)
	}
	newName := "new restaurant"
	newTotal := int64(1000)
	// A later insert failure must roll back the DELETE and all metadata.
	if err := st.ApplyExtractedReceipt(ctx, sess.ID, user, []NewDish{{Name: "valid", UnitPriceCents: 200}, {Name: "", UnitPriceCents: 100}}, SessionPatch{RestaurantName: &newName, TotalPaidCents: &newTotal}); err == nil {
		t.Fatal("invalid insert accepted")
	}
	dishes, _ := st.ListDishes(ctx, sess.ID, user)
	after, _ := st.GetSession(ctx, sess.ID, user)
	if len(dishes) != 1 || dishes[0].Name != "old item" || *after.RestaurantName != oldName || after.SubtotalCents != 100 {
		t.Fatalf("rollback failed: %+v %+v", dishes, after)
	}
	if err := st.ApplyExtractedReceipt(ctx, sess.ID, other, []NewDish{{Name: "intruder"}}, SessionPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner scope: %v", err)
	}
	if err := st.ApplyExtractedReceipt(ctx, sess.ID, user, []NewDish{{Name: "new item", UnitPriceCents: 200}}, SessionPatch{RestaurantName: &newName, TotalPaidCents: &newTotal}); err != nil {
		t.Fatal(err)
	}
	after, _ = st.GetSession(ctx, sess.ID, user)
	if *after.TotalPaidCents != oldTotal || *after.RestaurantName != newName || after.SubtotalCents != 200 {
		t.Fatalf("metadata application: %+v", after)
	}
}
