//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3450: an administrator gives a collection to somebody else, who
// can then view what is inside.
//
// Wire forms: POST /api/v1/admin/collections/owner takes a JSON object.

func TestIssue3450_TheNewOwnerOfACollectionCanViewWhatIsInside(t *testing.T) {
	p := newPair3349(t, "3450")
	a := save2507(t, p.ann.c, "Alpha")
	id := collection3360(t, p.ann.c, "Monday pack", a)
	if status, _ := p.bob.c.rest(http.MethodGet, assets3354+"/"+a, http.NoBody); status == http.StatusOK {
		t.Fatal("he can open the asset before the change")
	}
	done := change3349(t, p.admin, http.MethodPost, "/api/v1/admin/collections/owner", map[string]any{"ids": []string{id}, "email": p.bob.email}, http.StatusOK)
	if len(done["applied"].([]any)) != 1 {
		t.Fatalf("changing the owner: %s", asJSON(done))
	}
	if page := p.bob.c.got(collections3360 + "/" + id + "/page"); page["owner_email"] != p.bob.email || page["can_manage"] != true {
		t.Errorf("he owns it: %s", asJSON(page))
	}
	if got := p.bob.c.got(assets3354 + "/" + a); got["owner_email"] != p.ann.email {
		t.Errorf("the asset keeps its owner: %s", asJSON(got["owner_email"]))
	}
	undo3349(t, p.admin, done)
	if status, _ := p.bob.c.rest(http.MethodGet, assets3354+"/"+a, http.NoBody); status == http.StatusOK {
		t.Error("he can still open the asset after undo")
	}
}
