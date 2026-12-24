package store

import (
	"errors"
	"slices"
	"testing"
)

func TestRestoreDishWithSharesOnce(t *testing.T) {
	st, id, owner := dishTestBill(t)
	ctx := t.Context()
	paid := int64(1100)
	if err := st.ApplyExtractedReceipt(ctx, id, owner, []NewDish{{Name: "Dumplings", UnitPriceCents: 800}}, SessionPatch{TotalPaidCents: &paid}); err != nil {
		t.Fatal(err)
	}
	var original string
	if err := st.Pool.QueryRow(ctx, `UPDATE dishes SET quantity=1.25 WHERE session_id=$1 RETURNING id::text`, id).Scan(&original); err != nil {
		t.Fatal(err)
	}
	shares := map[string]float64{}
	for _, n := range []float64{2.5, 1.25} {
		person, err := st.AddPerson(ctx, id, owner, "Alex")
		if err != nil {
			t.Fatal(err)
		}
		shares[person.ID] = n
		if err := st.UpsertPortion(ctx, original, person.ID, owner, n); err != nil {
			t.Fatal(err)
		}
	}
	_, before, err := st.GetBreakdown(ctx, id, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDish(ctx, original, owner); err != nil {
		t.Fatal(err)
	}
	removed, err := st.RecentlyRemoved(ctx, id, owner)
	if err != nil || len(removed) != 1 || removed[0].DishID != original || removed[0].Quantity != 1.25 {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	later, err := st.AddDish(ctx, id, owner, NewDish{Name: "Water"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateSession(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	restoreID := removed[0].DeletionID
	if err := st.RestoreDish(ctx, other.ID, owner, restoreID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other bill: %v", err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- st.RestoreDish(ctx, id, owner, restoreID) }()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrNotFound) {
		t.Fatalf("concurrent restore: %v, %v", first, second)
	}
	dishes, err := st.ListDishes(ctx, id, owner)
	if err != nil || len(dishes) != 2 || dishes[0].ID == original || dishes[0].Name != "Dumplings" || dishes[0].Source != "llm_extracted" || dishes[0].Quantity != 1.25 || dishes[1].ID != later.ID || dishes[1].SortOrder <= dishes[0].SortOrder {
		t.Fatalf("dishes=%+v err=%v", dishes, err)
	}
	portions, err := st.ListPortions(ctx, id, owner)
	if err != nil || len(portions) != 2 {
		t.Fatalf("portions=%+v err=%v", portions, err)
	}
	for _, p := range portions {
		if p.DishID != dishes[0].ID || p.Shares != shares[p.PersonID] {
			t.Fatalf("wrong portion %+v", p)
		}
	}
	bill, after, err := st.GetBreakdown(ctx, id, owner)
	if err != nil || bill.SubtotalCents != 1000 || !slices.Equal(before.People, after.People) {
		t.Fatalf("bill=%+v before=%+v after=%+v err=%v", bill, before, after, err)
	}
}

func TestRemovedDishLifetime(t *testing.T) {
	st, id, owner := dishTestBill(t)
	ctx := t.Context()
	recent := func(want int) []RemovedDish {
		t.Helper()
		items, err := st.RecentlyRemoved(ctx, id, owner)
		if err != nil || items == nil || len(items) != want {
			t.Fatalf("want %d entries, got %+v err=%v", want, items, err)
		}
		return items
	}
	person, err := st.AddPerson(ctx, id, owner, "Jo")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		d, err := st.AddDish(ctx, id, owner, NewDish{Name: "Coupon", UnitPriceCents: -int64(i)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 4 {
			if err := st.UpsertPortion(ctx, d.ID, person.ID, owner, 1); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.DeleteDish(ctx, d.ID, owner); err != nil {
			t.Fatal(err)
		}
	}
	items := recent(5)
	for i, r := range items {
		if r.UnitPriceCents != int64(i-5) {
			t.Fatalf("order: %+v", items)
		}
	}
	if err := st.DeletePerson(ctx, person.ID, owner); err != nil {
		t.Fatal(err)
	}
	recent(4)
	if err := st.RestoreDish(ctx, id, owner, items[1].DeletionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing person: %v", err)
	}
	expired := items[0].DeletionID
	if _, err := st.Pool.Exec(ctx, `UPDATE deleted_dishes SET expires_at=now() WHERE id=$1`, expired); err != nil {
		t.Fatal(err)
	}
	recent(3)
	if err := st.RestoreDish(ctx, id, owner, expired); !errors.Is(err, ErrRestoreConflict) {
		t.Fatalf("expired: %v", err)
	}
	if err := st.CleanupDeletedDishes(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.RestoreDish(ctx, id, owner, expired); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purge: %v", err)
	}
	if err := st.ApplyExtractedReceipt(ctx, id, owner, []NewDish{{Name: ""}}, SessionPatch{}); err == nil {
		t.Fatal("expected extraction failure")
	}
	recent(3)
	if err := st.RestoreDish(ctx, id, owner, items[3].DeletionID); err != nil {
		t.Fatal(err)
	}
	recent(2)
	if err := st.ApplyExtractedReceipt(ctx, id, owner, []NewDish{{Name: "Soup"}}, SessionPatch{}); err != nil {
		t.Fatal(err)
	}
	recent(0)
	d, err := st.AddDish(ctx, id, owner, NewDish{Name: "Tea"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDish(ctx, d.ID, owner); err != nil {
		t.Fatal(err)
	}
	recent(1)
	if _, err := st.ReplaceDishes(ctx, id, owner, nil); err != nil {
		t.Fatal(err)
	}
	recent(0)
}
