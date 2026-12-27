//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3590: the first page of a project is titled "About" and the
// project's name, wherever the project is made, and follows a rename until a
// person gives the page a title of their own.
//
// Pages of the last release are held to it by test/upgrade.
//
// Wire forms: POST /api/v1/portal/projects and PATCH
// /api/v1/portal/projects/{id} take a JSON object with name as a string;
// manage_project create and update take name as a string, sent as literal
// tools/call params. The answers carry the page as brief and brief_page_id.

const projects3590 = "/api/v1/portal/projects"

// first3590 is the project's first page as manage_project answers it.
func first3590(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	return asMap(c.call("manage_project", map[string]any{"command": "get", "project": id})["brief"])
}

func title3590(t *testing.T, c *client, id, want string) {
	t.Helper()
	if got := asString(first3590(t, c, id)["title"]); got != want {
		t.Errorf("the first page is titled %q, want %q", got, want)
	}
	_, list := c.rest(http.MethodGet, projects3590+"/"+id+"/pages/list", http.NoBody)
	own, _ := list["own"].([]any)
	if len(own) == 0 || asMap(own[0])["id"] != list["brief_page_id"] || asString(asMap(own[0])["title"]) != want {
		t.Errorf("the Knowledge tab does not start with %q: %s", want, asJSON(list))
	}
}

func TestIssue3590_TheFirstPageIsNamedAfterTheProject(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	name := "Harbor Street " + unique1579()
	made := map[string]string{}
	for how, make := range map[string]func() map[string]any{
		"the portal": func() map[string]any {
			status, out := c.rest(http.MethodPost, projects3590, jsonBody(t, map[string]any{"name": name}))
			if status != http.StatusCreated && status != http.StatusOK {
				t.Fatalf("creating in the portal: %d %v", status, out)
			}
			return out
		},
		"manage_project": func() map[string]any {
			return c.call("manage_project", map[string]any{"command": "create", "name": name})
		},
	} {
		id := asString(make()["id"])
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_project", map[string]any{"command": "delete", "project": id}) })
		made[how] = id
		// Both have the same name.
		title3590(t, c, id, "About "+name)
	}

	portal, tool := made["the portal"], made["manage_project"]
	if status, out := c.rest(http.MethodPatch, projects3590+"/"+portal, jsonBody(t, map[string]any{"name": name + " B"})); status != http.StatusOK {
		t.Fatalf("renaming in the portal: %d %v", status, out)
	}
	c.call("manage_project", map[string]any{"command": "update", "project": tool, "name": name + " C"})
	title3590(t, c, portal, "About "+name+" B")
	title3590(t, c, tool, "About "+name+" C")

	page := first3590(t, c, tool)
	write3048(t, c, asString(page["id"]), "Start here", asString(page["body"]))
	c.call("manage_project", map[string]any{"command": "update", "project": tool, "name": name + " D"})
	title3590(t, c, tool, "Start here")
}
