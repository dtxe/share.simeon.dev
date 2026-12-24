package split

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The frontend reads these exact fixtures too: no independent hand-written
// expectations that could accidentally bless different rounding algorithms.
func TestPreviewFixtures(t *testing.T) {
	data, err := os.ReadFile("testdata/preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name           string
		Dishes         []Dish
		Portions       []Portion
		PeopleIDs      []string
		TotalPaidCents int64
		Want           map[string]int64
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			for range 50 {
				slices.Reverse(tc.Portions)
				r := Compute(tc.Dishes, tc.Portions, tc.PeopleIDs, tc.TotalPaidCents)
				for _, person := range r.People {
					if person.OwedCents != tc.Want[person.PersonID] {
						t.Fatalf("%s owed %d, want %d", person.PersonID, person.OwedCents, tc.Want[person.PersonID])
					}
				}
			}
		})
	}
}
