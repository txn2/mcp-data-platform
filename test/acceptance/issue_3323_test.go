//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3323: a project's own pages are found by their text, moved, ordered
// and deleted with the pages below, and an earlier version comes back by saving it.
//
// Wire forms: GET .../pages/list takes q in the query; POST .../pages and
// .../pages/{page}/move and PUT .../pages/{page} take JSON objects, tags as an array of
// strings; DELETE .../pages/{page} takes below in the query.

// page3323 adds a page to the project as the Lead.
func page3323(t *testing.T, w *work3259, title, body, under string) string {
	t.Helper()
	status, out := w.lead.rest(http.MethodPost, w.path("/pages"), jsonBody(t, map[string]any{"title": title, "body": body, "under": under}))
	if !succeeded(status) || asString(out["id"]) == "" {
		t.Fatalf("adding %q: %d %v", title, status, out)
	}
	return asString(out["id"])
}

// titles3323 is the project's own pages in their order, without its brief.
func titles3323(t *testing.T, w *work3259, query string) []string {
	t.Helper()
	list, out := w.lead.got(w.path("/pages/list"+query)), []string{}
	for _, p := range rows(t, list, "own") {
		if p["id"] != list["brief_page_id"] {
			out = append(out, asString(p["title"]))
		}
	}
	return out
}

func TestIssue3323_PagesAreFoundMovedAndDeleted(t *testing.T) {
	w := newWork3259(t, "Knowledge")
	tills := page3323(t, w, "Tills", "How they work.", "")
	cards := page3323(t, w, "Cards", "When a card is refused, ask for another.", "")
	if got := titles3323(t, w, "?q="+url.QueryEscape("card refused")); len(got) != 1 || got[0] != "Cards" {
		t.Errorf("a search in the text: %v", got)
	}
	move := func(page string, to map[string]any) int {
		status, _ := w.lead.rest(http.MethodPost, w.path("/pages/"+page+"/move"), jsonBody(t, to))
		return status
	}
	if status := move(cards, map[string]any{"under": "", "before": tills}); status != http.StatusOK {
		t.Fatalf("moving it first: %d", status)
	}
	if got := titles3323(t, w, ""); len(got) != 2 || got[0] != "Cards" {
		t.Errorf("the order: %v", got)
	}
	if status := move(tills, map[string]any{"under": cards}); status != http.StatusOK {
		t.Fatalf("moving it under the other: %d", status)
	}
	if status := move(cards, map[string]any{"under": tills}); status != http.StatusBadRequest {
		t.Errorf("a page under one below it: %d", status)
	}
	status, out := w.lead.rest(http.MethodDelete, w.path("/pages/"+cards+"?below=delete"), http.NoBody)
	if status != http.StatusOK || number2588(out["pages"]) != 2 || len(titles3323(t, w, "")) != 0 {
		t.Fatalf("deleting both: %d %v", status, out)
	}
	if status, said := takenBack3317(t, w.lead, out); status != http.StatusOK || len(titles3323(t, w, "")) != 2 {
		t.Errorf("bringing them back: %d %v", status, said)
	}
	w.member(t, emailPeer2892, "viewer")
	if status, _ := w.peer.rest(http.MethodDelete, w.path("/pages/"+cards), http.NoBody); status != http.StatusForbidden {
		t.Errorf("a Viewer deleting it: %d", status)
	}
	if status, _ := w.outside.rest(http.MethodGet, w.path("/pages/"+cards), http.NoBody); status != http.StatusNotFound {
		t.Errorf("someone on no team reading it: %d", status)
	}
}

func TestIssue3323_AnEarlierVersionComesBack(t *testing.T) {
	w := newWork3259(t, "Versions")
	page := page3323(t, w, "Phone list", "Call 1.", "")
	at := w.path("/pages/" + page)
	save := func(body string) map[string]any {
		t.Helper()
		status, out := w.lead.rest(http.MethodPut, at, jsonBody(t, map[string]any{"title": "Phone list", "body": body, "tags": []string{"phones"}}))
		if status != http.StatusOK {
			t.Fatalf("saving %q: %d %v", body, status, out)
		}
		return out
	}
	save("Call 2.")
	if list := w.lead.got(at + "/versions/list"); number2588(list["total"]) != 2 {
		t.Errorf("its versions: %v", list)
	}
	first := w.lead.got(at + "/versions/1")
	if first["body"] != "Call 1." {
		t.Fatalf("the first version: %v", first)
	}
	if again := save(asString(first["body"])); number2588(again["version"]) != 3 || again["body"] != "Call 1." {
		t.Errorf("the first version saved again: %v", again)
	}
}

func TestIssue3323_APageSaysWhichWorkUsesIt(t *testing.T) {
	w := newWork3259(t, "Uses")
	page := page3323(t, w, "Till guide", "Count twice.", "")
	ref := w.item(t, map[string]any{"title": "Order the tills", "text": "See mcp:knowledge_page:" + page})["reference"]
	if used := asList(w.lead.got(w.path("/pages/" + page))["used_by"]); len(used) != 1 || used[0]["reference"] != ref {
		t.Errorf("the work whose text names it: %v", used)
	}
}
