//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3358: Views lists a person's saved views and the ones shared
// with them, and a deleted view waits in Trash with its shares.
//
// Wire forms: POST /api/v1/portal/views takes a JSON object with list or with
// the older filters object; GET /api/v1/portal/views/list q, f.scope and sort in
// the query.

const views3358 = "/api/v1/portal/views"

func view3358(t *testing.T, c *client, body map[string]any) string {
	t.Helper()
	id, _ := change3349(t, c, http.MethodPost, views3358, body, http.StatusCreated)["id"].(string)
	t.Cleanup(func() { c.rest(http.MethodDelete, views3358+"/"+id, http.NoBody) })
	return id
}

func TestIssue3358_ADeletedViewComesBackWithItsShares(t *testing.T) {
	p := newPair3349(t, "3358")
	newer := view3358(t, p.ann.c, map[string]any{"name": "Zebra", "list": map[string]any{"filters": map[string]any{"status": []string{"deprecated"}}, "sort": "-updated"}})
	older := view3358(t, p.ann.c, map[string]any{"name": "Aardvark", "filters": map[string]any{"status": "deprecated"}})
	change3349(t, p.ann.c, http.MethodPost, views3358+"/"+newer+"/shares", map[string]any{"shared_with_email": p.bob.email}, http.StatusCreated)

	got := p.ann.c.got(views3358 + "/list?sort=name&f.scope=mine")
	if ids3349(t, got) != older+" "+newer {
		t.Fatalf("her views by name: %s", asJSON(got))
	}
	for _, v := range rows(t, got, "items") {
		if want := asJSON(map[string]any{"status": []string{"deprecated"}}); asJSON(asMap(v["list"])["filters"]) != want {
			t.Errorf("the view %v asks for %s, not %s", v["name"], asJSON(v["list"]), want)
		}
	}
	const shared = views3358 + "/list?f.scope=shared"
	if ids3349(t, p.bob.c.got(shared)) != newer {
		t.Errorf("the view is not among the ones shared with him")
	}
	change3349(t, p.ann.c, http.MethodDelete, views3358+"/"+newer, nil, http.StatusNoContent)
	if n := number2588(p.bob.c.got(shared)["total"]); n != 0 {
		t.Errorf("%d views are shared after the view was deleted", n)
	}
	if got := ids3349(t, p.ann.c.got("/api/v1/portal/trash/list?f.kind=view")); got != newer {
		t.Fatalf("the view is not in Trash: %q", got)
	}
	change3349(t, p.ann.c, http.MethodPost, "/api/v1/portal/trash/view/"+newer+"/restore", nil, http.StatusOK)
	if ids3349(t, p.bob.c.got(shared)) != newer {
		t.Errorf("the restored view is not shared as before")
	}
}
