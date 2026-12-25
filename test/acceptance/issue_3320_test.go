//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3320: a work item says what waits for it, its history keeps changes
// of its title and description, and the second of two people who save is told who
// saved and when. All that was said of an item is one answer.
//
// Wire forms: PATCH .../work/{ref} takes a JSON object whose title and text are strings
// and base_version is an integer; manage_project work_update takes the same as tool
// arguments.

func TestIssue3320_TheSecondOfTwoIsToldWhoSaved(t *testing.T) {
	w := newWork3259(t, "Two at once")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	opened := w.get(t, w.lead, ref)["version"]
	save := func(c *client, title string) (int, map[string]any) {
		return c.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"title": title, "base_version": opened}))
	}
	status, out := save(w.peer, "Order six tills")
	if status != http.StatusOK || number2588(asMap(out["work_item"])["version"]) != number2588(opened)+1 {
		t.Fatalf("the first of two: %d %v", status, out)
	}
	status, out = save(w.lead, "Order the tills today")
	if status != http.StatusConflict || out["changed_by"] != emailPeer2892 || asString(out["changed_at"]) == "" || !strings.HasSuffix(asString(out["type"]), "changed-since") {
		t.Errorf("the second of two: %d %v", status, out)
	}
	w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "title": "Order the tills today", "base_version": opened})
	if got := w.get(t, w.lead, ref); got["title"] != "Order six tills" {
		t.Errorf("what is stored: %v", got["title"])
	}
}

func TestIssue3320_TheItemSaysWhatWaitsForItAndWhatWasRewritten(t *testing.T) {
	w := newWork3259(t, "Waiting")
	ref := asString(w.item(t, map[string]any{"title": "Sign the lease"})["reference"])
	waits := asString(w.item(t, map[string]any{"title": "Paint the walls", "state": "blocked", "blocked_reason": "No lease yet", "blocked_by": ref})["reference"])
	w.do(t, "work_update", map[string]any{"ref": ref, "title": "Sign the lease of the shop", "text": "Two copies."})
	_, view := w.lead.rest(http.MethodGet, w.path("/work/"+ref), http.NoBody)
	item := asMap(view["work_item"])
	if waiting := asList(item["waiting"]); len(waiting) != 1 || waiting[0]["reference"] != waits || waiting[0]["state"] != "blocked" {
		t.Errorf("what waits for it: %v", item["waiting"])
	}
	history := asJSON(item["history"])
	if !strings.Contains(history, "work_renamed") || !strings.Contains(history, "work_described") {
		t.Errorf("the history does not hold the new title and text: %s", history)
	}
}

func TestIssue3320_AllThatIsSaidOfAnItemIsOneAnswer(t *testing.T) {
	w := newWork3259(t, "Comments")
	item := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	for _, said := range []string{"Which week?", "And the signs?"} {
		if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
			"target_type": "knowledge_page", "knowledge_page_id": item, "kind": "comment", "body": said,
		})); !succeeded(status) {
			t.Fatalf("writing %q: %d %v", said, status, out)
		}
	}
	const at = "/api/v1/portal/threads/of-page?knowledge_page_id="
	talk := w.lead.got(at + item)
	list := rows(t, talk, "items")
	if len(list) != 2 || !strings.Contains(asJSON(list[0]["events"]), "And the signs?") || !strings.Contains(asJSON(list[1]["events"]), "Which week?") {
		t.Errorf("both conversations with their messages, the latest first: %v", talk)
	}
	if status, _ := w.outside.rest(http.MethodGet, at+item, http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team reading them: %d", status)
	}
}
