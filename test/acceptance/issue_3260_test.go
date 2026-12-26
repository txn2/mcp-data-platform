//go:build integration

package acceptance

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3260: a project's Work tab. A person sees the project's work
// items on a board, one column per state, or its epics in a list; moves a card
// (drag, the card's menu or the keyboard all send the one PATCH these criteria
// send); is asked for a reason before Blocked and an outcome before Closed;
// adds work items and dated or ongoing epics from the toolbar's dialogs;
// reorders cards within a column; shows the older closed items; and changes
// anything against the version shown, a change made since being refused with
// who made it and what it was. A Viewer reads and is refused
// every change; a person off the team is answered as for a project that does
// not exist.
//
// Wire forms: the portal's routes take JSON objects (POST and PATCH
// /projects/{id}/work, POST /projects/{id}/epics, POST /threads), with
// base_version and rank as JSON numbers, before and after as references in
// JSON strings, ongoing as a JSON boolean; the board's filters are in the
// query, state sent repeated and as one comma-separated value, which are the
// forms httpjson.Values admits, and closed as the word all.

// board3260 is the project's board as c reads it.
func board3260(t *testing.T, w *work3259, c *client, query string) (int, map[string]any) {
	t.Helper()
	return c.rest(http.MethodGet, w.path("/work"+query), http.NoBody)
}

// card3260 is the board's item with the reference, nil when the board does not hold it.
func card3260(t *testing.T, board map[string]any, ref string) map[string]any {
	t.Helper()
	for _, it := range rows3187(t, board, "items") {
		if it["reference"] == ref {
			return it
		}
	}
	return nil
}

// TestIssue3260_TheBoardShowsEachItemInItsColumn: a Member's board holds each
// work item with the state that places it in a column, its assignee, due date,
// epic, and what a Blocked one waits on; it says the Member changes work here
// and reads again every 15 seconds.
func TestIssue3260_TheBoardShowsEachItemInItsColumn(t *testing.T) {
	w := newWork3259(t, "Board")
	w.member(t, emailPeer2892, "member")
	epic := w.do(t, "epic_create", map[string]any{"title": "Survey launch", "due": "2027-03-01"})
	todo := w.item(t, map[string]any{"title": "Rate the visit", "epic": epic["reference"], "state": "todo", "assignee": emailPeer2892, "due": "2027-02-01"})
	blocked := w.item(t, map[string]any{"title": "Send in batches", "state": "blocked", "blocked_reason": "Waiting on the SMS provider"})
	status, board := board3260(t, w, w.peer, "")
	if status != http.StatusOK || board["can_write"] != true || board["poll_seconds"] != float64(15) || board["key"] != w.key {
		t.Fatalf("a Member's board: %d %v", status, board)
	}
	got := card3260(t, board, asString(todo["reference"]))
	if got == nil || got["state"] != "todo" || got["assignee"] != emailPeer2892 || got["due"] != "2027-02-01" || got["epic_title"] != "Survey launch" {
		t.Errorf("the Todo card = %v", got)
	}
	if b := card3260(t, board, asString(blocked["reference"])); b == nil || b["state"] != "blocked" || b["blocked_reason"] != "Waiting on the SMS provider" || b["epic_title"] != "Ongoing work" {
		t.Errorf("the Blocked card = %v", b)
	}
	for form, q := range map[string]string{"repeated": "?state=todo&state=blocked", "comma-separated": "?state=todo,blocked"} {
		_, only := board3260(t, w, w.peer, q)
		if n := len(rows3187(t, only, "items")); n != 2 {
			t.Errorf("state %s: %d items, want 2: %v", form, n, only)
		}
	}
	_, one := board3260(t, w, w.peer, "?epic="+asString(epic["reference"]))
	if items := rows3187(t, one, "items"); len(items) != 1 || items[0]["reference"] != todo["reference"] {
		t.Errorf("one epic's board = %v", items)
	}
}

