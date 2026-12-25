//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3449: an administrator finds everybody's assets and gives them
// to somebody else, with a result for each, and takes it back.
//
// Wire forms: POST /api/v1/admin/assets/owner takes a JSON object with
// keep_access left out, true and false; GET /api/v1/portal/assets/list everyone
// and f.owner in the query.

func TestIssue3449_AnAdministratorChangesTheOwnerOfMany(t *testing.T) {
	p := newPair3349(t, "3449")
	const owner = "/api/v1/admin/assets/owner"
	for what, c := range map[string]struct {
		body map[string]any
		sees int
	}{
		"left out": {map[string]any{}, http.StatusOK},
		"yes":      {map[string]any{"keep_access": true}, http.StatusOK},
		"no":       {map[string]any{"keep_access": false}, http.StatusNotFound},
	} {
		id := save2507(t, p.ann.c, "Handed over")
		c.body["ids"], c.body["email"] = []string{id, "not-an-asset"}, p.bob.email
		if status, _ := p.bob.c.rest(http.MethodPost, owner, jsonBody(t, c.body)); status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("a member taking it is answered %d", status)
		}
		done := change3349(t, p.admin, http.MethodPost, owner, c.body, http.StatusOK)
		if len(done["applied"].([]any)) != 1 || len(done["skipped"].([]any)) != 1 {
			t.Fatalf("one changed and one not found: %s", asJSON(done))
		}
		if got := p.bob.c.got(assets3354 + "/" + id)["owner_email"]; got != p.bob.email {
			t.Errorf("the owner is %v", got)
		}
		if status, _ := p.ann.c.rest(http.MethodGet, assets3354+"/"+id, http.NoBody); status != c.sees && (c.sees == http.StatusOK || status != http.StatusForbidden) {
			t.Errorf("keep_access %s: the owner before is answered %d", what, status)
		}
		undo3349(t, p.admin, done)
		if got := p.ann.c.got(assets3354 + "/" + id)["owner_email"]; got != p.ann.email {
			t.Errorf("after undo the owner is %v", got)
		}
	}
	got := p.admin.got(assets3354 + "/list?everyone=true&f.owner=" + url.QueryEscape(p.ann.email))
	if number2588(got["total"]) != 3 {
		t.Errorf("an administrator finds her three assets: %s", asJSON(got["total"]))
	}
	change3349(t, p.admin, http.MethodPost, owner, map[string]any{"ids": []string{"x"}, "email": "nobody@nowhere.example"}, http.StatusBadRequest)
}
