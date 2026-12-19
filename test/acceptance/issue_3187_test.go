//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3187: manage_asset shares, lists and ends the shares of a
// collection as it does an asset's, shares with several people in one call, and
// ends a person's or a persona's access by naming them. Sharing a collection
// again with the same person changes the share they hold, from the tool and from
// the portal's Share dialog.
//
// Wire forms: manage_asset share, list_shares and revoke_share take
// collection_id, asset_id, recipient, persona, permission and share_id as JSON
// strings, and recipients and asset_ids as JSON arrays of strings, recipients
// also as an empty array and an array holding an empty string; POST
// /api/v1/portal/collections/{id}/shares takes shared_with_email and permission
// as strings.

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

// share3187 is manage_asset share on a collection.
func (c *client) share3187(collection string, args map[string]any) map[string]any {
	c.t.Helper()
	return c.call("manage_asset", with3187("share", map[string]any{"collection_id": collection}, args))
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

// held3187 is the live shares of a collection with one person, as list_shares
// answers them.
func held3187(t *testing.T, owner *client, collection, email string) []map[string]any {
	t.Helper()
	held := []map[string]any{}
	for _, s := range rows3187(t, owner.call("manage_asset", with3187("list_shares", map[string]any{"collection_id": collection})), "shares") {
		if s["shared_with"] == email {
			held = append(held, s)
		}
	}
	return held
}

// account3187 puts an API key's person in the directory, where signing in puts a
// person who does: an editor has an account.
func account3187(t *testing.T, email string) {
	t.Helper()
	if status, out := connect(t).rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{"email": email, "first_name": "Asset", "last_name": "Peer"})); !succeeded(status) && status != http.StatusConflict {
		t.Fatalf("adding %s to the directory: %d %v", email, status, out)
	}
	t.Cleanup(func() { _, _ = devDB(t).Exec(`DELETE FROM users WHERE email = $1`, email) })
}

// opens3187 reports whether c opens an item on its portal page.
func opens3187(c *client, kind, id string) bool {
	c.t.Helper()
	status, _ := c.rest(http.MethodGet, "/api/v1/portal/"+kind+"/"+id, http.NoBody)
	return status == http.StatusOK
}

// Criterion 1: an owner who is no administrator shares a collection with two
// people as viewers in one call. Both open it and the assets in it, each is told
// once, and list_shares shows both.
func TestIssue3187_OneCallSharesACollectionWithTwoPeople(t *testing.T) {
	owner, peer, viewer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connectAs(t, viewerKey2947)
	asset, _ := saveReport(t, owner, "3187")
	id, name := shared3187(t, owner, "two", asset)
	if opens3187(peer, "collections", id) || opens3187(viewer, "assets", asset) {
		t.Fatal("they open it before anyone shared it")
	}
	out := owner.share3187(id, map[string]any{"recipients": []string{devPeerEmailAddr, viewerEmail2947}, "permission": "viewer"})
	if shared := rows3187(t, out, "shared"); len(shared) != 2 || len(rows3187(t, out, "skipped")) != 0 || out["collection_id"] != id {
		t.Fatalf("sharing with two people: %v", out)
	}
	for email, c := range map[string]*client{devPeerEmailAddr: peer, viewerEmail2947: viewer} {
		if !opens3187(c, "collections", id) || !opens3187(c, "assets", asset) {
			t.Errorf("%s cannot open the collection or the asset in it", email)
		}
		if held := held3187(t, owner, id, email); len(held) != 1 || held[0]["permission"] != "viewer" {
			t.Errorf("list_shares shows %s as %v", email, held)
		}
		issue1904Await(t, "the notice to "+email, func() bool { return len(issue2876History(t, email, name)) > 0 })
		if told := issue2876History(t, email, name); len(told) != 1 {
			t.Errorf("%s was told %d times: %v", email, len(told), told)
		}
	}
}