// TestIssue3260_AMoveIsSavedAndShown: a card moved to Backlog reads Backlog on the
// board the next time it is read, and its page's history says who moved it
// from To Do to Backlog.
func TestIssue3260_AMoveIsSavedAndShown(t *testing.T) {
	w := newWork3259(t, "Move")
	w.member(t, emailPeer2892, "member")
	it := w.item(t, map[string]any{"title": "Pick the stores", "state": "todo"})
	ref, id := asString(it["reference"]), asString(it["id"])
	status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"state": "backlog", "base_version": it["version"]}))
	if moved, _ := out["work_item"].(map[string]any); status != http.StatusOK || moved["state"] != "backlog" {
		t.Fatalf("the move: %d %v", status, out)
	}
	_, board := board3260(t, w, w.lead, "")
	if c := card3260(t, board, ref); c == nil || c["state"] != "backlog" {
		t.Errorf("the board after the move: %v", c)
	}
	_, view := w.lead.rest(http.MethodGet, w.path("/work/"+ref), http.NoBody)
	page, _ := view["work_item"].(map[string]any)
	found := false
	for _, h := range rows3187(t, page, "history") {
		if h["action"] == "work_state" && h["from"] == "todo" && h["to"] == "backlog" && h["actor"] == emailPeer2892 {
			found = true
		}
	}
	if !found {
		t.Errorf("the item's history does not record the move: %v", page["history"])
	}
}

// TestIssue3260_BlockedAsksAReasonAndClosedAnOutcome: the board's Blocked and
// Closed prompts send what the route needs; without it the move is refused
// and the card stays where it was.
func TestIssue3260_BlockedAsksAReasonAndClosedAnOutcome(t *testing.T) {
	w := newWork3259(t, "Prompts")
	it := w.item(t, map[string]any{"title": "Order the signs", "state": "todo"})
	other := w.item(t, map[string]any{"title": "Pick the printer"})
	ref := asString(it["reference"])
	for _, state := range []string{"blocked", "closed"} {
		if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": state})); status != http.StatusBadRequest {
			t.Errorf("a move to %s with nothing to say: %d %v", state, status, out)
		}
	}
	if _, board := board3260(t, w, w.lead, ""); card3260(t, board, ref)["state"] != "todo" {
		t.Errorf("a refused move changed the card: %v", card3260(t, board, ref))
	}
	status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "blocked", "blocked_by": other["reference"]}))
	blocked, _ := out["work_item"].(map[string]any)
	by, _ := blocked["blocked_by"].(map[string]any)
	if status != http.StatusOK || by["reference"] != other["reference"] {
		t.Errorf("blocked by another work item: %d %v", status, out)
	}
	status, out = w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "closed", "outcome": "dropped"}))
	if closed, _ := out["work_item"].(map[string]any); status != http.StatusOK || closed["outcome"] != "dropped" {
		t.Errorf("closed as dropped: %d %v", status, out)
	}
	if _, board := board3260(t, w, w.lead, ""); card3260(t, board, ref)["outcome"] != "dropped" {
		t.Errorf("the Closed column's card: %v", card3260(t, board, ref))
	}
}

// TestIssue3260_TheCloseNoteJoinsTheDiscussion: the note written when closing
// is a reply in the item's discussion, read back on its page.
func TestIssue3260_TheCloseNoteJoinsTheDiscussion(t *testing.T) {
	w := newWork3259(t, "Note")
	it := w.item(t, map[string]any{"title": "Paper receipts"})
	id := asString(it["id"])
	w.lead.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"state": "closed", "outcome": "done"}))
	note := "Shipped with the survey release " + unique1579()
	if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": note,
	})); status != http.StatusCreated {
		t.Fatalf("the close note: %d %v", status, out)
	}
	status, list := w.lead.rest(http.MethodGet, "/api/v1/portal/threads?target_type=knowledge_page&knowledge_page_id="+id, http.NoBody)
	if status != http.StatusOK || !strings.Contains(text2892(list), note) {
		t.Errorf("the item's discussion: %d %v", status, list)
	}
}

