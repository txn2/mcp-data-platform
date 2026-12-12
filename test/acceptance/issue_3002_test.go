//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3002: manage_project linked one item per call, took an automation
// only by its script id, and refused a resource folder's plain path with a
// message that did not say a library was needed. link and unlink now take
// items, a list of {kind, item}, each checked and applied as its own call
// would be and answered as applied and skipped; an automation is named by
// its id, its name or its reference; a resource folder by its library and
// path, or by its plain path with scope (and scope_id), and a plain path
// alone is refused naming the accepted forms.
//
// Wire forms: manage_project's command, project, kind, item, scope and
// scope_id are strings; items is an array of objects whose kind, item and
// scope are strings, the one form an array admits; save_asset's and
// manage_script's arguments are strings. Each is sent as literal
// tools/call params. The portal project read is a GET with no body.

const ownerEmail3002 = "asset.owner@example.com"

// asset3002 saves an asset as c and returns its id.
func asset3002(t *testing.T, c *client, label string) string {
	t.Helper()
	saved := c.call("save_asset", map[string]any{
		"name": fmt.Sprintf("acc-3002 %s %d", label, time.Now().UnixNano()), "content_type": "text/html",
		"content": "<p>acc-3002</p>", "description": "Acceptance #3002.",
	})
	id, _ := saved["asset_id"].(string)
	if id == "" {
		t.Fatalf("saving the asset: %v", saved)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id
}

// script3002 saves a script named name as c and returns its id.
func script3002(t *testing.T, c *client, name string) string {
	t.Helper()
	c.saveScript(map[string]any{"command": "create", "name": name, "source": issue2434Tick}, nil)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return issue2179ScriptID(t, c, name)
}

// linkedIDs3002 is the id of every item the portal's project read lists,
// by kind.
func linkedIDs3002(t *testing.T, c *client, project string) map[string][]string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/projects/"+project, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the portal project read answered %d: %v", status, out)
	}
	got := map[string][]string{}
	items, _ := out["items"].(map[string]any)
	for kind, raw := range items {
		list, _ := raw.([]any)
		for _, r := range list {
			it, _ := r.(map[string]any)
			got[kind] = append(got[kind], fmt.Sprint(it["id"]))
		}
	}
	return got
}

// TestIssue3002_OneCallLinksManyAndSkipsWhatItMayNot: three assets, an
// automation by its name and a global resource folder are linked by one
// call, the portal's project read lists all five, and an asset the caller
// cannot open is skipped with its reason; unlink with the same items
// removes them all.
func TestIssue3002_OneCallLinksManyAndSkipsWhatItMayNot(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project := project2892(t, owner, "Bulk", "")
	a1, a2, a3 := asset3002(t, owner, "one"), asset3002(t, owner, "two"), asset3002(t, owner, "three")
	theirs := asset3002(t, peer, "theirs")
	name := endpointName("acc-3002")
	scriptID := script3002(t, owner, name)
	folder := fmt.Sprintf("acc-3002/%d", time.Now().UnixNano())

	items := []any{
		map[string]any{"kind": "asset", "item": a1},
		map[string]any{"kind": "asset", "item": a2},
		map[string]any{"kind": "asset", "item": a3},
		map[string]any{"kind": "automation", "item": name},
		map[string]any{"kind": "resource_folder", "item": "global/" + folder},
		map[string]any{"kind": "asset", "item": theirs},
	}
	out := owner.call("manage_project", map[string]any{"command": "link", "project": project, "items": items})
	applied, _ := out["applied"].([]any)
	skipped, _ := out["skipped"].([]any)
	if len(applied) != 5 || len(skipped) != 1 {
		t.Fatalf("applied %d and skipped %d, want 5 and 1: %v", len(applied), len(skipped), out)
	}
	if s, _ := skipped[0].(map[string]any); s["item"] != theirs || !strings.Contains(fmt.Sprint(s["reason"]), "that you can open") {
		t.Errorf("the skipped item or its reason: %v", skipped[0])
	}

	linked := linkedIDs3002(t, owner, project)
	for kind, want := range map[string][]string{"asset": {a1, a2, a3}, "automation": {scriptID}, "resource_folder": {"global/" + folder}} {
		for _, id := range want {
			if !strings.Contains(strings.Join(linked[kind], " "), id) {
				t.Errorf("the portal does not list %s %s: %v", kind, id, linked[kind])
			}
		}
	}
	if strings.Contains(strings.Join(linked["asset"], " "), theirs) {
		t.Error("the skipped asset is linked")
	}

	out = owner.call("manage_project", map[string]any{"command": "unlink", "project": project, "items": items[:5]})
	if applied, _ := out["applied"].([]any); len(applied) != 5 {
		t.Fatalf("unlink applied %v", out)
	}
	if left := linkedIDs3002(t, owner, project); len(left) != 0 {
		t.Errorf("items are still linked after unlink: %v", left)
	}
}

// TestIssue3002_AnAutomationByItsNameAndAFolderByItsScope: a script's name
// links it; a name two owners hold is refused naming them; a plain folder
// path alone is refused naming the accepted forms, and links with
// scope=global.
func TestIssue3002_AnAutomationByItsNameAndAFolderByItsScope(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	project := project2892(t, owner, "Named", "")

	name := endpointName("acc-3002-name")
	scriptID := script3002(t, owner, name)
	owner.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "automation", "item": name})
	if !strings.Contains(strings.Join(linkedIDs3002(t, owner, project)["automation"], " "), scriptID) {
		t.Errorf("link by name did not link %s", scriptID)
	}

	shared := endpointName("acc-3002-shared")
	script3002(t, owner, shared)
	script3002(t, peer, shared)
	res, text, err := owner.callRaw("manage_project", map[string]any{"command": "link", "project": project, "kind": "automation", "item": shared})
	if err != nil || !res.IsError || !strings.Contains(text, ownerEmail3002) || !strings.Contains(text, emailPeer2892) {
		t.Errorf("a name two owners hold is not refused naming them: %v %s", err, text)
	}

	path := fmt.Sprintf("acc-3002/%d", time.Now().UnixNano())
	res, text, err = owner.callRaw("manage_project", map[string]any{"command": "link", "project": project, "kind": "resource_folder", "item": path})
	if err != nil || !res.IsError {
		t.Fatalf("a plain folder path is not refused: %v %s", err, text)
	}
	for _, form := range []string{"global/", "persona/<name>/", "user/<id>/"} {
		if !strings.Contains(text, form) {
			t.Errorf("the refusal does not name %s: %s", form, text)
		}
	}
	owner.call("manage_project", map[string]any{"command": "link", "project": project, "kind": "resource_folder", "item": path, "scope": "global"})
	if !strings.Contains(strings.Join(linkedIDs3002(t, owner, project)["resource_folder"], " "), "global/"+path) {
		t.Errorf("the folder with scope=global is not linked")
	}
}
