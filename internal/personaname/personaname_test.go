package personaname

import (
	"slices"
	"testing"
)

func TestHolds(t *testing.T) {
	joined := "eng" + Separator + "sales"
	for _, tc := range []struct {
		name, want string
		holds      bool
	}{
		{"eng", "eng", true},
		{joined, "sales", true},
		{joined, "eng", true},
		{joined, "ops", false},
		{joined, joined, true},
		{"engineering", "eng", false},
		{"", "eng", false},
		{"eng", "", false},
	} {
		if got := Holds(tc.name, tc.want); got != tc.holds {
			t.Errorf("Holds(%q, %q) = %v", tc.name, tc.want, got)
		}
	}
	if !HoldsAny(joined, []string{"ops", "sales"}) || HoldsAny(joined, []string{"ops"}) {
		t.Error("HoldsAny is Holds for any of the names")
	}
}

func TestNamesAndPrimary(t *testing.T) {
	joined := "eng" + Separator + "sales"
	if got := Names(joined); !slices.Equal(got, []string{"eng", "sales"}) {
		t.Errorf("Names = %v", got)
	}
	if got := Names(""); got == nil || len(got) != 0 {
		t.Errorf("an empty name holds no persona and is [], never nil: %#v", got)
	}
	if Primary(joined) != "eng" || Primary("eng") != "eng" {
		t.Error("the primary persona is the first")
	}
}

func BenchmarkHolds(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = Holds("analyst", "admin")
	}
}
