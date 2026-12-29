//go:build integration

package acceptance

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3187 as #3693 left it: a collection is shared in the portal's
// Share dialog, where sharing again with the same person changes the share they
// hold and only its owner shares it; manage_asset ends a person's access to
// several assets by naming them, ends a collection's share by its id, and opens
// a collection for those who open its page.
//
// Wire forms: POST /api/v1/portal/collections/{id}/shares takes
// shared_with_email, shared_with_persona and permission as strings; GET of it
// answers an array, and DELETE /api/v1/portal/shares/{id} takes no body.
// manage_asset revoke_share takes share_id and recipient as strings and
// asset_ids as a JSON array of strings, get_collection takes collection_id as a
// string, as literal tools/call params.

// shared3187 is a collection of the owner's holding the assets named, and its
// name, which no other run uses.
func shared3187(t *testing.T, owner *client, label string, assets ...string) (id, name string) {
	t.Helper()
	name = "Acc 3187 " + label + " " + unique1579()
	items := make([]any, 0, len(assets))
	for _, a := range assets {
		items = append(items, map[string]any{"asset_id": a})
	}
	return collection1832(t, owner, name, []any{map[string]any{"title": "All", "items": items}}), name
}

// share3187 is the portal's Share dialog on a collection.
func (c *client) share3187(collection string, body map[string]any) map[string]any {
	c.t.Helper()
	status, out := c.rest(http.MethodPost, "/api/v1/portal/collections/"+collection+"/shares", jsonBody(c.t, body))
	if !succeeded(status) {
		c.t.Fatalf("sharing with %v in the portal: %d %v", body, status, out)
	}
	return out
}

// with3187 is an action's arguments, the last of two that name one winning.
func with3187(action string, args ...map[string]any) map[string]any {
	out := map[string]any{"action": action}
	for _, a := range args {
		for k, v := range a {
			out[k] = v
		}
	}
	return out
}

// rows3187 is a list an answer carries, which is [] and never null.
func rows3187(t *testing.T, out map[string]any, key string) []map[string]any {
	t.Helper()
	list, ok := out[key].([]any)
	if !ok {
		t.Fatalf("%s is %v, not a list: %v", key, out[key], out)
	}
	rows := make([]map[string]any, 0, len(list))
	for _, r := range list {
		row, _ := r.(map[string]any)
		rows = append(rows, row)
	}
	return rows
}

// held3187 is the live shares of a collection with one person, as the Share
// dialog lists them.
func held3187(t *testing.T, owner *client, collection, email string) []map[string]any {
	t.Helper()
	status, _, raw := issue1983Get(t, "/api/v1/portal/collections/"+collection+"/shares", owner.apiKey)
	var all []map[string]any
	if err := json.Unmarshal(raw, &all); err != nil || status != http.StatusOK {
		t.Fatalf("listing the collection's shares: %d %v %s", status, err, raw)
	}
	held := []map[string]any{}
	for _, s := range all {
		if s["shared_with_email"] == email && s["revoked"] != true {
			held = append(held, s)
		}
	}
	return held
}

// opens3187 reports whether c opens an item on its portal page.
func opens3187(c *client, kind, id string) bool {
	c.t.Helper()
	status, _ := c.rest(http.MethodGet, "/api/v1/portal/"+kind+"/"+id, http.NoBody)
	return status == http.StatusOK
}

// Criterion 1: an owner who is no administrator shares a collection with two
// people as viewers. Both open it and the assets in it, each is told once, and
// the dialog lists both.
func TestIssue3187_ACollectionIsSharedWithTwoPeople(t *testing.T) {
	admin := connect(t)
	owner := newKeyed2907(t, admin, newPersona2290(t, admin, "3187", nil), "3187").c // its own notice allowance
	peer, viewer := connectAs(t, devPeerAPIKey), connectAs(t, viewerKey2947)
	asset, _ := saveReport(t, owner, "3187")
	id, name := shared3187(t, owner, "two", asset)
	if opens3187(peer, "collections", id) || opens3187(viewer, "assets", asset) {
		t.Fatal("they open it before anyone shared it")
	}
	for email, c := range map[string]*client{devPeerEmailAddr: peer, viewerEmail2947: viewer} {
		owner.share3187(id, map[string]any{"shared_with_email": email, "permission": "viewer"})
		if !opens3187(c, "collections", id) || !opens3187(c, "assets", asset) {
			t.Errorf("%s cannot open the collection or the asset in it", email)
		}
		if held := held3187(t, owner, id, email); len(held) != 1 || held[0]["permission"] != "viewer" {
			t.Errorf("the dialog lists %s as %v", email, held)
		}
		issue1904Await(t, "the notice to "+email, func() bool { return len(issue2876History(t, email, name)) > 0 })
		if told := issue2876History(t, email, name); len(told) != 1 {
			t.Errorf("%s was told %d times: %v", email, len(told), told)
		}
	}
}

