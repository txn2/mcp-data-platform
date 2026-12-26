//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2940: an asset's editors add people who can view it, unless
// its owner turns that off.
//
// Wire forms: manage_asset takes action, asset_id, recipient, permission,
// access_mode, expires_in and share_id as JSON strings; the portal's share
// routes take the same in JSON objects, and PUT .../sharing takes
// editors_share as a JSON boolean, true and false.

// edited2940 is an asset its owner shared with the peer as an editor.
func edited2940(t *testing.T) (owner, editor *client, id, marker string) {
	t.Helper()
	owner, editor = connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, marker = saveReport(t, owner, "2940")
	owner.share2947(id, devPeerEmailAddr, "editor")
	return owner, editor, id, marker
}

func sharing2940(t *testing.T, owner *client, id string, on bool) {
	t.Helper()
	if status, got := owner.rest(http.MethodPut, "/api/v1/portal/assets/"+id+"/sharing", jsonBody(t, map[string]any{"editors_share": on})); status != http.StatusOK || got["editors_share"] != on {
		t.Fatalf("setting editors_share %v: %d %v", on, status, got)
	}
}

// refusedShare2940 sends the share both ways an editor can, and fails the test where
// either goes ahead.
func (c *client) refusedShare2940(what, id string, args map[string]any) {
	c.t.Helper()
	tool := map[string]any{"action": "share", "asset_id": id}
	body := map[string]any{}
	for k, v := range args {
		tool[k], body[k] = v, v
	}
	if r, ok := body["recipient"]; ok {
		delete(body, "recipient")
		body["shared_with_email"] = r
	}
	if res, text, err := c.callRaw("manage_asset", tool); err != nil || !res.IsError {
		c.t.Errorf("%s through the tool: %v %s", what, err, text)
	}
	if status, got := c.rest(http.MethodPost, "/api/v1/portal/assets/"+id+"/shares", jsonBody(c.t, body)); status < http.StatusBadRequest {
		c.t.Errorf("%s through the portal: %d %v", what, status, got)
	}
}

func TestIssue2940_AnEditorAddsAViewer(t *testing.T) {
	owner, editor, id, _ := edited2940(t)
	viewer := connectAs(t, viewerKey2947)
	if status, _ := portalAsset2502(t, viewer, id); status == http.StatusOK {
		t.Fatal("the viewer opens it before anyone shared it")
	}
	out := editor.share2947(id, viewerEmail2947, "")
	if out["outcome"] != "created" || out["permission"] != "viewer" || strings.Contains(asJSON(out), `"token"`) {
		t.Fatalf("an editor's share: %v", out)
	}
	if status, _ := portalAsset2502(t, viewer, id); status != http.StatusOK {
		t.Errorf("the person added cannot open it: %d", status)
	}
	if mayEdit2947(viewer, id) {
		t.Error("the person an editor added can edit")
	}
	// The owner sees who added them; the editor sees theirs and no tokens.
	held := with2947(t, owner, id, viewerEmail2947)
	if len(held) != 1 || held[0]["created_by"] != devPeerEmailAddr {
		t.Errorf("the owner does not see who added them: %v", held)
	}
	owner.call("manage_asset", map[string]any{"action": "share", "asset_id": id, "access_mode": "public", "expires_in": "24h"})
	token := ""
	for _, s := range assetShares(t, owner, id) {
		if s["access_mode"] == "public" {
			token, _ = s["token"].(string)
		}
	}
	seen := asJSON(assetShares(t, editor, id)) + asJSON(editor.call("manage_asset", map[string]any{"action": "list_shares", "asset_id": id}))
	if token == "" || strings.Contains(seen, token) || strings.Contains(seen, `"public"`) {
		t.Errorf("the editor sees the owner's link: %s", seen)
	}
	// They remove whom they added.
	removed := editor.call("manage_asset", map[string]any{"action": "revoke_share", "share_id": held[0]["id"]})
	if !strings.Contains(asString(removed["message"]), "Revoked") {
		t.Errorf("an editor removing whom they added: %v", removed)
	}
	if n := len(with2947(t, owner, id, viewerEmail2947)); n != 0 {
		t.Errorf("%d shares remain", n)
	}
}

