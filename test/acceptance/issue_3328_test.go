//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3328: a move says who would get in and who no longer would, by the
// rule that opens the project; a relation has words for each side; and the second of two
// people who change the attributes or the name is refused.
//
// Wire forms: GET .../move-preview takes parent in the query; POST .../relations takes a
// JSON object of strings; PATCH /api/v1/portal/item-attributes and PATCH the project take
// JSON objects with the version in the If-Match header.

func TestIssue3328_AMoveSaysWhoGetsInAndWhoNoLonger(t *testing.T) {
	w := newWork3259(t, "Above")
	w.member(t, emailPeer2892, "viewer")
	child := project2892(t, w.lead, "Moves", "")
	at := "/api/v1/portal/projects/" + child
	in := asList(w.lead.got(at + "/move-preview?parent=" + w.id)["in"])
	if len(in) != 1 || in[0]["email"] != emailPeer2892 {
		t.Errorf("who would get in: %v", in)
	}
	if status, _ := w.peer.rest(http.MethodGet, at, http.NoBody); status != http.StatusNotFound {
		t.Fatalf("asking let them in: %d", status)
	}
	if status, out := w.lead.rest(http.MethodPatch, at, jsonBody(t, map[string]any{"parent": w.id})); status != http.StatusOK {
		t.Fatalf("moving it: %d %v", status, out)
	}
	if status, _ := w.peer.rest(http.MethodGet, at, http.NoBody); status != http.StatusOK {
		t.Errorf("the person named does not get in: %d", status)
	}
	if out := asList(w.lead.got(at + "/move-preview")["out"]); len(out) != 1 || out[0]["email"] != emailPeer2892 {
		t.Errorf("who would no longer get in: %v", out)
	}
	if status, _ := w.peer.rest(http.MethodGet, at+"/move-preview", http.NoBody); status != http.StatusForbidden {
		t.Errorf("a Viewer asking: %d", status)
	}
}

func TestIssue3328_ARelationHasWordsForEachSide(t *testing.T) {
	w := newWork3259(t, "Needs")
	other := project2892(t, w.lead, "Needed", "")
	status, out := w.lead.rest(http.MethodPost, w.path("/relations"), jsonBody(t, map[string]any{"other": other, "label": "Needs", "label_other": "Is required by"}))
	if !succeeded(status) {
		t.Fatalf("relating them: %d %v", status, out)
	}
	for at, want := range map[string][2]string{w.path(""): {"Needs", "Is required by"}, "/api/v1/portal/projects/" + other: {"Is required by", "Needs"}} {
		related := asList(w.lead.got(at)["related"])
		if len(related) != 1 || related[0]["label"] != want[0] || related[0]["label_other"] != want[1] {
			t.Errorf("%s reads %v, want %v", at, related, want)
		}
	}
}

func TestIssue3328_TwoPeopleSavingNoticeEachOther(t *testing.T) {
	g := newGroup3156(t)
	id := g.project(t, "Details", "", map[string]any{"billing-code": "A-1"})
	g.join(id)
	values := "/api/v1/portal/item-attributes?kind=project&id=" + url.QueryEscape(id)
	opened := asString(g.lead.got(values)["version"])
	set := func(c *client, code string) (int, map[string]any) {
		return c.based(http.MethodPatch, values, opened, map[string]any{"attributes": map[string]any{g.key: map[string]any{"billing-code": code}}})
	}
	if status, out := set(g.member, "A-2"); status != http.StatusOK || asString(out["version"]) == opened {
		t.Fatalf("the first of two: %d %v", status, out)
	}
	if status, out := set(g.lead, "A-3"); status != http.StatusConflict || out["changed_by"] != emailPeer2892 {
		t.Errorf("the second of two: %d %v", status, out)
	}
	at := "/api/v1/portal/projects/" + id
	version := asString(g.lead.got(at)["version"])
	rename := func(c *client, purpose string) (int, map[string]any) {
		return c.based(http.MethodPatch, at, version, map[string]any{"description": purpose})
	}
	if status, out := rename(g.member, "Open the harbor shop."); status != http.StatusOK || asString(out["version"]) == version {
		t.Fatalf("the first of two purposes: %d %v", status, out)
	}
	if status, out := rename(g.lead, "Open two shops."); status != http.StatusConflict || out["changed_by"] != emailPeer2892 {
		t.Errorf("the second of two purposes: %d %v", status, out)
	}
}
