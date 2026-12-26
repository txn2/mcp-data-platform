//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3338: a person's own insights: what became of each, and correcting it
// or taking it back.
//
// Wire forms: a correction is strings and an array of references; no parameter
// admits a second form.

// TestIssue3338_ADeclinedInsightIsCorrectedAndSentAgain: its finder reads the
// reason, must change something, and it waits for a review again.
func TestIssue3338_ADeclinedInsightIsCorrectedAndSentAgain(t *testing.T) {
	finder, reviewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := nonce("acc3338")
	id := capture3022(t, finder, "Acceptance 3338: the "+word+" load is done by 5 AM.")
	row := named(rows(t, finder.got(insightsAPI+"/list?of=mine&q="+word), "items"), "id", id)
	if row == nil || row["status"] != "waiting" {
		t.Fatalf("in My insights: %v", row)
	}
	one := finder.got(insightsAPI + "/" + id)
	reviewer.does(http.StatusOK, http.MethodPost, insightsAPI+"/"+id+"/decision", asString(one["version"]), map[string]any{"decision": "decline", "note": "What about Mondays?"})

	one = finder.got(insightsAPI + "/" + id)
	if one["status"] != "declined" || under(one, "decision", "note") != "What about Mondays?" {
		t.Fatalf("after the decline: %v", one)
	}
	says(t, finder.does(http.StatusBadRequest, http.MethodPut, insightsAPI+"/"+id, asString(one["version"]), map[string]any{"text": one["text"]}), "The text is the same as the declined version.")
	again := finder.does(http.StatusOK, http.MethodPut, insightsAPI+"/"+id, asString(one["version"]), map[string]any{"text": "Acceptance 3338: the " + word + " load is done by 5 AM, on Mondays by 9."})
	if again["status"] != "waiting" || under(again, "declined_before", "note") != "What about Mondays?" {
		t.Errorf("sent again: %v", again)
	}
}

// TestIssue3338_TakenBackItIsGoneForEverybodyUntilUndone.
func TestIssue3338_TakenBackItIsGoneForEverybodyUntilUndone(t *testing.T) {
	finder, reviewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id := capture3022(t, finder, "Acceptance 3338: "+nonce("acc3338")+" is taken back.")
	done := finder.does(http.StatusOK, http.MethodPost, insightsAPI+"/"+id+"/take-back", "", nil)
	reviewer.does(http.StatusNotFound, http.MethodGet, insightsAPI+"/"+id, "", nil)
	finder.undoes(done)
	reviewer.got(insightsAPI + "/" + id)
}
