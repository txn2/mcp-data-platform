//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3487: an OAuth client says who signs in through it, a change can be
// taken back, and a revoked one stays revoked.
//
// Wire forms: POST and PUT /api/v1/admin/oauth-clients take redirect_uris as an array
// of strings; PUT carries If-Match.

func TestIssue3487_AClientIsChangedAndRevoked(t *testing.T) {
	const route = "/api/v1/admin/oauth-clients"
	// The dev stack's own OAuth server is off, as in most installs.
	p := start2958(t)
	admin := restOnly(t, p.a.base, acc2958Key)
	name := endpointName("acc-client")
	status, made := admin.based(http.MethodPost, route, "", map[string]any{"name": name, "redirect_uris": []string{"https://example.com/callback"}})
	id := asString(made["client_id"])
	if status != http.StatusCreated || id == "" {
		t.Fatalf("adding a client: %d", status)
	}
	found := rows(t, admin.got(route+"/list?q="+name), "clients")
	if len(found) != 1 || found[0]["state"] != "works" || number2588(found[0]["people"]) != 0 {
		t.Fatalf("the list: %s", asJSON(found))
	}
	opened := admin.got(route + "/" + id)
	next := map[string]any{"name": name + "-b", "redirect_uris": []string{"https://example.com/other"}}
	status, changed := admin.based(http.MethodPut, route+"/"+id, asString(opened["version"]), next)
	if status != http.StatusOK {
		t.Fatalf("changing: %d %v", status, changed)
	}
	if status, _ := admin.based(http.MethodPut, route+"/"+id, asString(opened["version"]), next); status != http.StatusConflict {
		t.Errorf("a change from the page opened before: %d", status)
	}
	if status, out := undo3479(admin, changed); status >= http.StatusBadRequest || admin.got(route + "/" + id)["name"] != name {
		t.Errorf("undo: %d %v", status, out)
	}
	if status, _ := admin.rest(http.MethodDelete, route+"/"+id, http.NoBody); status >= http.StatusBadRequest {
		t.Fatalf("revoking: %d", status)
	}
	if after := rows(t, admin.got(route+"/list?f.state=revoked&q="+name), "clients"); len(after) != 1 {
		t.Errorf("after revoking: %s", asJSON(after))
	}
	for _, path := range []string{route + "/list", route + "/" + id} {
		if status, _ := restOnly(t, p.a.base, acc2958Analyst).rest(http.MethodGet, path, http.NoBody); status != http.StatusForbidden {
			t.Errorf("an analyst reads %s: %d", path, status)
		}
	}
}
