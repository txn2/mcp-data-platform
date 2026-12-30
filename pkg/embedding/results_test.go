package embedding

import "testing"

func TestResultsKeepsWhatHoldsTheWordsAndWhatIsNear(t *testing.T) {
	type item struct {
		name        string
		meaningOnly bool
		score       float64
	}
	got := Results("zqxvplume", []item{{"holds the word", false, 0.1}, {"far", true, 0.459}, {"near", true, 0.46}},
		func(i *item) (bool, float64) { return i.meaningOnly, i.score })
	if len(got) != 2 || got[0].name != "holds the word" || got[1].name != "near" {
		t.Errorf("results: %v", got)
	}
}
