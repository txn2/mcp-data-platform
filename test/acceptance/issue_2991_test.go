//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2991: a new project page is made from its title alone and
// then written in the knowledge editor, in the project. The page is created
// with no body, saved by the editor through the knowledge page route a Member
// of the team may write, and read back in the project with what the editor
// saved; a Viewer reads it and is refused the save and the delete.
//
// Wire forms: POST /api/v1/portal/projects/{id}/knowledge takes a JSON object
// with title and body as strings (body empty); PUT
// /api/v1/portal/knowledge-pages/{id} takes a JSON object with title, body
// and change_summary as strings and tags as an array; manage_project takes
// command, project, email and role as strings.

func TestIssue2991_ANewPageIsATitleThenTheEditor(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Pages", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})

	status, created := peer.rest(http.MethodPost, "/api/v1/portal/projects/"+id+"/knowledge", jsonBody(t, map[string]any{"title": "Decisions", "body": ""}))
	if status != http.StatusCreated {
		t.Fatalf("a page from its title alone: %d %v", status, created)
	}
	page := asString(created["id"])
	body := "## Hosting\n\nWe host on the platform's sites."
	status, saved := peer.rest(http.MethodPut, "/api/v1/portal/knowledge-pages/"+page, jsonBody(t, map[string]any{
		"title": "Decisions", "body": body, "tags": []string{}, "change_summary": "First decisions.",
	}))
	if status != http.StatusOK {
		t.Fatalf("the editor's save by a Member: %d %v", status, saved)
	}
	status, read := peer.rest(http.MethodGet, "/api/v1/portal/projects/"+id+"/knowledge/"+page, nil)
	if status != http.StatusOK || !strings.Contains(text2892(read), "We host on the platform") {
		t.Errorf("the page read in the project: %d %v", status, read)
	}

	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "viewer"})
	if status, _ := peer.rest(http.MethodPut, "/api/v1/portal/knowledge-pages/"+page, jsonBody(t, map[string]any{
		"title": "Decisions", "body": "overwritten", "tags": []string{},
	})); status/100 == 2 {
		t.Errorf("a Viewer saved the project's page: %d", status)
	}
	if status, _ := peer.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+page, nil); status/100 == 2 {
		t.Errorf("a Viewer deleted the project's page: %d", status)
	}
}