// TestIssue3260_AViewerReadsTheBoardAndCannotMove: a Viewer's board says they
// do not change work; a move, a new work item and a new epic are refused, and
// the card has not moved.
func TestIssue3260_AViewerReadsTheBoardAndCannotMove(t *testing.T) {
	w := newWork3259(t, "Viewer board")
	w.member(t, emailPeer2892, "viewer")
	it := w.item(t, map[string]any{"title": "Hang the posters", "state": "todo"})
	ref := asString(it["reference"])
	status, board := board3260(t, w, w.peer, "")
	if status != http.StatusOK || board["can_write"] != false || card3260(t, board, ref) == nil {
		t.Fatalf("a Viewer's board: %d %v", status, board)
	}
	for what, req := range map[string][2]any{
		"a move":     {http.MethodPatch, map[string]any{"state": "backlog"}},
		"a new item": {http.MethodPost, map[string]any{"title": "A Viewer's item"}},
	} {
		path := w.path("/work")
		if req[0] == http.MethodPatch {
			path = w.path("/work/" + ref)
		}
		if status, out := w.peer.rest(asString(req[0]), path, jsonBody(t, req[1])); status != http.StatusForbidden {
			t.Errorf("%s by a Viewer: %d %v", what, status, out)
		}
	}
	if status, out := w.peer.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "A Viewer's epic"})); status != http.StatusForbidden {
		t.Errorf("a new epic by a Viewer: %d %v", status, out)
	}
	if _, board := board3260(t, w, w.lead, ""); card3260(t, board, ref)["state"] != "todo" {
		t.Errorf("a Viewer's refused move changed the card")
	}
}

// TestIssue3260_AStaleTextEditIsRefused: an item's text saved against a
// version another person has since changed is refused with 409, saying who
// edited it, and the other person's text stays.
func TestIssue3260_AStaleTextEditIsRefused(t *testing.T) {
	w := newWork3259(t, "Stale")
	w.member(t, emailPeer2892, "member")
	it := w.item(t, map[string]any{"title": "Survey thank-you page", "text": "First text."})
	id := asString(it["id"])
	shown := it["version"]
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"text": "The Lead's text.", "base_version": shown})); status != http.StatusOK {
		t.Fatalf("the first edit: %d %v", status, out)
	}
	status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"text": "The Member's text.", "base_version": shown}))
	if status != http.StatusConflict || !strings.Contains(asString(out["detail"]), "The item has changed since you opened the board: "+devOwnerEmail+" edited it.") {
		t.Errorf("an edit on a stale version: %d %v", status, out)
	}
	if got := w.get(t, w.lead, id); got["text"] != "The Lead's text." {
		t.Errorf("after the refused edit the text is %q", got["text"])
	}
}

// TestIssue3260_TheCreateDialogsAddAnItemAndAnEpic: the New work item dialog
// adds an item to Ongoing work unless an epic is picked, in Backlog; the New
// epic dialog adds a dated, open epic owned by whoever added it; both are on
// the board and in the list.
func TestIssue3260_TheCreateDialogsAddAnItemAndAnEpic(t *testing.T) {
	w := newWork3259(t, "Create")
	status, epic := w.lead.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "Holiday menu", "due": "2027-01-15"}))
	if status != http.StatusCreated || epic["perpetual"] != false || epic["status"] != "open" || epic["owner"] != devOwnerEmail {
		t.Fatalf("New epic: %d %v", status, epic)
	}
	status, loose := w.lead.rest(http.MethodPost, w.path("/work"), jsonBody(t, map[string]any{"title": "Fix the footer"}))
	if status != http.StatusCreated || loose["epic_title"] != "Ongoing work" || loose["state"] != "backlog" {
		t.Errorf("New work item with no epic: %d %v", status, loose)
	}
	status, inEpic := w.lead.rest(http.MethodPost, w.path("/work"), jsonBody(t, map[string]any{"title": "Print the menu", "epic": epic["id"], "due": "2027-01-10"}))
	if status != http.StatusCreated || inEpic["epic"] != epic["id"] {
		t.Errorf("New work item in an epic: %d %v", status, inEpic)
	}
	_, board := board3260(t, w, w.lead, "")
	if card3260(t, board, asString(loose["reference"])) == nil || card3260(t, board, asString(inEpic["reference"])) == nil {
		t.Errorf("the board does not hold the new items: %v", board["items"])
	}
	_, list := w.lead.rest(http.MethodGet, w.path("/epics"), http.NoBody)
	for _, e := range rows3187(t, list, "epics") {
		if e["id"] != epic["id"] {
			continue
		}
		counts, _ := e["counts"].(map[string]any)
		if counts["total"] != float64(1) || counts["open"] != float64(1) {
			t.Errorf("the list's progress of the new epic = %v", counts)
		}
		return
	}
	t.Errorf("the list does not hold the new epic: %v", list)
}

