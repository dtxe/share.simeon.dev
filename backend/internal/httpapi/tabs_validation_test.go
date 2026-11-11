package httpapi

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTabInputBounds(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		max         int
		want        bool
	}{
		{"empty", "", 100, false},
		{"unicode title limit", strings.Repeat("é", 100), 100, true},
		{"title too long", strings.Repeat("é", 101), 100, false},
		{"name limit", strings.Repeat("😀", 50), 50, true},
		{"name too long", strings.Repeat("😀", 51), 50, false},
		{"NUL", "bad\x00text", 100, false},
		{"invalid UTF-8", string([]byte{0xff}), 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validTabString(tc.value, tc.max); got != tc.want {
				t.Fatalf("valid = %v, want %v", got, tc.want)
			}
		})
	}
	ids := make([]string, 51)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	if !tabIDs(ids[:50], 2) || tabIDs(ids, 2) {
		t.Fatal("membership must be bounded to 50 bills")
	}
	if tabIDs(ids[:1], 2) || !tabIDs([]string{}, 0) || tabIDs(nil, 0) {
		t.Fatal("creation and saved-empty membership rules differ")
	}
	if tabIDs([]string{ids[0], "urn:uuid:" + ids[0]}, 2) {
		t.Fatal("alternate UUID spellings cannot duplicate membership")
	}
}
