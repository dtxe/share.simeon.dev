package store

import (
	"errors"
	"testing"
)

func TestUndoDishEditPreservesIndependentChanges(t *testing.T) {
	st, id, owner := dishTestBill(t)
	ctx := t.Context()
	paid := int64(1100)
	if err := st.ApplyExtractedReceipt(ctx, id, owner, []NewDish{{Name: "Soup", UnitPriceCents: 800}}, SessionPatch{TotalPaidCents: &paid}); err != nil {
		t.Fatal(err)
	}
	dishes, err := st.ListDishes(ctx, id, owner)
	if err != nil {
		t.Fatal(err)
	}
	dish := dishes[0]
	person, err := st.AddPerson(ctx, id, owner, "Sam")
	if err != nil {
		t.Fatal(err)
	}
	edit := func(name *string, price *int64) string {
		t.Helper()
		key, err := st.UpdateDish(ctx, dish.ID, owner, name, price)
		if err != nil || key == "" {
			t.Fatalf("edit=%q err=%v", key, err)
		}
		return key
	}
	undo := func(key string, want error) {
		t.Helper()
		if err := st.UndoDishEdit(ctx, id, owner, key); !errors.Is(err, want) {
			t.Fatalf("undo %s: %v, want %v", key, err, want)
		}
	}
	check := func(name string, price int64) {
		t.Helper()
		items, err := st.ListDishes(ctx, id, owner)
		if err != nil || len(items) != 1 {
			t.Fatalf("items=%v err=%v", items, err)
		}
		expected := dish
		expected.Name, expected.UnitPriceCents = name, price
		if items[0] != expected {
			t.Fatalf("got %+v want %+v", items[0], expected)
		}
		bill, err := st.GetSession(ctx, id, owner)
		if err != nil || bill.SubtotalCents != price || *bill.TotalPaidCents != paid {
			t.Fatalf("bill=%+v err=%v", bill, err)
		}
		portions, err := st.ListPortions(ctx, id, owner)
		if err != nil || len(portions) != 1 || portions[0].Shares != 1.25 {
			t.Fatalf("portions=%+v err=%v", portions, err)
		}
	}
	if key, err := st.UpdateDish(ctx, dish.ID, owner, &dish.Name, &dish.UnitPriceCents); err != nil || key != "" {
		t.Fatalf("no-op %q: %v", key, err)
	}
	free, discount := int64(0), int64(-100)
	name := "Noodles"
	priceID := edit(&dish.Name, &free)
	nameID := edit(&name, nil)
	if err := st.UpsertPortion(ctx, dish.ID, person.ID, owner, 1.25); err != nil {
		t.Fatal(err)
	}
	available, err := st.RecentDishEdits(ctx, id, owner)
	if err != nil || len(available) != 2 || available[1].PreviousName != nil || available[0].PreviousUnitPriceCents != nil {
		t.Fatalf("edits=%+v err=%v", available, err)
	}
	undo(priceID, nil)
	check(name, 800)
	undo(priceID, ErrNotFound)
	undo(nameID, nil)
	check("Soup", 800)

	both := edit(&name, &free)
	second := edit(nil, &discount)
	third := edit(nil, &free)
	undo(both, ErrEditConflict) // same current price, but two later writes
	check(name, 0)
	undo(third, nil)
	check(name, -100)
	undo(second, nil)
	check(name, 0)
	undo(both, nil)
	check("Soup", 800)
}

func TestDishEditHistoryLifetime(t *testing.T) {
	st, id, owner := dishTestBill(t)
	ctx := t.Context()
	dish, err := st.AddDish(ctx, id, owner, NewDish{Name: "Rice"})
	if err != nil {
		t.Fatal(err)
	}
	recent := func(n int) []DishEdit {
		t.Helper()
		items, err := st.RecentDishEdits(ctx, id, owner)
		if err != nil || items == nil || len(items) != n {
			t.Fatalf("edits=%+v err=%v want %d", items, err, n)
		}
		return items
	}
	var first string
	for price := int64(1); price <= 6; price++ {
		key, err := st.UpdateDish(ctx, dish.ID, owner, nil, &price)
		if err != nil {
			t.Fatal(err)
		}
		if price == 1 {
			first = key
		}
	}
	if err := st.UndoDishEdit(ctx, id, owner, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pruning: %v", err)
	}
	latest := recent(1)[0]
	if err := st.DeleteDish(ctx, dish.ID, owner); err != nil {
		t.Fatal(err)
	}
	recent(0)
	if err := st.UndoDishEdit(ctx, id, owner, latest.EditID); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("deleted: %v", err)
	}
	removed, err := st.RecentlyRemoved(ctx, id, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RestoreDish(ctx, id, owner, removed[0].DeletionID); err != nil {
		t.Fatal(err)
	}
	rebound := recent(1)[0]
	if rebound.DishID == dish.ID || rebound.EditID == latest.EditID || !latest.ExpiresAt.Equal(rebound.ExpiresAt) {
		t.Fatalf("rebound=%+v", rebound)
	}
	if err := st.UndoDishEdit(ctx, id, owner, rebound.EditID); err != nil {
		t.Fatal(err)
	}
	next := recent(1)[0]
	if next.UnitPriceCents != 5 {
		t.Fatalf("restored edit=%+v", next)
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE dish_edits SET expires_at=now() WHERE session_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	recent(0)
	if err := st.UndoDishEdit(ctx, id, owner, next.EditID); !errors.Is(err, ErrEditConflict) {
		t.Fatalf("expired: %v", err)
	}
	if err := st.CleanupDishEdits(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.UndoDishEdit(ctx, id, owner, next.EditID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cleanup: %v", err)
	}
	name := "Rice bowl"
	key, err := st.UpdateDish(ctx, next.DishID, owner, &name, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReplaceDishes(ctx, id, owner, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.UndoDishEdit(ctx, id, owner, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replacement: %v", err)
	}
}