// Criterion 2: sharing again with one of them as an editor leaves one share, an
// editor's.
func TestIssue3187_SharingACollectionAgainChangesTheShare(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, _ := shared3187(t, owner, "again")
	for i, step := range []struct{ permission, outcome string }{
		{"viewer", "created"}, {"editor", "changed"}, {"editor", "unchanged"}, {"viewer", "changed"},
	} {
		if out := owner.share3187(id, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": step.permission}); out["outcome"] != step.outcome {
			t.Errorf("step %d, sharing as %s: %v", i, step.permission, out)
		}
		if held := held3187(t, owner, id, devPeerEmailAddr); len(held) != 1 || held[0]["permission"] != step.permission {
			t.Fatalf("step %d: the collection has these shares with them: %v", i, held)
		}
		status, _ := peer.rest(http.MethodPut, "/api/v1/portal/collections/"+id, jsonBody(t, map[string]any{"description": "Edited " + unique1579()}))
		if succeeded(status) != (step.permission == "editor") {
			t.Errorf("step %d: changing it as %s answered %d", i, step.permission, status)
		}
	}
}

// Criterion 3: one call ends a person's access to three assets, and an asset the
// caller may not manage is listed skipped and left as it was. A link stays.
func TestIssue3187_OneCallEndsAPersonsAccessToThreeAssets(t *testing.T) {
	owner, peer, viewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connectAs(t, viewerKey2947)
	ids := make([]string, 3)
	for i := range ids {
		ids[i], _ = saveReport(t, owner, "3187r")
	}
	owner.call("manage_asset", with3187("share", map[string]any{"asset_ids": ids, "recipient": viewerEmail2947, "permission": "viewer"}))
	owner.call("manage_asset", with3187("share", map[string]any{"asset_id": ids[0], "access_mode": "public", "expires_in": "24h"}))
	// Two of the peer's: one the owner only views, one the owner cannot open.
	theirs, _ := saveReport(t, peer, "3187t")
	peer.share2947(theirs, devOwnerEmail, "viewer")
	peer.share2947(theirs, viewerEmail2947, "viewer")
	hidden, _ := saveReport(t, peer, "3187h")
	peer.share2947(hidden, viewerEmail2947, "viewer")

	out := owner.call("manage_asset", with3187("revoke_share", map[string]any{
		"asset_ids": []string{ids[0], ids[1], ids[2], theirs, hidden}, "recipient": viewerEmail2947,
	}))
	applied, skipped := rows3187(t, out, "applied"), rows3187(t, out, "skipped")
	if len(applied) != 3 || len(skipped) != 2 || out["revoked_from"] != viewerEmail2947 {
		t.Fatalf("revoking over five assets: %v", out)
	}
	for i, a := range applied {
		if a["asset_id"] != ids[i] || opens3187(viewer, "assets", ids[i]) {
			t.Errorf("their access to %s did not end: %v", ids[i], a)
		}
	}
	for i, id := range []string{theirs, hidden} {
		if skipped[i]["asset_id"] != id || skipped[i]["reason"] == "" || !opens3187(viewer, "assets", id) {
			t.Errorf("an asset the caller may not manage: %v", skipped[i])
		}
	}
	if skipped[1]["reason"] != "not found or no access" {
		t.Errorf("an asset the caller cannot open reads %v", skipped[1]["reason"])
	}
	links := 0
	for _, s := range assetShares(t, owner, ids[0]) {
		if s["access_mode"] == "public" && s["revoked"] != true {
			links++
		}
	}
	if links != 1 {
		t.Errorf("the asset's link did not stay: %d", links)
	}
}

