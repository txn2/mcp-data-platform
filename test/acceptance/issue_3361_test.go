//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3361: a collection's page answers its sections with a page of
// their assets, who can open it, and says when somebody else saved first.
//
// Wire forms: GET /api/v1/portal/collections/{id}/page nothing,
// /{id}/assets/list page and per_page in the query; DELETE /{id}/items/{item}
// nothing.

func TestIssue3361_AReaderSeesTheCollectionAndMayNotChangeIt(t *testing.T) {
	p := newPair3349(t, "3361")
	a, b := save2507(t, p.ann.c, "Alpha"), save2507(t, p.ann.c, "Beta")
	id := collection3360(t, p.ann.c, "Monday pack", a, b)
	change3349(t, p.ann.c, http.MethodPost, collections3360+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)

	page := p.bob.c.got(collections3360 + "/" + id + "/page")
	if len(rows(t, page, "sections")) != 2 || number2588(page["assets"]) != 2 || page["shared_by"] != p.ann.email || page["can_edit"] != false {
		t.Errorf("the page for a reader: %s", asJSON(page))
	}
	first := p.ann.c.got(collections3360 + "/" + id + "/assets/list?per_page=1")
	items := rows(t, first, "items")
	if number2588(first["total"]) != 2 || len(items) != 1 || items[0]["asset_id"] != a {
		t.Fatalf("one of two assets, in the collection's order: %s", asJSON(first))
	}
	item, _ := items[0]["id"].(string)
	if status, _ := p.bob.c.rest(http.MethodDelete, collections3360+"/"+id+"/items/"+item, http.NoBody); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("a reader removing an asset answers %d", status)
	}
	if status, out := p.ann.c.rest(http.MethodDelete, collections3360+"/"+id+"/items/"+item, http.NoBody); status >= http.StatusMultipleChoices {
		t.Fatalf("removing an asset: %d %v", status, out)
	}
	if n := number2588(p.ann.c.got(collections3360 + "/" + id + "/page")["assets"]); n != 1 {
		t.Errorf("%d assets are left", n)
	}
}

func TestIssue3361_WhoCanOpenACollectionIsNamedToItsOwnerOnly(t *testing.T) {
	p := newPair3349(t, "3361w")
	id := collection3360(t, p.ann.c, "Papers")
	change3349(t, p.ann.c, http.MethodPost, collections3360+"/"+id+"/shares", map[string]any{"shared_with_email": p.bob.email, "notify": false}, http.StatusCreated)
	if who := p.ann.c.got(collections3360 + "/" + id + "/who-can-open"); number2588(who["total"]) != 2 || !strings.Contains(asJSON(who["people"]), p.bob.email) {
		t.Errorf("for its owner: %s", asJSON(who))
	}
	if who := p.bob.c.got(collections3360 + "/" + id + "/who-can-open"); strings.Contains(asJSON(who), "@") {
		t.Errorf("for a reader: %s", asJSON(who))
	}
}

// TestIssue3361_AnAdministratorOpensACollectionByEitherRoute: without a share,
// as its page does; a stranger by neither.
func TestIssue3361_AnAdministratorOpensACollectionByEitherRoute(t *testing.T) {
	p := newPair3349(t, "3361a")
	path := collections3360 + "/" + collection3360(t, p.ann.c, "Papers")
	if got := p.admin.got(path); got["is_owner"] != false || got["can_manage"] != true {
		t.Errorf("the record for an administrator: %s", asJSON(got))
	}
	p.admin.got(path + "/page")
	for _, route := range []string{path, path + "/page"} {
		if status, _ := p.bob.c.rest(http.MethodGet, route, http.NoBody); status != http.StatusForbidden && status != http.StatusNotFound {
			t.Errorf("%s answers a stranger with %d", route, status)
		}
	}
}
