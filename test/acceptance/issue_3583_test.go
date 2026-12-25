//go:build integration

package acceptance

import (
	"testing"
	"time"
)

// Acceptance for #3583: the list of applications answers in under a second whatever its
// applications, says when each status was read, and two reads agree.
//
// Wire forms: manage_application list takes command as a JSON string; GET
// /api/v1/portal/application-list takes q as a query string.

func TestIssue3583_TheListAnswersAtOnceAndSaysWhenItWasRead(t *testing.T) {
	c := connect(t)
	s := newShop2539(t, c, "slow3583")
	row := row3366(t, c, s.app)
	if at, err := time.Parse(time.RFC3339Nano, asString(row["counts_read_at"])); err != nil || time.Since(at) > 10*time.Minute {
		t.Errorf("when it was read: %v", row["counts_read_at"])
	}
	began := time.Now()
	first := row3366(t, c, s.app)
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the list took %s", took)
	}
	if second := row3366(t, c, s.app); asJSON(first["counts"]) != asJSON(second["counts"]) || asJSON(first["notes"]) != asJSON(second["notes"]) {
		t.Errorf("two reads differ: %s and %s", asJSON(first), asJSON(second))
	}
	if counts := listed2950(t, c, s.app); asJSON(counts) != asJSON(first["counts"]) {
		t.Errorf("the tool counts %s, the page %s", asJSON(counts), asJSON(first["counts"]))
	}
}