// Criterion 2: sharing again with one of them as an editor leaves one share, an
// editor's, from the tool and from the portal's Share dialog.
func TestIssue3187_SharingACollectionAgainChangesTheShare(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, _ := shared3187(t, owner, "again")
	account3187(t, devPeerEmailAddr)
	dialog := func(permission string) map[string]any {
		t.Helper()
		status, out := owner.rest(http.MethodPost, "/api/v1/portal/collections/"+id+"/shares",
			jsonBody(t, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": permission}))
		if !succeeded(status) {
			t.Fatalf("the portal's share as %s: %d %v", permission, status, out)
		}
		return out
	}
	tool := func(permission string) map[string]any {
		t.Helper()
		return owner.share3187(id, map[string]any{"recipient": devPeerEmailAddr, "permission": permission})
	}
	for i, step := range []struct {
		share               func(string) map[string]any
		permission, outcome string
	}{
		{tool, "viewer", "created"},
		{tool, "editor", "changed"},
		{tool, "editor", "unchanged"},
		{dialog, "viewer", "changed"},
		{dialog, "editor", "changed"},
		{dialog, "editor", "unchanged"},
	} {
		if out := step.share(step.permission); out["outcome"] != step.outcome {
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
	peer.call("manage_asset", with3187("share", map[string]any{"asset_id": theirs, "recipients": []string{devOwnerEmail, viewerEmail2947}, "permission": "viewer"}))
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
// still open it, and revoking the persona ends that.
func TestIssue3187_TheirPersonaStillHasTheCollection(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	browserSignIn(t, baseURL(), emailKCAnalyst, passKCAnalyst) // the directory holds their personas from a sign-in
	id, _ := shared3187(t, owner, "persona")
	owner.share3187(id, map[string]any{"recipient": emailKCAnalyst})
	owner.share3187(id, map[string]any{"persona": personaAnalyst2604})

	out := owner.call("manage_asset", with3187("revoke_share", map[string]any{"collection_id": id, "recipient": emailKCAnalyst}))
	if want := "They can still open it: the " + personaAnalyst2604 + " group has access."; !strings.Contains(asString(out["message"]), want) {
		t.Errorf("their persona has a share, and the answer does not say so: %v", out)
	}
	applied := rows3187(t, out, "applied")
	if len(applied) != 1 || applied[0]["collection_id"] != id || len(rows3187(t, applied[0], "still_opens")) != 1 {
		t.Errorf("what ended, and what is left: %v", applied)
	}
	if held := held3187(t, owner, id, emailKCAnalyst); len(held) != 0 {
		t.Errorf("their own share stands: %v", held)
	}
	out = owner.call("manage_asset", with3187("revoke_share", map[string]any{"collection_id": id, "persona": personaAnalyst2604}))
	if out["persona"] != personaAnalyst2604 || len(rows3187(t, owner.call("manage_asset", with3187("list_shares", map[string]any{"collection_id": id})), "shares")) != 0 {
		t.Errorf("revoking the persona: %v", out)
	}
}

// Criterion 5: a name among the recipients that matches nobody, and one that
// matches two people, are reported, the second with the candidates, and the
// others are shared with. The same names end nothing.
func TestIssue3187_AnUnknownNameStopsNobodyElse(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	shared := "Quorin" + unique1579()
	people := []string{strings.ToLower(shared) + ".vale@example.org", strings.ToLower(shared) + ".west@example.org"}
	for i, last := range []string{"Vale", "West"} {
		if status, out := admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{
			"email": people[i], "first_name": shared, "last_name": last,
		})); !succeeded(status) {
			t.Fatalf("adding %s to the directory: %d %v", people[i], status, out)
		}
		t.Cleanup(func() { _, _ = devDB(t).Exec(`DELETE FROM users WHERE email = $1`, people[i]) })
	}
	id, _ := shared3187(t, owner, "names")
	nobody := "Zzyxwold " + shared + "x"
	out := owner.share3187(id, map[string]any{"recipients": []string{nobody, devPeerEmailAddr, shared, shared + " West", ""}})
	ok, skipped := rows3187(t, out, "shared"), rows3187(t, out, "skipped")
	if len(ok) != 2 || len(skipped) != 3 {
		t.Fatalf("sharing with five names: %v", out)
	}
	if len(held3187(t, owner, id, devPeerEmailAddr)) != 1 || len(held3187(t, owner, id, people[1])) != 1 || len(held3187(t, owner, id, people[0])) != 0 {
		t.Errorf("who was shared with: %v", ok)
	}
	if skipped[0]["recipient"] != nobody || !strings.Contains(asString(skipped[0]["reason"]), "nobody in the directory matches") {
		t.Errorf("a name nobody has: %v", skipped[0])
	}
	for _, email := range people {
		if !strings.Contains(asString(skipped[1]["reason"]), email) {
			t.Errorf("a name two people have does not list %s: %v", email, skipped[1])
		}
	}
	for _, name := range []string{nobody, shared} {
		refused2539(t, owner, "manage_asset", with3187("revoke_share", map[string]any{"collection_id": id, "recipient": name}))
	}
	if len(held3187(t, owner, id, people[1])) != 1 {
		t.Error("a name that matches two people ended a share")
	}
	// An empty list is no link to everyone signed in.
	refused2539(t, owner, "manage_asset", with3187("share", map[string]any{"collection_id": id, "recipients": []string{}}))
	if n := len(rows3187(t, owner.call("manage_asset", with3187("list_shares", map[string]any{"collection_id": id})), "shares")); n != 2 {
		t.Errorf("the collection has %d shares, not the two made", n)
	}
}

// Criterion 6: an editor of a collection may not share it in the portal, and is
// refused here, as is a viewer. To somebody with no share of it, it reads as one
// that does not exist.
func TestIssue3187_AnEditorOfACollectionMayNotShareIt(t *testing.T) {
	owner, editor, other := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey), connectAs(t, devIngestAPIKey)
	id, name := shared3187(t, owner, "editor")
	account3187(t, devPeerEmailAddr)
	owner.share3187(id, map[string]any{"recipient": devPeerEmailAddr, "permission": "editor"})
	const third = "marcus.johnson@example.com"
	if status, _ := editor.rest(http.MethodPost, "/api/v1/portal/collections/"+id+"/shares", jsonBody(t, map[string]any{"shared_with_email": third})); status != http.StatusForbidden {
		t.Errorf("the portal answered the editor %d", status)
	}
	held := held3187(t, owner, id, devPeerEmailAddr)
	if len(held) != 1 {
		t.Fatalf("the editor's share: %v", held)
	}
	for what, args := range map[string]map[string]any{
		"share":         with3187("share", map[string]any{"collection_id": id, "recipient": third}),
		"link":          with3187("share", map[string]any{"collection_id": id, "access_mode": "authenticated"}),
		"list":          with3187("list_shares", map[string]any{"collection_id": id}),
		"revoke":        with3187("revoke_share", map[string]any{"collection_id": id, "recipient": devPeerEmailAddr}),
		"revoke by id":  with3187("revoke_share", map[string]any{"share_id": held[0]["share_id"]}),
		"both, as well": with3187("share", map[string]any{"collection_id": id, "asset_id": "a1", "recipient": third}),
	} {
		refused2539(t, editor, "manage_asset", args)
		if text := refused2539(t, other, "manage_asset", args); strings.Contains(text, name) {
			t.Errorf("%s names a collection they cannot open: %s", what, text)
		}
	}
	// Nobody is shared with, and the several-people form refuses each.
	if res, text, err := editor.callRaw("manage_asset", with3187("share", map[string]any{"collection_id": id, "recipients": []string{third}})); err != nil || !res.IsError {
		t.Errorf("an editor sharing with several: %v %s", err, text)
	}
	missing := refused2539(t, other, "manage_asset", with3187("share", map[string]any{"collection_id": "no-such-collection", "recipient": third}))
	if got := refused2539(t, other, "manage_asset", with3187("share", map[string]any{"collection_id": id, "recipient": third})); got != missing || !strings.Contains(got, "not found or no access") {
		t.Errorf("a collection they cannot open reads %q, and one that is not there %q", got, missing)
	}
	if shares := rows3187(t, owner.call("manage_asset", with3187("list_shares", map[string]any{"collection_id": id})), "shares"); len(shares) != 1 {
		t.Errorf("the collection has %d shares, not the editor's alone", len(shares))
	}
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
	owner.share3187(id, map[string]any{"recipient": devPeerEmailAddr})
	if got := reader.call("manage_asset", get); got["name"] != name {
		t.Errorf("a person it is shared with reads %v", got["name"])
	}
}
