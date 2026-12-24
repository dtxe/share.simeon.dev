package store

import (
	"context"
	"errors"
	"os"
	"testing"

	"share/backend/internal/db"
)

func dishTestBill(t *testing.T) (*Store, string, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to disposable Postgres")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var owner string
	if err := pool.QueryRow(ctx, `INSERT INTO users DEFAULT VALUES RETURNING id::text`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM bill_sessions WHERE owner_user_id=$1`, owner)
		pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, owner)
	})
	st := New(pool)
	bill, err := st.CreateSession(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	return st, bill.ID, owner
}

func TestDishChangesRecalculateSubtotal(t *testing.T) {
	st, id, owner := dishTestBill(t)
	ctx := t.Context()
	paid := int64(333)
	if err := st.UpdateSession(ctx, id, owner, SessionPatch{TotalPaidCents: &paid}); err != nil {
		t.Fatal(err)
	}
	check := func(want int64) {
		t.Helper()
		b, err := st.GetSession(ctx, id, owner)
		if err != nil || b.SubtotalCents != want || b.TotalPaidCents == nil || *b.TotalPaidCents != paid {
			t.Fatalf("want subtotal %d paid %d, got %+v, %v", want, paid, b, err)
		}
	}
	dishes, err := st.ReplaceDishes(ctx, id, owner, []NewDish{{Name: "Soup", UnitPriceCents: 300}, {Name: "Coupon", UnitPriceCents: -50}})
	if err != nil {
		t.Fatal(err)
	}
	check(250)
	free, err := st.AddDish(ctx, id, owner, NewDish{Name: "Water"})
	if err != nil {
		t.Fatal(err)
	}
	price := int64(325)
	if _, err := st.UpdateDish(ctx, dishes[0].ID, owner, nil, &price); err != nil {
		t.Fatal(err)
	}
	check(275)
	if err := st.DeleteDish(ctx, free.ID, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner: %v", err)
	}
	for i, d := range append(dishes, *free) {
		if err := st.DeleteDish(ctx, d.ID, owner); err != nil {
			t.Fatal(err)
		}
		check([]int64{-50, 0, 0}[i])
	}
	if err := st.DeleteDish(ctx, free.ID, owner); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeat delete: %v", err)
	}
	only, err := st.AddDish(ctx, id, owner, NewDish{Name: "Rice", UnitPriceCents: 110})
	if err != nil {
		t.Fatal(err)
	}
	check(110)
	if err := st.DeleteDish(ctx, only.ID, owner); err != nil {
		t.Fatal(err)
	}
	check(0)
}
