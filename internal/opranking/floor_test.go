package opranking

import "testing"

func TestFloor(t *testing.T) {
	for query, want := range map[string]float64{
		"":                     0.46,
		" refunds ":            0.46,
		"late refunds":         0.45,
		"who sends goods back": 0.425,
	} {
		if got := Floor(query); got != want {
			t.Errorf("%q: floor %v, want %v", query, got, want)
		}
	}
}

func TestNearIsAtOrAboveTheFloor(t *testing.T) {
	if !Near("late refunds", 0.45) || Near("late refunds", 0.4499) {
		t.Error("the floor itself is a result, and what is below it is not")
	}
	// A cosine of 0.5 is 0.45 blended.
	if !NearCosine("late refunds", 0.51) || NearCosine("late refunds", 0.49) {
		t.Error("a cosine is judged on the blended scale")
	}
}
