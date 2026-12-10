//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2987: a project with sub-projects opens on them.
// manage_project get and the portal's project route report each sub-project
// with its status, Leads, team size, the linked items the reader can open and
// the fields an administrator shows in lists; Include sub-projects lists the
// descendants' work under the nearest project linking it, items the reader
// cannot open left out; the ancestors name every project the reader can
// open, and one they cannot is listed without its name.
//
// Wire forms: manage_project takes command, project, name, parent, email,
// role, kind and item as strings, include_sub_projects as a JSON boolean and
// fields as a JSON object of strings, one form each, sent as literal
// tools/call params. PUT /api/v1/admin/project-fields takes a JSON object
// with show_in_lists as a boolean; GET /api/v1/portal/projects/{id}/items
// takes include_sub_projects=true in the query.

// sub2987 is the sub-project named id in a project view, nil for none.
func sub2987(view map[string]any, id string) map[string]any {
	list, _ := view["sub_projects"].([]any)
	for _, s := range list {
		if m, _ := s.(map[string]any); asString(m["id"]) == id {
			return m
		}
	}
	return nil
}

func TestIssue2987_AParentReportsItsSubProjects(t *testing.T) {
	admin := connectAs(t, keyAdmin2604)
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	status, field := admin.rest(http.MethodPut, "/api/v1/admin/project-fields", jsonBody(t, map[string]any{
		"label": "Phase " + unique1579(), "type": "text", "visibility": "team", "show_in_lists": true,
	}))
	if status != http.StatusOK {
		t.Fatalf("defining a field: %d %v", status, field)
	}
	fid := asString(field["id"])
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/admin/project-fields/"+fid, nil) })

	parent := project2892(t, owner, "Client", "")
	child := project2892(t, owner, "Client website", parent)
	owner.call("manage_project", map[string]any{"command": "update", "project": child, "fields": map[string]any{fid: "Build"}})
	private := saveAsset1787(t, owner, "text/markdown", "# Owner only "+unique1579())
	owner.call("manage_project", map[string]any{"command": "link", "project": child, "kind": "asset", "item": private})
	owner.call("manage_project", map[string]any{"command": "set_member", "project": parent, "email": emailPeer2892, "role": "member"})

	mine := sub2987(owner.call("manage_project", map[string]any{"command": "get", "project": parent}), child)
	if mine == nil {
		t.Fatalf("the parent reports no sub-project %s", child)
	}
	if mine["status"] != "active" || mine["item_count"] != float64(1) || !strings.Contains(text2892(mine["leads"]), "asset.owner@example.com") {
		t.Errorf("the sub-project's row: %v", mine)
	}
	if !strings.Contains(text2892(mine["fields"]), "Build") {
		t.Errorf("a field shown in lists is not in the row: %v", mine["fields"])
	}
	// The peer cannot open the owner's asset, so it is not counted for them.
	theirs := sub2987(peer.call("manage_project", map[string]any{"command": "get", "project": parent}), child)
	if theirs == nil || theirs["item_count"] != float64(0) {
		t.Errorf("an item the reader cannot open was counted: %v", theirs)
	}
	// The portal route reports the same.
	if status, got := owner.rest(http.MethodGet, "/api/v1/portal/projects/"+parent, nil); status != http.StatusOK || sub2987(got, child) == nil {
		t.Errorf("the portal route: %d, sub-projects %v", status, got["sub_projects"])
	}
}

func TestIssue2987_IncludeSubProjectsListsTheirWork(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	parent := project2892(t, owner, "Programme", "")
	child := project2892(t, owner, "Programme launch", parent)
	shared := saveAsset1787(t, peer, "text/markdown", "# Shared "+unique1579())
	private := saveAsset1787(t, owner, "text/markdown", "# Private "+unique1579())
	owner.call("manage_project", map[string]any{"command": "set_member", "project": parent, "email": emailPeer2892, "role": "member"})
	peer.call("manage_project", map[string]any{"command": "link", "project": child, "kind": "asset", "item": shared})
	owner.call("manage_project", map[string]any{"command": "link", "project": child, "kind": "asset", "item": private})

	own := peer.call("manage_project", map[string]any{"command": "items", "project": parent})
	if strings.Contains(text2892(own), shared) {
		t.Errorf("the parent's own items list a sub-project's work: %v", own)
	}
	within := peer.call("manage_project", map[string]any{"command": "items", "project": parent, "include_sub_projects": true})
	raw := text2892(within)
	if !strings.Contains(raw, shared) || !strings.Contains(raw, `"project":"`+child+`"`) {
		t.Errorf("Include sub-projects does not list the sub-project's item under it: %s", raw)
	}
	if strings.Contains(raw, private) {
		t.Errorf("an item the reader cannot open is listed: %s", raw)
	}
	status, rest := peer.rest(http.MethodGet, "/api/v1/portal/projects/"+parent+"/items?include_sub_projects=true", nil)
	if status != http.StatusOK || !strings.Contains(text2892(rest), shared) || strings.Contains(text2892(rest), private) {
		t.Errorf("the portal route: %d %v", status, rest)
	}
}

func TestIssue2987_TheAncestorsNameWhatTheReaderCanOpen(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	top := project2892(t, owner, "Account", "")
	mid := project2892(t, owner, "Account web", top)
	leaf := project2892(t, owner, "Account web launch", mid)
	owner.call("manage_project", map[string]any{"command": "set_member", "project": leaf, "email": emailPeer2892, "role": "member"})

	mine := text2892(owner.call("manage_project", map[string]any{"command": "get", "project": leaf})["ancestors"])
	if !strings.Contains(mine, top) || !strings.Contains(mine, mid) {
		t.Errorf("the owner's ancestors: %s", mine)
	}
	got := peer.call("manage_project", map[string]any{"command": "get", "project": leaf})
	list, _ := got["ancestors"].([]any)
	if len(list) != 2 {
		t.Fatalf("the peer's ancestors: %v", got["ancestors"])
	}
	raw := text2892(list)
	if strings.Contains(raw, top) || strings.Contains(raw, mid) || strings.Contains(raw, "Account") {
		t.Errorf("an ancestor the reader is not on is named: %s", raw)
	}
}
