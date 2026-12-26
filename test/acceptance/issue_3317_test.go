//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #3317: the Overview shows the next work by due date and what
// belongs to the project and to the projects below it in one list with a number for
// each kind; Add begins with what the person used last; and what is taken out can be
// put back.
//
// Wire forms: GET .../items/list takes q, sort, each, sub_projects, page and f.kind in
// the query; POST .../links takes an object with items, an array of objects; POST
// .../items/take-out takes an object of two strings; POST /api/v1/portal/undo/{id}
// takes no body.

// takenBack3317 sends the undo of an answer.
func takenBack3317(t *testing.T, c *client, answer map[string]any) (int, map[string]any) {
	t.Helper()
	id := asString(asMap(answer["undo"])["id"])
	if id == "" {
		t.Fatalf("the answer has nothing to undo it by: %v", answer)
	}
	return c.rest(http.MethodPost, "/api/v1/portal/undo/"+id, http.NoBody)
}

func TestIssue3317_TheProjectAndTheOnesBelowAreOneList(t *testing.T) {
	w := newWork3259(t, "Overview")
	child := project2892(t, w.lead, "Below", w.id)
	stamp := unique1579()
	mine, below := saveAsset1787(t, w.lead, "text/markdown", "# Plan "+stamp), saveAsset1787(t, w.lead, "text/markdown", "# Order "+stamp)
	add := func(project string, ids ...string) {
		t.Helper()
		items := []any{}
		for _, id := range ids {
			items = append(items, map[string]any{"kind": "asset", "item": id})
		}
		if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/projects/"+project+"/links", jsonBody(t, map[string]any{"items": items})); !succeeded(status) {
			t.Fatalf("adding %v: %d %v", ids, status, out)
		}
	}
	if recent := asList(w.lead.got(w.path("/items/to-add"))["recent"]); len(recent) > 8 {
		t.Errorf("more than eight recent things: %d", len(recent))
	}
	add(w.id, mine)
	add(child, below)
	page := w.lead.got(w.path("/items/list"))
	if count3315(page, "kind", "asset") != 2 || number2588(page["below"]) != 1 {
		t.Errorf("both assets, one of them below: %v", page)
	}
	if own := w.lead.got(w.path("/items/list?sub_projects=false")); count3315(own, "kind", "asset") != 1 {
		t.Errorf("without the sub-projects: %v", own)
	}
	if here := asList(w.lead.got(w.path("/items/to-add"))["here"]); len(here) != 1 || here[0]["id"] != mine {
		t.Errorf("what is in it already: %v", here)
	}
	for _, it := range rows(t, page, "items") {
		if it["kind"] == "asset" && (it["can_take_out"] == true) != (it["id"] == mine) {
			t.Errorf("the Lead takes out what is in the project itself: %v", it)
		}
	}
	w.member(t, emailPeer2892, "viewer")
	if all := w.peer.got(w.path("/items/list")); number2588(asMap(all["hidden_kinds"])["asset"]) < 1 || strings.Contains(asJSON(all), mine) {
		t.Errorf("a Viewer is told how many assets they cannot open, and not which: %v", all)
	}
	seen := w.peer.got(w.path("/items/list?q=" + url.QueryEscape(stamp)))
	if len(rows(t, seen, "items")) != 0 {
		t.Errorf("a Viewer is shown assets they cannot open: %v", seen)
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/items/list"), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team: %d", status)
	}

	status, out := w.lead.rest(http.MethodPost, w.path("/items/take-out"), jsonBody(t, map[string]any{"kind": "asset", "id": mine}))
	if status != http.StatusOK || count3315(w.lead.got(w.path("/items/list?sub_projects=false")), "kind", "asset") > 0 {
		t.Fatalf("taking it out: %d %v", status, out)
	}
	if status, said := takenBack3317(t, w.lead, out); status != http.StatusOK {
		t.Fatalf("putting it back: %d %v", status, said)
	}
	if again := w.lead.got(w.path("/items/list?sub_projects=false")); count3315(again, "kind", "asset") != 1 {
		t.Errorf("after putting it back: %v", again)
	}
}

func TestIssue3317_TheNextWorkComesFirst(t *testing.T) {
	w := newWork3259(t, "Next")
	for title, due := range map[string]string{"third": "", "second": "2027-03-01", "first": "2026-01-05"} {
		w.item(t, map[string]any{"title": title, "due": due})
	}
	list := rows(t, w.lead.got(w.path("/work/list?sort=due&f.state=todo&f.state=blocked&f.state=backlog&per_page=2")), "items")
	if len(list) != 2 || list[0]["title"] != "first" || list[1]["title"] != "second" {
		t.Errorf("the next two: %v", list)
	}
}

// Whoever adds a page takes that back; after that a Lead decides which pages kept
// elsewhere the project shows, on the page and for an agent alike.
func TestIssue3317_ALeadTakesALinkedPageOut(t *testing.T) {
	w := newWork3259(t, "Linked page")
	w.member(t, emailPeer2892, "member")
	page := page3145(t, w.lead, "How we count the till", "Count twice.")
	link := map[string]any{"command": "link", "project": w.id, "kind": "knowledge_page", "item": page}
	w.lead.call("manage_project", link)
	takeOut := func(c *client) (int, map[string]any) {
		return c.rest(http.MethodPost, w.path("/items/take-out"), jsonBody(t, map[string]any{"kind": "knowledge_page", "id": page}))
	}
	if status, out := takeOut(w.peer); status != http.StatusForbidden || !strings.Contains(asString(out["detail"]), "only a Lead") {
		t.Errorf("a Member taking it out: %d %v", status, out)
	}
	if said := w.refusal(t, w.peer, "unlink", map[string]any{"kind": "knowledge_page", "item": page}); !strings.Contains(said, "only a Lead") {
		t.Errorf("a Member's agent taking it out: %s", said)
	}
	status, out := takeOut(w.lead)
	if status != http.StatusOK {
		t.Fatalf("the Lead taking it out: %d %v", status, out)
	}
	if status, said := takenBack3317(t, w.lead, out); status != http.StatusOK {
		t.Errorf("putting it back: %d %v", status, said)
	}
	if status, out := takeOut(w.lead); status != http.StatusOK {
		t.Fatalf("the Lead taking it out again: %d %v", status, out)
	}
	w.peer.call("manage_project", link)
	if status, out := takeOut(w.peer); status != http.StatusOK {
		t.Errorf("a Member taking back what they just added: %d %v", status, out)
	}
}