// Criterion 4: revoking a person whose persona also has a share says they can
// still open it.
func TestIssue3187_TheirPersonaStillHasTheCollection(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	browserSignIn(t, baseURL(), emailKCAnalyst, passKCAnalyst) // the directory holds their personas from a sign-in
	id, _ := shared3187(t, owner, "persona")
	owner.share3187(id, map[string]any{"shared_with_email": emailKCAnalyst})
	owner.share3187(id, map[string]any{"shared_with_persona": personaAnalyst2604})
	held := held3187(t, owner, id, emailKCAnalyst)
	if len(held) != 1 {
		t.Fatalf("their share: %v", held)
	}
	out := owner.call("manage_asset", with3187("revoke_share", map[string]any{"share_id": held[0]["id"]}))
	if want := "the " + personaAnalyst2604 + " group has access"; out["collection_id"] != id || !strings.Contains(asString(out["message"]), want) {
		t.Errorf("their persona has a share, and the answer does not say so: %v", out)
	}
	if held := held3187(t, owner, id, emailKCAnalyst); len(held) != 0 {
		t.Errorf("their own share stands: %v", held)
	}
}

// Criterion 6: an editor of a collection may not share it, list its shares or
// end one, in the portal or here. To somebody with no share of it, it reads as
// one that does not exist.
func TestIssue3187_AnEditorOfACollectionMayNotShareIt(t *testing.T) {
	owner, editor, other := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connectAs(t, devIngestAPIKey)
	id, name := shared3187(t, owner, "editor")
	owner.share3187(id, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": "editor"})
	held := held3187(t, owner, id, devPeerEmailAddr)
	if len(held) != 1 {
		t.Fatalf("the editor's share: %v", held)
	}
	shares, share := "/api/v1/portal/collections/"+id+"/shares", "/api/v1/portal/shares/"+asString(held[0]["id"])
	for what, status := range map[string]int{
		"share": statusOf3187(editor, http.MethodPost, shares, map[string]any{"shared_with_email": "marcus.johnson@example.com"}),
		"list":  statusOf3187(editor, http.MethodGet, shares, nil),
		"end":   statusOf3187(editor, http.MethodDelete, share, nil),
	} {
		if status != http.StatusForbidden {
			t.Errorf("the portal answered the editor's %s %d", what, status)
		}
	}
	byID := with3187("revoke_share", map[string]any{"share_id": held[0]["id"]})
	refused2539(t, editor, "manage_asset", byID)
	if text := refused2539(t, other, "manage_asset", byID); strings.Contains(text, name) {
		t.Errorf("a refusal names a collection they cannot open: %s", text)
	}
	if now := held3187(t, owner, id, devPeerEmailAddr); len(now) != 1 {
		t.Errorf("the editor's share after the refusals: %v", now)
	}
}

// statusOf3187 is how the portal answers one request.
func statusOf3187(c *client, method, path string, body map[string]any) int {
	c.t.Helper()
	var sent io.Reader = http.NoBody
	if body != nil {
		sent = jsonBody(c.t, body)
	}
	status, _ := c.rest(method, path, sent)
	return status
}

// A collection opens through the tool for those who open its page: its owner
// and who it is shared with. To anyone else it reads as one that is not there.
func TestIssue3187_GetCollectionOpensForWhoItIsSharedWith(t *testing.T) {
	owner, reader := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, name := shared3187(t, owner, "get")
	get := map[string]any{"action": "get_collection", "collection_id": id}
	if got := owner.call("manage_asset", get); got["name"] != name {
		t.Errorf("the owner reads %v", got["name"])
	}
	// One refusal of a session also says how to report one; the rest is the answer.
	refusal := func(args map[string]any) string {
		text, _, _ := strings.Cut(refused2539(t, reader, "manage_asset", args), " If the platform cannot do")
		return text
	}
	missing := refusal(map[string]any{"action": "get_collection", "collection_id": "no-such-collection"})
	if got := refusal(get); got != missing || strings.Contains(got, name) {
		t.Errorf("a collection they cannot open reads %q, and one that is not there %q", got, missing)
	}
	owner.share3187(id, map[string]any{"shared_with_email": devPeerEmailAddr})
	if got := reader.call("manage_asset", get); got["name"] != name {
		t.Errorf("a person it is shared with reads %v", got["name"])
	}
}