func TestIssue2940_WhatAnEditorCannotDo(t *testing.T) {
	owner, editor, id, _ := edited2940(t)
	for what, args := range map[string]map[string]any{
		"granting edit":       {"recipient": viewerEmail2947, "permission": "editor"},
		"a public link":       {"access_mode": "public", "expires_in": "24h"},
		"a signed-in link":    {"access_mode": "authenticated"},
		"no recipient":        {},
		"sharing with self":   {"recipient": devPeerEmailAddr, "permission": "viewer"},
		"raising themselves":  {"recipient": strings.ToUpper(devPeerEmailAddr), "permission": "editor"},
		"a channel":           {"recipient": "not-an-address", "permission": "viewer"},
		"a persona as editor": {"persona": "inventory-analyst", "permission": "editor"},
	} {
		editor.refusedShare2940(what, id, args)
	}

	// A share the owner made: unchanged by an editor, and not theirs to
	// change or remove.
	owner.share2947(id, viewerEmail2947, "editor")
	theirs := with2947(t, owner, id, viewerEmail2947)[0]
	if out := editor.share2947(id, viewerEmail2947, "viewer"); out["outcome"] != "unchanged" || out["permission"] != "editor" {
		t.Errorf("an editor sharing with someone the owner made an editor: %v", out)
	}
	mine := with2947(t, owner, id, devPeerEmailAddr)[0]
	for what, share := range map[string]map[string]any{"the owner's share": theirs, "their own": mine} {
		at := "/api/v1/portal/shares/" + fmt.Sprint(share["id"])
		if status, _ := editor.rest(http.MethodPatch, at, jsonBody(t, map[string]any{"permission": "viewer"})); status < http.StatusBadRequest {
			t.Errorf("an editor changed %s: %d", what, status)
		}
		if status, _ := editor.rest(http.MethodDelete, at, http.NoBody); status < http.StatusBadRequest {
			t.Errorf("an editor removed %s: %d", what, status)
		}
		if res, _, _ := editor.callRaw("manage_asset", map[string]any{"action": "revoke_share", "share_id": share["id"]}); !res.IsError {
			t.Errorf("an editor revoked %s through the tool", what)
		}
	}

	// One they added that the owner raised is the owner's from then on.
	const other = "marcus.johnson@example.com"
	editor.share2947(id, other, "")
	owner.share2947(id, other, "editor")
	raised := with2947(t, owner, id, other)[0]
	if status, _ := editor.rest(http.MethodDelete, "/api/v1/portal/shares/"+fmt.Sprint(raised["id"]), http.NoBody); status < http.StatusBadRequest {
		t.Errorf("an editor removed a share the owner raised: %d", status)
	}

	// The setting is the owner's, and a viewer shares nothing.
	if status, _ := editor.rest(http.MethodPut, "/api/v1/portal/assets/"+id+"/sharing", jsonBody(t, map[string]any{"editors_share": true})); status < http.StatusBadRequest {
		t.Errorf("an editor changed the setting: %d", status)
	}
	owner.share2947(id, viewerEmail2947, "viewer")
	connectAs(t, viewerKey2947).refusedShare2940("a viewer", id, map[string]any{"recipient": devPeerEmailAddr, "permission": "viewer"})
}

func TestIssue2940_TheOwnerTurnsItOff(t *testing.T) {
	owner, editor, id, marker := edited2940(t)
	_, state := editor.rest(http.MethodGet, "/api/v1/portal/assets/"+id+"/sharing", http.NoBody)
	if state["editors_share"] != true || state["role"] != "editor" {
		t.Fatalf("an asset nobody set: %v", state)
	}
	editor.share2947(id, viewerEmail2947, "")
	added := with2947(t, owner, id, viewerEmail2947)[0]

	sharing2940(t, owner, id, false)
	editor.refusedShare2940("with sharing off", id, map[string]any{"recipient": "marcus.johnson@example.com", "permission": "viewer"})
	if status, _ := editor.rest(http.MethodDelete, "/api/v1/portal/shares/"+fmt.Sprint(added["id"]), http.NoBody); status < http.StatusBadRequest {
		t.Errorf("with sharing off an editor removed a share: %d", status)
	}
	if status, _ := portalAsset2502(t, connectAs(t, viewerKey2947), id); status != http.StatusOK {
		t.Errorf("turning it off took the viewer's access away: %d", status)
	}
	sharing2940(t, owner, id, true)
	if out := editor.share2947(id, "marcus.johnson@example.com", ""); out["outcome"] != "created" {
		t.Errorf("turned on again: %v", out)
	}

	// Someone no longer an editor shares nothing.
	owner.share2947(id, devPeerEmailAddr, "viewer")
	editor.refusedShare2940("no longer an editor of "+marker, id, map[string]any{"recipient": "david.park@example.com", "permission": "viewer"})
}

// Removing whom they added, an editor is not told the name of a collection
// they cannot open.
func TestIssue2940_ACollectionTheyCannotOpenIsNotNamed(t *testing.T) {
	owner, editor, id, _ := edited2940(t)
	secret := "Acc 2940 hidden " + unique1579()
	coll := collection1832(t, owner, secret, []any{map[string]any{"title": "All", "items": []any{map[string]any{"asset_id": id}}}})
	if status, got := owner.rest(http.MethodPost, "/api/v1/portal/collections/"+coll+"/shares", jsonBody(t, map[string]any{"shared_with_email": viewerEmail2947, "permission": "viewer"})); !succeeded(status) {
		t.Fatalf("sharing the collection: %d %v", status, got)
	}
	editor.share2947(id, viewerEmail2947, "")
	added := with2947(t, owner, id, viewerEmail2947)[0]
	out := editor.call("manage_asset", map[string]any{"action": "revoke_share", "share_id": added["id"]})
	if strings.Contains(asJSON(out), secret) || !strings.Contains(asJSON(out["still_opens"]), "it is in a collection shared with them") {
		t.Errorf("what remains: %v", out)
	}
}
