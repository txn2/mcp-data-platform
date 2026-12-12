//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3022: an applied insight that went out of date is marked
// superseded, naming its replacement, without touching the changeset it
// produced; it leaves search, its fetch names the replacement, and the
// review history shows who did it and their note.
//
// Wire forms: apply_knowledge takes action, review_notes, superseded_by,
// sink and changeset_id as strings, insight_ids as a JSON array of strings,
// confirm as a JSON boolean and page as a JSON object, the one form its
// schema admits for each; memory_capture takes type, category, confidence and
// content as strings; search takes intent and purpose as strings; fetch takes
// reference and purpose as strings, all sent as literal tools/call params;
// the portal's review queue reads GET /api/v1/admin/knowledge/insights/{id}
// and supersedes with PUT /api/v1/admin/knowledge/insights/{id}/status
// {"status": "superseded", "superseded_by": ..., "review_notes": ...}.

const purpose3022 = "The acceptance suite is checking what a superseded insight reads as."

// capture3022 captures an insight with text and returns its id.
func capture3022(t *testing.T, c *client, text string) string {
	t.Helper()
	out := c.call("memory_capture", map[string]any{
		"type": "business_knowledge", "category": "business_context", "confidence": "high", "content": text,
	})
	id := asString(out["id"])
	if id == "" {
		t.Fatalf("memory_capture returned no id: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("memory_manage", map[string]any{"command": "forget", "id": id}) })
	return id
}

// applied3022 captures an insight and applies it to a new knowledge page,
// returning the insight, the page and the changeset.
func applied3022(t *testing.T, c *client, text, body string) (insight, pageID, csID, entity string) {
	t.Helper()
	insight = capture3022(t, c, text)
	c.call("apply_knowledge", map[string]any{"action": "approve", "insight_ids": []any{insight}})
	out := c.call("apply_knowledge", map[string]any{
		"action": "apply", "sink": "knowledge_page", "confirm": true, "insight_ids": []any{insight},
		"page": map[string]any{
			"slug": fmt.Sprintf("acceptance-3022-%d", time.Now().UnixNano()), "title": "Acceptance 3022 orders export",
			"summary": "Written by the #3022 acceptance run.", "body": body, "force_new": true,
		},
	})
	// A page promotion's changesets are listed by "kp:<slug>" (docs/knowledge/overview.md).
	pageID, csID, entity = asString(out["page_id"]), asString(out["changeset_id"]), "kp:"+asString(out["slug"])
	if pageID == "" || csID == "" {
		t.Fatalf("the promotion wrote no page or changeset: %v", out)
	}
	return insight, pageID, csID, entity
}

// TestIssue3022_AnAppliedInsightIsSupersededAndItsChangesetStays: the
// supersede succeeds, the page keeps its text, search no longer returns the
// insight, fetch shows it superseded with its replacement, the review history
// records who and the note, and the changeset is still applied and still
// rolls back.
func TestIssue3022_AnAppliedInsightIsSupersededAndItsChangesetStays(t *testing.T) {
	c := connect(t)
	marker := fmt.Sprintf("orders%dexport", time.Now().UnixNano())
	text := "Acceptance 3022: the " + marker + " runs nightly."
	body := "The " + marker + " runs hourly; the page was corrected by hand."
	insight, pageID, csID, entity := applied3022(t, c, text, body)
	replacement := "mcp:knowledge_page:" + pageID

	out := c.call("apply_knowledge", map[string]any{
		"action": "supersede", "insight_ids": []any{insight},
		"superseded_by": replacement, "review_notes": "The export moved to hourly.",
	})
	if number(t, out, "updated") != 1 {
		t.Fatalf("supersede updated %v: %v", out["updated"], out)
	}

	page := c.call("fetch", map[string]any{"reference": replacement, "purpose": purpose3022})
	if raw, _ := json.Marshal(page); !strings.Contains(string(raw), "runs hourly") {
		t.Errorf("the knowledge page lost its text: %s", raw)
	}

	found := c.call("search", map[string]any{"intent": marker + " runs nightly", "purpose": purpose3022})
	if raw, _ := json.Marshal(found); strings.Contains(string(raw), "mcp:insight:"+insight) {
		t.Errorf("search still returns the superseded insight: %s", raw)
	}

	fetched := c.call("fetch", map[string]any{"reference": "mcp:insight:" + insight, "purpose": purpose3022})
	raw, _ := json.Marshal(fetched)
	if !strings.Contains(string(raw), `"status":"superseded"`) || !strings.Contains(string(raw), replacement) {
		t.Errorf("fetch does not show the insight superseded by %s: %s", replacement, raw)
	}

	status, row := c.rest(http.MethodGet, "/api/v1/admin/knowledge/insights/"+insight, http.NoBody)
	if status != http.StatusOK || row["status"] != "superseded" || asString(row["reviewed_by"]) == "" ||
		row["review_notes"] != "The export moved to hourly." || row["reviewed_at"] == nil || row["superseded_by"] != replacement {
		t.Errorf("the review history (status %d) reads %v", status, row)
	}

	if entity != "kp:" {
		listed := c.call("apply_knowledge", map[string]any{"action": "list_changesets", "entity_urn": entity})
		ok := false
		for _, cs := range listOf(listed, "changesets") {
			if cs["changeset_id"] == csID && cs["rolled_back"] == false {
				ok = true
			}
		}
		if !ok {
			t.Errorf("list_changesets does not list %s as applied: %v", csID, listed)
		}
	} else {
		t.Errorf("the promotion reported no slug to list its changesets by")
	}
	res, rbText, err := c.callRaw("apply_knowledge", map[string]any{"action": "rollback", "changeset_id": csID, "confirm": true})
	if err != nil || res.IsError {
		t.Errorf("rollback of the changeset failed: %v %s", err, rbText)
	}
}

// TestIssue3022_APendingInsightIsSupersededAsBefore: a pending insight is
// superseded with no replacement, as it always could be.
func TestIssue3022_APendingInsightIsSupersededAsBefore(t *testing.T) {
	c := connect(t)
	id := capture3022(t, c, fmt.Sprintf("Acceptance 3022: a pending insight to retire (%d).", time.Now().UnixNano()))
	out := c.call("apply_knowledge", map[string]any{"action": "supersede", "insight_ids": []any{id}})
	if number(t, out, "updated") != 1 {
		t.Fatalf("supersede of a pending insight updated %v: %v", out["updated"], out)
	}
	_, row := c.rest(http.MethodGet, "/api/v1/admin/knowledge/insights/"+id, http.NoBody)
	if row["status"] != "superseded" {
		t.Errorf("the pending insight is %v", row["status"])
	}
}

// TestIssue3022_TheReviewQueueSupersedesAnAppliedInsight: the portal's
// review action supersedes an applied insight with a replacement and a note,
// and refuses a replacement that does not exist.
func TestIssue3022_TheReviewQueueSupersedesAnAppliedInsight(t *testing.T) {
	c := connect(t)
	marker := fmt.Sprintf("acc3022portal%d", time.Now().UnixNano())
	insight, pageID, csID, _ := applied3022(t, c, "Acceptance 3022: "+marker+" is current.", "The "+marker+" page.")
	t.Cleanup(func() {
		_, _, _ = c.callRaw("apply_knowledge", map[string]any{"action": "rollback", "changeset_id": csID, "confirm": true})
	})
	path := "/api/v1/admin/knowledge/insights/" + insight + "/status"
	status, _ := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{
		"status": "superseded", "superseded_by": "mcp:knowledge_page:no-such-page-3022",
	}))
	if status != http.StatusBadRequest {
		t.Errorf("a missing replacement answered %d, want 400", status)
	}
	status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{
		"status": "superseded", "superseded_by": "mcp:knowledge_page:" + pageID, "review_notes": "Replaced by the page.",
	}))
	if status != http.StatusOK {
		t.Fatalf("the review queue's supersede answered %d: %v", status, out)
	}
	_, row := c.rest(http.MethodGet, "/api/v1/admin/knowledge/insights/"+insight, http.NoBody)
	if row["status"] != "superseded" || row["review_notes"] != "Replaced by the page." || asString(row["reviewed_by"]) == "" {
		t.Errorf("the review history reads %v", row)
	}
}