// TestIssue3260_AHiddenProjectsBoardAnswersLikeAMissingOne: a person off the
// team reading the board, a card's page, or adding to it is answered exactly
// as for a project that does not exist.
func TestIssue3260_AHiddenProjectsBoardAnswersLikeAMissingOne(t *testing.T) {
	w := newWork3259(t, "Hidden board")
	ref := asString(w.item(t, map[string]any{"title": "Secret plan " + unique1579()})["reference"])
	const missing = "/api/v1/portal/projects/prj_doesnotexist3260"
	for _, rest := range []string{"/work", "/work/" + ref, "/epics", "/standing"} {
		hs, hb := w.outside.rest(http.MethodGet, w.path(rest), http.NoBody)
		ms, mb := w.outside.rest(http.MethodGet, missing+rest, http.NoBody)
		if hs != http.StatusNotFound || hs != ms || text2892(hb) != text2892(mb) {
			t.Errorf("GET %s: hidden %d %v, missing %d %v", rest, hs, hb, ms, mb)
		}
	}
	hs, hb := w.outside.rest(http.MethodPost, w.path("/work"), jsonBody(t, map[string]any{"title": "x"}))
	ms, mb := w.outside.rest(http.MethodPost, missing+"/work", jsonBody(t, map[string]any{"title": "x"}))
	if hs != http.StatusNotFound || hs != ms || text2892(hb) != text2892(mb) {
		t.Errorf("POST work: hidden %d %v, missing %d %v", hs, hb, ms, mb)
	}
	if strings.Contains(text2892(hb), ref) || strings.Contains(text2892(hb), "Hidden board") {
		t.Errorf("the refusal names the project or its work: %v", hb)
	}
}

// TestIssue3260_AStaleMoveIsRefused: a card moved on a board read before
// someone else moved it is refused with 409, saying who moved it and to what,
// and the card stays where they put it. The same holds for a property changed
// on its page.
func TestIssue3260_AStaleMoveIsRefused(t *testing.T) {
	w := newWork3259(t, "Stale move")
	w.member(t, emailPeer2892, "member")
	it := w.item(t, map[string]any{"title": "Pick the stores", "state": "todo"})
	id, shown := asString(it["id"]), it["version"]
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"state": "backlog", "base_version": shown})); status != http.StatusOK {
		t.Fatalf("the Lead's move: %d %v", status, out)
	}
	want := "The item has changed since you opened the board: " + devOwnerEmail + " moved it to Backlog."
	for what, change := range map[string]map[string]any{
		"a move":            {"state": "todo", "base_version": shown},
		"a property change": {"due": "2027-04-01", "base_version": shown},
		"a reorder":         {"rank": 0.5, "base_version": shown},
	} {
		status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, change))
		if status != http.StatusConflict || asString(out["detail"]) != want {
			t.Errorf("%s on a stale board: %d %v, want 409 %q", what, status, out, want)
		}
	}
	if got := w.get(t, w.lead, id); got["state"] != "backlog" || got["due"] != nil && got["due"] != "" {
		t.Errorf("a refused change was saved: %v", got)
	}
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+id), jsonBody(t, map[string]any{"state": "todo"})); status != http.StatusOK {
		t.Errorf("a change with no base_version: %d %v", status, out)
	}
}

