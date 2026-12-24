package store

import (
	"errors"
	"testing"
)

func TestBillEditFencing(t *testing.T) {
	s, bill, owner := dishTestBill(t)
	ctx := t.Context()
	read := func() *BillSession {
		t.Helper()
		b, err := s.GetSession(ctx, bill, owner)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	initial := read()
	person, err := s.AddPerson(WithBillRevision(ctx, initial.BillRevision), bill, owner, "Sam")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddDish(WithBillRevision(ctx, initial.BillRevision), bill, owner, NewDish{Name: "stale"}); !errors.Is(err, ErrBillConflict) {
		t.Fatal(err)
	}
	dish, err := s.AddDish(ctx, bill, owner, NewDish{Name: "Rice", UnitPriceCents: 500})
	if err != nil {
		t.Fatal(err)
	}
	prior := read()
	if err = s.UpsertPortion(ctx, dish.ID, person.ID, owner, 1); err != nil {
		t.Fatal(err)
	}
	current := read()
	if prior.BillRevision == current.BillRevision {
		t.Fatal("portion did not bump revision")
	}
	err = s.ReplaceAssignments(ctx, bill, owner, []Assignment{{DishID: dish.ID, Shares: []Portion{{PersonID: person.ID, Shares: 1.25}, {PersonID: person.ID, Shares: 2}}}})
	if !errors.Is(err, ErrAssignment) {
		t.Fatal(err)
	}
	portions, err := s.ListPortions(ctx, bill, owner)
	if err != nil || len(portions) != 1 || portions[0].Shares != 1 || current.BillRevision != read().BillRevision {
		t.Fatal("failed batch changed portions", portions, err)
	}
	total := int64(500)
	if err = s.UpdateSession(ctx, bill, owner, SessionPatch{TotalPaidCents: &total}); err != nil {
		t.Fatal(err)
	}
	path := bill + "/original.jpg"
	revision, err := s.SetReceipt(ctx, bill, owner, path, "photo", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := s.ReplaceCompressedReceipt(ctx, bill, owner, path, bill+"/compressed.jpg"); !changed || err != nil {
		t.Fatal(err)
	}
	after := read()
	if after.BillRevision != revision || !after.ItemsNeedReview || !after.TotalNeedsReview || after.ReceiptKind != "photo" {
		t.Fatal(after)
	}
	if err = s.UpdateSession(WithBillRevision(ctx, revision), bill, owner, SessionPatch{ConfirmItems: true, TotalPaidCents: &total}); err != nil {
		t.Fatal(err)
	}
	after = read()
	if after.BillRevision == revision || after.ItemsNeedReview || after.TotalNeedsReview || after.TotalSource != "entered" {
		t.Fatal(after)
	}
	if _, err = s.Pool.Exec(ctx, "DELETE FROM receipt_deletion_queue WHERE path=$1", path); err != nil {
		t.Fatal(err)
	}
}
