//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3452: Tags lists every tag with the ways it is written and the
// tags it looks like, and merges and removes tags with undo.
//
// Wire forms: GET /api/v1/admin/tags/list takes q, f.many_ways and sort in the
// query; POST /count, /merge and /remove take a JSON object.

func TestIssue3452_TagsAreMergedRemovedAndPutBack(t *testing.T) {
	p := newPair3349(t, "3452")
	const tags = "/api/v1/admin/tags"
	mark := "zq" + strings.ReplaceAll(p.persona, "-", "")
	right, wrong := mark+"finance", mark+"finanse"
	a, b, c := save2507(t, p.ann.c, "Alpha", right), save2507(t, p.ann.c, "Beta", strings.ToUpper(right)), save2507(t, p.bob.c, "Gamma", wrong)

	list := func() []map[string]any { return rows(t, p.admin.got(tags+"/list?sort=-assets&q="+mark), "items") }
	got := list()
	if len(got) != 2 || number2588(got[0]["count"]) != 2 || got[1]["looks_like"] == nil {
		t.Fatalf("one tag written two ways and one that looks like it: %s", asJSON(got))
	}
	if n := number2588(change3349(t, p.admin, http.MethodPost, tags+"/count", map[string]any{"tags": []string{right, wrong}}, http.StatusOK)["assets"]); n != 3 {
		t.Errorf("both are on %d assets together", n)
	}
	done := change3349(t, p.admin, http.MethodPost, tags+"/merge", map[string]any{"from": []string{wrong}, "into": right}, http.StatusOK)
	if got := list(); len(got) != 1 || number2588(got[0]["count"]) != 3 {
		t.Errorf("after the merge: %s", asJSON(got))
	}
	undo3349(t, p.admin, done)
	done = change3349(t, p.admin, http.MethodPost, tags+"/remove", map[string]any{"tags": []string{right, wrong}}, http.StatusOK)
	if got := list(); len(got) != 0 {
		t.Errorf("after both were removed: %s", asJSON(got))
	}
	undo3349(t, p.admin, done)
	for who, id := range map[*client]string{p.ann.c: a, p.bob.c: c} {
		if got := asJSON(who.got(assets3354 + "/" + id)["tags"]); !strings.Contains(got, mark) {
			t.Errorf("after undo %s has %s", id, got)
		}
	}
	if got := asJSON(p.ann.c.got(assets3354 + "/" + b)["tags"]); !strings.Contains(got, strings.ToUpper(right)) {
		t.Errorf("the tag comes back as it was written: %s", got)
	}
	for _, path := range []string{"/list", "/count"} {
		if status, _ := p.ann.c.rest(http.MethodPost, tags+path, jsonBody(t, map[string]any{"tags": []string{right}})); status < http.StatusBadRequest {
			t.Errorf("a member is answered %d by %s", status, path)
		}
	}
	if status, _ := p.ann.c.rest(http.MethodGet, tags+"/list", http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Errorf("a member reads every tag: %d", status)
	}
}
