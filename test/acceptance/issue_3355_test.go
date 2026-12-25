//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3355: Unused lists a person's own assets that nobody opened,
// says since when opens are counted, and an opened asset leaves the list.
//
// Wire forms: GET /api/v1/portal/unused/list takes f.unopened, sort and everyone
// in the query; POST /api/v1/portal/recents a JSON object.

func TestIssue3355_UnusedAreTheAssetsNobodyOpened(t *testing.T) {
	p := newPair3349(t, "3355")
	a, b := save2507(t, p.ann.c, "Alpha"), save2507(t, p.ann.c, "Beta")
	const list = "/api/v1/portal/unused/list?sort=name&f.unopened=never"
	got := p.ann.c.got(list)
	if ids3349(t, got) != a+" "+b || number2588(got["size_bytes"]) == 0 {
		t.Fatalf("neither was opened: %s", asJSON(got))
	}
	if _, there := got["opens_counted_since"]; !there {
		t.Errorf("the answer says since when opens are counted: %s", asJSON(got))
	}
	change3349(t, p.ann.c, http.MethodPost, assets3354+"/"+a+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	change3349(t, p.bob.c, http.MethodPost, "/api/v1/portal/recents", map[string]any{"kind": "asset", "id": a}, http.StatusNoContent)
	if got := ids3349(t, p.ann.c.got(list)); got != b {
		t.Errorf("after somebody opened the first: %q", got)
	}
	if got := number2588(p.bob.c.got(list)["total"]); got != 0 {
		t.Errorf("somebody else has %d of them", got)
	}
	if status, _ := p.bob.c.rest(http.MethodGet, list+"&everyone=true", http.NoBody); status != http.StatusForbidden {
		t.Errorf("everybody's answers a member with %d", status)
	}
}
