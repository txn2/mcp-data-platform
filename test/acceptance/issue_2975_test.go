//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #2975: an editor share lets its holder change the asset
// through manage_asset as it does in the portal. patch and update with new
// content write a version attributed to the editor; a viewer share is
// refused both, naming the editor share as what is missing; an editor's
// delete is refused, as in the portal.
//
// Wire forms: manage_asset takes action, asset_id, content, change_summary,
// recipient and permission as strings and edits as a JSON array of objects of
// find and replace strings, one form each, sent as literal tools/call params.

// shared2975 saves an asset as the owner and shares it with the peer.
func shared2975(t *testing.T, owner *client, permission string) string {
	t.Helper()
	id := saveAsset1787(t, owner, "text/markdown", "# Plan\n\nStatus: draft\n")
	owner.call("manage_asset", map[string]any{"action": "share", "asset_id": id, "recipient": devPeerEmailAddr, "permission": permission})
	return id
}

// newest2975 is the newest version entry of an asset, as its owner lists it.
func newest2975(t *testing.T, owner *client, id string) map[string]any {
	t.Helper()
	list, _ := owner.call("manage_asset", map[string]any{"action": "list_versions", "asset_id": id})["versions"].([]any)
	if len(list) == 0 {
		t.Fatalf("no versions of %s", id)
	}
	first, _ := list[0].(map[string]any)
	return first
}

func TestIssue2975_AnEditorPatchesAndUpdates(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, devPeerAPIKey)
	id := shared2975(t, owner, "editor")

	peer.call("manage_asset", map[string]any{
		"action": "patch", "asset_id": id, "change_summary": "Mark it reviewed.",
		"edits": []any{map[string]any{"find": "Status: draft", "replace": "Status: reviewed"}},
	})
	v := newest2975(t, owner, id)
	if v["version"] != float64(2) || !strings.Contains(text2892(v), devPeerEmailAddr) {
		t.Errorf("the patch's version is not the editor's: %v", v)
	}
	if got := content2962(owner, id); !strings.Contains(got, "Status: reviewed") {
		t.Errorf("the patch did not land: %s", got)
	}

	peer.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "# Plan\n\nStatus: approved\n", "change_summary": "Approve."})
	v = newest2975(t, owner, id)
	if v["version"] != float64(3) || !strings.Contains(text2892(v), devPeerEmailAddr) {
		t.Errorf("the update's version is not the editor's: %v", v)
	}

	res, text, err := peer.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id})
	if err != nil || !res.IsError {
		t.Errorf("an editor deleted the asset: %v %s", err, text)
	}
}

func TestIssue2975_AViewerIsToldTheEditorShareIsMissing(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, devPeerAPIKey)
	id := shared2975(t, owner, "viewer")
	for _, args := range []map[string]any{
		{"action": "patch", "asset_id": id, "edits": []any{map[string]any{"find": "Status: draft", "replace": "Status: hijacked"}}},
		{"action": "update", "asset_id": id, "content": "# Hijacked\n"},
	} {
		res, text, err := peer.callRaw("manage_asset", args)
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError || !strings.Contains(text, "editor share") {
			t.Errorf("a viewer's %v: %s", args["action"], text)
		}
	}
	if got := content2962(owner, id); !strings.Contains(got, "Status: draft") {
		t.Errorf("a viewer changed the asset: %s", got)
	}
}
