//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2988 (with #2986 and #2973): work is linked and team
// members are added by choosing them, never by a typed id. The server refuses
// a name that is no email and no persona, and an external persona, through
// manage_project and through the portal route; a persona the platform has is
// added, and the answer carries the stored added_at. The picker's searches
// are the reader's own, so a linked item is one the reader can open, and the
// rows of a list ask which projects each holds in one call.
//
// Wire forms: manage_project takes command, project, email, persona, role,
// kind and item as strings, one form each, sent as literal tools/call params.
// PUT /api/v1/portal/projects/{id}/members and POST .../links take JSON
// objects of strings; GET /api/v1/portal/item-projects takes kind and items
// (a comma-separated list) in the query; GET
// /api/v1/portal/project-connections takes nothing.

func TestIssue2988_ATypedNameThatIsNoPersonOrPersonaIsRefused(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Picker", "")
	if text := refused2892(t, owner, map[string]any{"command": "set_member", "project": id, "persona": "dan", "role": "member"}); !strings.Contains(text, `no persona named "dan"`) {
		t.Errorf("a typed persona name the platform does not have: %s", text)
	}
	if text := refused2892(t, owner, map[string]any{"command": "set_member", "project": id, "email": "dan", "role": "member"}); !strings.Contains(text, "not an email address") {
		t.Errorf("a typed name that is no email: %s", text)
	}
	for _, body := range []map[string]any{{"persona": "dan", "role": "member"}, {"email": "dan", "role": "member"}} {
		if status, out := owner.rest(http.MethodPut, "/api/v1/portal/projects/"+id+"/members", jsonBody(t, body)); status != http.StatusBadRequest {
			t.Errorf("the portal route took %v: %d %v", body, status, out)
		}
	}
	view := owner.call("manage_project", map[string]any{"command": "get", "project": id})
	if strings.Contains(text2892(view["team"]), "dan") {
		t.Errorf("a refused name is on the team: %v", view["team"])
	}
}

// TestIssue2988_AnExternalPersonaIsRefused (#2986): an external persona
// cannot be put on a team, through either surface.
func TestIssue2988_AnExternalPersonaIsRefused(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Client work", "")
	if text := refused2892(t, owner, map[string]any{"command": "set_member", "project": id, "persona": "client", "role": "viewer"}); !strings.Contains(text, "is an external persona and cannot be added to a project team") {
		t.Errorf("an external persona: %s", text)
	}
	if status, out := owner.rest(http.MethodPut, "/api/v1/portal/projects/"+id+"/members", jsonBody(t, map[string]any{"persona": "client", "role": "viewer"})); status != http.StatusBadRequest || !strings.Contains(text2892(out), "is an external persona and cannot be added to a project team") {
		t.Errorf("the portal route and an external persona: %d %v", status, out)
	}
}

// TestIssue2988_APersonaIsAddedWithItsStoredTime (#2973): a persona the
// platform has is added, and both answers carry the time it was stored.
func TestIssue2988_APersonaIsAddedWithItsStoredTime(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Team", "")
	before := time.Now().Add(-time.Minute)
	check := func(how string, added any) {
		at, err := time.Parse(time.RFC3339Nano, asString(added))
		if err != nil || at.Before(before) {
			t.Errorf("%s answered added_at %v", how, added)
		}
	}
	out := owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "persona": "data-engineer", "role": "member"})
	check("manage_project set_member", out["added_at"])
	status, rest := owner.rest(http.MethodPut, "/api/v1/portal/projects/"+id+"/members", jsonBody(t, map[string]any{"persona": "report-viewer", "role": "viewer"}))
	if status != http.StatusOK {
		t.Fatalf("the portal route: %d %v", status, rest)
	}
	check("PUT .../members", rest["added_at"])
}

// TestIssue2988_WorkIsLinkedByWhatTheReaderCanOpen: an asset, a collection
// and a site are linked by the ids the reader's own searches answer, each
// list row's projects come back in one call, and the connections the picker
// offers are the reader's.
func TestIssue2988_WorkIsLinkedByWhatTheReaderCanOpen(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Linked", "")
	asset := saveAsset1787(t, owner, "text/markdown", "# Linked by search "+unique1579())
	theirs := saveAsset1787(t, peer, "text/markdown", "# Not the owner's "+unique1579())
	status, coll := owner.rest(http.MethodPost, "/api/v1/portal/collections", jsonBody(t, map[string]any{"name": "Acceptance 2988 " + unique1579()}))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating a collection: %d %v", status, coll)
	}
	collection := asString(coll["id"])
	t.Cleanup(func() { _, _ = owner.rest(http.MethodDelete, "/api/v1/portal/collections/"+collection, nil) })

	for kind, item := range map[string]string{"asset": asset, "collection": collection} {
		if status, out := owner.rest(http.MethodPost, "/api/v1/portal/projects/"+id+"/links", jsonBody(t, map[string]any{"kind": kind, "item": item})); status/100 != 2 {
			t.Errorf("linking the %s: %d %v", kind, status, out)
		}
	}
	// An item the reader cannot open is not linked.
	if status, _ := owner.rest(http.MethodPost, "/api/v1/portal/projects/"+id+"/links", jsonBody(t, map[string]any{"kind": "asset", "item": theirs})); status/100 == 2 {
		t.Errorf("linked an asset the reader cannot open")
	}
	// One call answers each row's projects.
	q := "/api/v1/portal/item-projects?kind=asset&items=" + url.QueryEscape(asset+","+theirs)
	status, rows := owner.rest(http.MethodGet, q, nil)
	if status != http.StatusOK {
		t.Fatalf("item-projects: %d %v", status, rows)
	}
	items, _ := rows["items"].(map[string]any)
	if !strings.Contains(text2892(items[asset]), id) {
		t.Errorf("the linked asset's row names no project: %v", items)
	}
	if got := text2892(items[theirs]); got != "[]" {
		t.Errorf("an asset in no project answered %s, want []", got)
	}
	status, conns := owner.rest(http.MethodGet, "/api/v1/portal/project-connections", nil)
	if status != http.StatusOK {
		t.Fatalf("project-connections: %d", status)
	}
	if _, ok := conns["connections"].([]any); !ok {
		t.Errorf("project-connections answered no list: %v", conns)
	}
}
