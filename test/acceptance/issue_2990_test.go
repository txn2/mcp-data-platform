//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2990: every list is filtered, tagged and added to by
// project. A list page asks which projects each of its rows is in with one
// call per kind (item-projects items=), an item in no project answers [],
// the projects named are only those the reader is on, and Add to project
// links the item by the id the list already holds; a personal prompt is
// linked by its id, which tells two owners' prompts of one name apart. A filtered list reads the
// project's items of its kind, sub-projects' included.
//
// Wire forms: manage_project takes command, project, kind and item as
// strings and include_sub_projects as a JSON boolean, one form each, sent as
// literal tools/call params; manage_prompt create takes its fields as
// strings. POST /api/v1/portal/projects/{id}/links takes a JSON object of
// strings; GET /api/v1/portal/item-projects takes kind and items (a
// comma-separated list) in the query; GET /api/v1/portal/projects/{id}/items
// takes kind and include_sub_projects in the query.

// rows2990 is the item-projects answer for kind and the given items.
func rows2990(t *testing.T, c *client, kind string, items ...string) map[string]any {
	t.Helper()
	q := "/api/v1/portal/item-projects?kind=" + kind + "&items=" + url.QueryEscape(strings.Join(items, ","))
	status, out := c.rest(http.MethodGet, q, nil)
	if status != http.StatusOK {
		t.Fatalf("item-projects %s: %d %v", kind, status, out)
	}
	rows, _ := out["items"].(map[string]any)
	return rows
}

func TestIssue2990_EveryKindsRowsNameTheirProjects(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	parent := project2892(t, owner, "Acme", "")
	child := project2892(t, owner, "Acme booking", parent)
	asset := saveAsset1787(t, owner, "text/markdown", "# Logo options "+unique1579())
	loose := saveAsset1787(t, owner, "text/markdown", "# Not filed "+unique1579())
	promptName := fmt.Sprintf("acceptance-2990-%d", time.Now().UnixNano())
	promptID := asString(owner.call("manage_prompt", map[string]any{
		"command": "create", "name": promptName, "display_name": "Acceptance 2990",
		"description": "Acceptance 2990 fixture.", "content": "Draft the release note.", "scope": "personal",
	})["id"])
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_prompt", map[string]any{"command": "delete", "name": promptName})
	})

	// Add to project, from the asset's menu and the prompt's.
	for kind, item := range map[string]string{"asset": asset, "prompt": promptID} {
		if status, out := owner.rest(http.MethodPost, "/api/v1/portal/projects/"+child+"/links", jsonBody(t, map[string]any{"kind": kind, "item": item})); status/100 != 2 {
			t.Fatalf("adding the %s to the project: %d %v", kind, status, out)
		}
	}
	rows := rows2990(t, owner, "asset", asset, loose)
	if !strings.Contains(text2892(rows[asset]), child) || !strings.Contains(text2892(rows[asset]), "Acme booking") {
		t.Errorf("the asset's row does not name its project: %v", rows[asset])
	}
	if got := text2892(rows[loose]); got != "[]" {
		t.Errorf("an asset in no project answered %s, want []", got)
	}
	if got := rows2990(t, owner, "prompt", promptID); !strings.Contains(text2892(got[promptID]), child) {
		t.Errorf("the prompt's row does not name its project: %v", got)
	}

	// The filtered list of a parent includes its sub-projects' items.
	status, list := owner.rest(http.MethodGet, "/api/v1/portal/projects/"+parent+"/items?kind=asset&include_sub_projects=true", nil)
	if status != http.StatusOK || !strings.Contains(text2892(list), asset) || strings.Contains(text2892(list), loose) {
		t.Errorf("Assets filtered to the parent: %d %v", status, list)
	}
	only := owner.call("manage_project", map[string]any{"command": "items", "project": parent, "kind": "asset"})
	if strings.Contains(text2892(only), asset) {
		t.Errorf("Only this project lists a sub-project's item: %v", only)
	}
}

func TestIssue2990_ARowNamesOnlyProjectsTheReaderIsOn(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	mine := project2892(t, owner, "Shared work", "")
	secret := project2892(t, owner, "Owner only", "")
	asset := saveAsset1787(t, owner, "text/markdown", "# Filed twice "+unique1579())
	owner.call("manage_project", map[string]any{"command": "link", "project": mine, "kind": "asset", "item": asset})
	owner.call("manage_project", map[string]any{"command": "link", "project": secret, "kind": "asset", "item": asset})
	owner.call("manage_project", map[string]any{"command": "set_member", "project": mine, "email": emailPeer2892, "role": "member"})
	owner.call("manage_asset", map[string]any{"action": "share", "asset_id": asset, "recipient": emailPeer2892, "permission": "viewer"})

	got := text2892(rows2990(t, peer, "asset", asset)[asset])
	if !strings.Contains(got, mine) {
		t.Errorf("the peer's row does not name the project they are on: %s", got)
	}
	if strings.Contains(got, secret) || strings.Contains(got, "Owner only") {
		t.Errorf("the peer's row names a project they are not on: %s", got)
	}
}