// TestIssue3260_AReorderPlacesTheCardBesideAnother: a card dropped before or
// after another in its column, or into another column beside a card there,
// reads back in that place on the board, lowest rank first.
func TestIssue3260_AReorderPlacesTheCardBesideAnother(t *testing.T) {
	w := newWork3259(t, "Order")
	refs := make([]string, 3)
	for i, title := range []string{"First", "Second", "Third"} {
		refs[i] = asString(w.item(t, map[string]any{"title": title, "state": "todo"})["reference"])
	}
	other := asString(w.item(t, map[string]any{"title": "Not started", "state": "backlog"})["reference"])
	order := func(state string) []string {
		_, board := board3260(t, w, w.lead, "?state="+state)
		items := rows3187(t, board, "items")
		slices.SortStableFunc(items, func(a, b map[string]any) int { return cmp.Compare(a["rank"].(float64), b["rank"].(float64)) })
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, asString(it["reference"]))
		}
		return out
	}
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+refs[2]), jsonBody(t, map[string]any{"before": refs[0]})); status != http.StatusOK {
		t.Fatalf("before: %d %v", status, out)
	}
	if got := order("todo"); !slices.Equal(got, []string{refs[2], refs[0], refs[1]}) {
		t.Errorf("after placing %s before %s: %v", refs[2], refs[0], got)
	}
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+refs[2]), jsonBody(t, map[string]any{"after": refs[1]})); status != http.StatusOK {
		t.Fatalf("after: %d %v", status, out)
	}
	if got := order("todo"); !slices.Equal(got, []string{refs[0], refs[1], refs[2]}) {
		t.Errorf("after placing %s after %s: %v", refs[2], refs[1], got)
	}
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+refs[0]), jsonBody(t, map[string]any{"state": "backlog", "before": other})); status != http.StatusOK {
		t.Fatalf("into another column: %d %v", status, out)
	}
	if got := order("backlog"); !slices.Equal(got, []string{refs[0], other}) {
		t.Errorf("the Backlog column after the drop: %v", got)
	}
	if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+refs[1]), jsonBody(t, map[string]any{"before": refs[2], "after": refs[2]})); status != http.StatusBadRequest {
		t.Errorf("before and after together: %d %v", status, out)
	}
}

// TestIssue3260_TheOlderClosedItemsAreCountedAndShown: the board holds the
// items closed in the last 14 days and counts the older ones it leaves out;
// closed=all holds every one. A filter's no-match counts what it hides.
func TestIssue3260_TheOlderClosedItemsAreCountedAndShown(t *testing.T) {
	w := newWork3259(t, "Closed")
	old := w.item(t, map[string]any{"title": "Closed long ago", "state": "closed", "outcome": "done"})
	oldRef := asString(old["reference"])
	recent := asString(w.item(t, map[string]any{"title": "Closed today", "state": "closed", "outcome": "done"})["reference"])
	// Closed 30 days ago, as the board measures it from the state's time.
	devPSQL2412(t, "UPDATE item_attribute_values SET set_at = NOW() - INTERVAL '30 days' WHERE item_kind = 'knowledge_page' AND item_id = '"+asString(old["id"])+"' AND attribute_id = 'atr_work_state'")
	_, board := board3260(t, w, w.lead, "")
	if card3260(t, board, oldRef) != nil || card3260(t, board, recent) == nil || board["closed_hidden"] != float64(1) {
		t.Errorf("the board: closed_hidden %v, items %v", board["closed_hidden"], board["items"])
	}
	_, all := board3260(t, w, w.lead, "?closed=all")
	if card3260(t, all, oldRef) == nil || card3260(t, all, recent) == nil || all["closed_hidden"] != float64(0) {
		t.Errorf("closed=all: closed_hidden %v, items %v", all["closed_hidden"], all["items"])
	}
	_, none := board3260(t, w, w.lead, "?assignee=nobody@example.com")
	if n := len(rows3187(t, none, "items")); n != 0 || none["hidden"] != float64(1) {
		t.Errorf("a filter matching nothing: %d items, hidden %v", n, none["hidden"])
	}
}

// TestIssue3260_AnOngoingEpicIsAdded: New epic with Ongoing adds an active
// epic with no due date; one sent with a due date is refused, naming why.
func TestIssue3260_AnOngoingEpicIsAdded(t *testing.T) {
	w := newWork3259(t, "Ongoing")
	status, e := w.lead.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "Store requests", "ongoing": true}))
	if status != http.StatusCreated || e["perpetual"] != true || e["status"] != "active" || asString(e["due"]) != "" {
		t.Fatalf("New ongoing epic: %d %v", status, e)
	}
	status, out := w.lead.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "Dated and ongoing", "ongoing": true, "due": "2027-01-15"}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "an ongoing epic has no due date") {
		t.Errorf("an ongoing epic with a due date: %d %v", status, out)
	}
}
