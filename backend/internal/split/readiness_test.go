package split

import "testing"

func TestReadyToShare(t *testing.T) {
	paid := int64(100)
	zero := int64(0)
	for _, tc := range []struct {
		name   string
		result Result
		paid   *int64
		want   bool
	}{
		{"complete", Result{DishCount: 1, People: []PersonBreakdown{{OwedCents: 100}}}, &paid, true},
		{"no total", Result{DishCount: 1, People: []PersonBreakdown{{OwedCents: 100}}}, nil, false},
		{"no items", Result{People: []PersonBreakdown{{OwedCents: 0}}}, &zero, false},
		{"no people", Result{DishCount: 1}, &zero, false},
		{"partial", Result{DishCount: 2, People: []PersonBreakdown{{OwedCents: 50}}, UnassignedDishIDs: []string{"other"}}, &paid, false},
		{"unassigned free item", Result{DishCount: 2, People: []PersonBreakdown{{OwedCents: 100}}, UnassignedDishIDs: []string{"free"}}, &paid, false},
		{"unreconciled", Result{DishCount: 1, People: []PersonBreakdown{{OwedCents: 99}}}, &paid, false},
		{"free bill complete", Result{DishCount: 1, People: []PersonBreakdown{{OwedCents: 0}}}, &zero, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.result.ReadyToShare(tc.paid); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
