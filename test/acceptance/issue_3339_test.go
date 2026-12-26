//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3339: the insights that wait for a review.
//
// Wire forms: a decision is strings; the decision on several is an array of ids
// and an object with the reason. No parameter admits a second form.

// TestIssue3339_ADecisionLeavesTheListAndCanBeUndone.
func TestIssue3339_ADecisionLeavesTheListAndCanBeUndone(t *testing.T) {
	finder, reviewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := nonce("acc3339")
	id := capture3022(t, finder, "Acceptance 3339: "+word+" waits for a review.")
	waiting := func() map[string]any {
		return named(rows(t, reviewer.got(insightsAPI+"/list?of=review&q="+word), "items"), "id", id)
	}
	row := waiting()
	if row == nil || row["found_by"] != devOwnerEmail {
		t.Fatalf("the insight that waits: %v", row)
	}
	done := reviewer.does(http.StatusOK, http.MethodPost, insightsAPI+"/"+id+"/decision", asString(row["version"]), map[string]any{"decision": "approve"})
	if done["status"] != "approved" || waiting() != nil {
		t.Errorf("after approving it: %v", done)
	}
	reviewer.undoes(done)
	if waiting() == nil {
		t.Error("undone, it does not wait again")
	}
	// Somebody corrects it while a reviewer reads it.
	finder.does(http.StatusOK, http.MethodPut, insightsAPI+"/"+id, "", map[string]any{"text": "Acceptance 3339: " + word + " says something else now."})
	stale := reviewer.does(http.StatusConflict, http.MethodPost, insightsAPI+"/"+id+"/decision", asString(row["version"]), map[string]any{"decision": "approve"})
	if stale["changed_by"] != devOwnerEmail {
		t.Errorf("the refusal does not say who changed it: %v", stale)
	}
}

// TestIssue3339_SeveralAreDeclinedWithOneReason, and declining needs one.
func TestIssue3339_SeveralAreDeclinedWithOneReason(t *testing.T) {
	finder, reviewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	word := nonce("acc3339")
	a, b := capture3022(t, finder, "Acceptance 3339: "+word+" the first one."), capture3022(t, finder, "Acceptance 3339: a different fact on "+word+" and stores.")
	ids := []any{a, b, "not-there"}
	says(t, reviewer.does(http.StatusBadRequest, http.MethodPost, insightsAPI+"/bulk", "", map[string]any{"action": "decline", "ids": ids}), "Enter a reason.")
	out := reviewer.does(http.StatusOK, http.MethodPost, insightsAPI+"/bulk", "", map[string]any{"action": "decline", "ids": ids, "args": map[string]any{"reason": "It was true last year."}})
	if applied, _ := out["applied"].([]any); len(applied) != 2 || len(rows(t, out, "skipped")) != 1 {
		t.Errorf("declining three, one of which is not there: %v", out)
	}
	if under(finder.got(insightsAPI+"/"+b), "decision", "note") != "It was true last year." {
		t.Error("the finder does not read the reason")
	}
}

// TestIssue3339_WhoDoesNotReviewSeesNothingOfIt.
func TestIssue3339_WhoDoesNotReviewSeesNothingOfIt(t *testing.T) {
	id := capture3022(t, connectAs(t, devOwnerAPIKey), "Acceptance 3339: "+nonce("acc3339")+" is not for analysts.")
	analyst := connectAs(t, devAnalystKey)
	for path, status := range map[string]int{"/list?of=review": http.StatusForbidden, "/list?of=everyone": http.StatusForbidden, "/" + id: http.StatusNotFound} {
		if got, out := analyst.rest(http.MethodGet, insightsAPI+path, http.NoBody); got != status && got != http.StatusForbidden {
			t.Errorf("an analyst asks for %s: %d %v", path, got, out)
		}
	}
}

// TestIssue3339_OnlyAReviewDecides: the decision on an insight is a review's,
// and its text stays as it was approved.
func TestIssue3339_OnlyAReviewDecides(t *testing.T) {
	finder, reviewer, word := connectAs(t, devPeerAPIKey), connectAs(t, devOwnerAPIKey), nonce("acc3339")
	id := captureMemory1625(t, finder, "The "+word+" is counted when it is paid.", "business_knowledge", nil)
	finder.call("memory_manage", map[string]any{"command": "update", "id": id, "metadata": map[string]any{
		"insight_status": "applied", "reviewed_by": devOwnerEmail, "reviewed_at": "never",
	}})
	if one := finder.got(insightsAPI + "/" + id); one["status"] != "waiting" || one["decision"] != nil {
		t.Fatalf("its finder decided about an insight: %v", one)
	}
	reviewer.does(http.StatusOK, http.MethodPost, insightsAPI+"/"+id+"/decision", "", map[string]any{"decision": "approve"})
	res, text, err := finder.callRaw("memory_manage", map[string]any{"command": "update", "id": id, "content": "The " + word + " is counted when it is ordered."})
	if err != nil {
		t.Fatalf("memory_manage: transport error: %v", err)
	}
	if !res.IsError || !strings.Contains(text, "this insight was approved") {
		t.Errorf("an approved insight was reworded: %s", text)
	}
}

// TestIssue3339_AnAssistantDecidesOnWhatItRead: a decision of the tool and of
// the admin route is refused when the insight was changed since the version
// they name, which is the one the review page has.
func TestIssue3339_AnAssistantDecidesOnWhatItRead(t *testing.T) {
	finder, reviewer := connectAs(t, devOwnerAPIKey), connect(t)
	word := nonce("acc3339")
	id := capture3022(t, finder, "Acceptance 3339: "+word+" is read by an assistant.")
	read := asString(finder.got(insightsAPI + "/" + id)["version"])
	listed := reviewer.call("apply_knowledge", map[string]any{"action": "bulk_review", "itemize": true, "insight_ids": []any{id}})
	if found := rows(t, listed, "insights"); len(found) != 1 || found[0]["version"] != read {
		t.Fatalf("the tool has another version than %q: %v", read, found)
	}
	now := finder.does(http.StatusOK, http.MethodPut, insightsAPI+"/"+id, "", map[string]any{"text": "Acceptance 3339: " + word + " says something else now."})
	refused := reviewer.call("apply_knowledge", map[string]any{"action": "approve", "insight_ids": []any{id}, "version": read})
	if number(t, refused, "updated") != 0 || refused["errors"] == nil {
		t.Errorf("a decision on an older version: %v", refused)
	}
	path := "/api/v1/admin/knowledge/insights/" + id + "/status"
	if out := reviewer.does(http.StatusConflict, http.MethodPut, path, "", map[string]any{"status": "approved", "version": read}); out["changed_by"] != devOwnerEmail {
		t.Errorf("the refusal does not say who changed it: %v", out)
	}
	done := reviewer.call("apply_knowledge", map[string]any{"action": "approve", "insight_ids": []any{id}, "version": asString(now["version"])})
	if number(t, done, "updated") != 1 {
		t.Errorf("a decision on the version there is: %v", done)
	}
}
