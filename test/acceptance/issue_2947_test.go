//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2947: sharing with someone who already has a share changes
// it, and removing one says what access remains.
//
// Wire forms: manage_asset share takes asset_id, recipient, persona and
// permission as JSON strings, asset_ids as a JSON array of strings, and
// revoke_share share_id as a string; POST /api/v1/portal/assets/{id}/shares
// takes shared_with_email, shared_with_persona and permission as strings.

// The person added in these criteria, and their key.
const viewerEmail2947, viewerKey2947 = "rachel.thompson@example.com", "acme-analyst-key"

func (c *client) share2947(assetID, email, permission string) map[string]any {
	c.t.Helper()
	args := map[string]any{"action": "share", "asset_id": assetID, "recipient": email}
	if permission != "" {
		args["permission"] = permission
	}
	return c.call("manage_asset", args)
}

// with2947 is the live shares of an asset with one person.
func with2947(t *testing.T, owner *client, assetID, email string) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, s := range assetShares(t, owner, assetID) {
		if s["shared_with_email"] == email && s["revoked"] != true {
			out = append(out, s)
		}
	}
	return out
}

// mayEdit2947 reports whether c changes the asset, as an editor does on its
// portal page.
func mayEdit2947(c *client, assetID string) bool {
	c.t.Helper()
	status, _ := c.rest(http.MethodPut, "/api/v1/portal/assets/"+assetID, jsonBody(c.t, map[string]any{"description": "edited " + unique1579()}))
	return succeeded(status)
}

func TestIssue2947_SharingAgainChangesTheShare(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id, _ := saveReport(t, owner, "2947")
	for i, step := range []struct{ permission, outcome, holds string }{
		{"viewer", "created", "viewer"},
		{"viewer", "unchanged", "viewer"},
		{"editor", "changed", "editor"},
		{"", "unchanged", "editor"}, // a permission nobody asked for lowers nothing
		{"viewer", "changed", "viewer"},
	} {
		out := owner.share2947(id, devPeerEmailAddr, step.permission)
		if out["outcome"] != step.outcome || out["permission"] != step.holds {
			t.Errorf("step %d, sharing as %q: %v", i, step.permission, out)
		}
		held := with2947(t, owner, id, devPeerEmailAddr)
		if len(held) != 1 || held[0]["permission"] != step.holds {
			t.Fatalf("step %d: the asset has %d shares with them: %v", i, len(held), held)
		}
		if got := mayEdit2947(peer, id); got != (step.holds == "editor") {
			t.Errorf("step %d: may they edit? %v", i, got)
		}
	}
	// The portal follows the same rule.
	browserSignIn(t, baseURL(), emailKCAnalyst, passKCAnalyst) // an editor has an account
	for i, permission := range []string{"viewer", "editor"} {
		status, out := owner.rest(http.MethodPost, "/api/v1/portal/assets/"+id+"/shares", jsonBody(t, map[string]any{"shared_with_email": emailKCAnalyst, "permission": permission}))
		want := []string{"created", "changed"}[i]
		if !succeeded(status) || out["outcome"] != want || len(with2947(t, owner, id, emailKCAnalyst)) != 1 {
			t.Errorf("the portal's share as %s: %d %v", permission, status, out)
		}
	}
	// Bulk too.
	other, _ := saveReport(t, owner, "2947b")
	owner.call("manage_asset", map[string]any{"action": "share", "asset_ids": []any{id, other}, "recipient": devPeerEmailAddr, "permission": "viewer"})
	for _, a := range []string{id, other} {
		if held := with2947(t, owner, a, devPeerEmailAddr); len(held) != 1 || held[0]["permission"] != "viewer" {
			t.Errorf("after a bulk share %s has %v", a, held)
		}
	}
}

func TestIssue2947_TheSameShareAgainNotifiesNobody(t *testing.T) {
	// An owner of its own: one person's changes send 30 notices at once and
	// then 6 a minute, and other criteria use up the shared owner's.
	admin := connect(t)
	owner := newPerson2906(t, admin, newPersona2290(t, admin, "2947", nil), "2947own").mcp
	id, marker := saveReport(t, owner, "2947n")
	owner.share2947(id, devPeerEmailAddr, "viewer")
	issue1904Await(t, "the first share's notice", func() bool { return len(issue2876History(t, devPeerEmailAddr, marker)) > 0 })
	n := len(issue2876History(t, devPeerEmailAddr, marker))
	owner.share2947(id, devPeerEmailAddr, "viewer")
	time.Sleep(time.Second) // a notice is queued before the call answers; this is margin
	if now := len(issue2876History(t, devPeerEmailAddr, marker)); now != n {
		t.Errorf("an identical share queued %d more notices", now-n)
	}
}

// duplicate2947 writes a second share of the asset with email, as a deployment
// holds from before sharing again changed the first.
func duplicate2947(t *testing.T, assetID, email, permission string) (id string) {
	t.Helper()
	id = "acc2947" + unique1579()
	issue1904Exec(t, devDB(t), `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission, access_mode)
		VALUES ($1, $2, $3, $4, $5, $6, 'restricted')`, id, assetID, "tok-"+id, devOwnerEmail, email, permission)
	return id
}

func TestIssue2947_RemovingAShareSaysWhatRemains(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	id, _ := saveReport(t, owner, "2947r")
	revoke := func(share string) map[string]any {
		t.Helper()
		return owner.call("manage_asset", map[string]any{"action": "revoke_share", "share_id": share})
	}
	owner.share2947(id, devPeerEmailAddr, "editor")
	dup := duplicate2947(t, id, devPeerEmailAddr, "editor")
	// A lowered permission takes effect on every duplicate.
	owner.share2947(id, devPeerEmailAddr, "viewer")
	if mayEdit2947(connectAs(t, devPeerAPIKey), id) {
		t.Errorf("lowered, they still edit through the duplicate")
	}
	out := revoke(dup)
	if !strings.Contains(asString(out["message"]), "They still have access") || !strings.Contains(asJSON(out["still_opens"]), "it is also shared with them separately") {
		t.Errorf("removing one of two: %v", out)
	}
	if status, _ := portalAsset2502(t, connectAs(t, devPeerAPIKey), id); status != http.StatusOK {
		t.Errorf("it said they can open it, and they cannot: %d", status)
	}

	// A collection they can open holds it too.
	name := "Acc 2947 " + unique1579()
	coll := collection1832(t, owner, name, []any{map[string]any{"title": "All", "items": []any{map[string]any{"asset_id": id}}}})
	if status, got := owner.rest(http.MethodPost, "/api/v1/portal/collections/"+coll+"/shares", jsonBody(t, map[string]any{"shared_with_email": devPeerEmailAddr, "permission": "viewer"})); !succeeded(status) {
		t.Fatalf("sharing the collection: %d %v", status, got)
	}
	last := with2947(t, owner, id, devPeerEmailAddr)
	out = revoke(fmt.Sprint(last[0]["id"]))
	if !strings.Contains(asJSON(out["still_opens"]), name) {
		t.Errorf("the owner of the collection is not told which: %v", out)
	}
	owner.call("manage_asset", map[string]any{"action": "delete_collection", "collection_id": coll})

	owner.share2947(id, devPeerEmailAddr, "viewer")
	last = with2947(t, owner, id, devPeerEmailAddr)
	out = revoke(fmt.Sprint(last[0]["id"]))
	if !strings.Contains(asString(out["message"]), "no longer have access") || asJSON(out["still_opens"]) != "[]" {
		t.Errorf("removing the last one: %v", out)
	}
	if status, _ := portalAsset2502(t, connectAs(t, devPeerAPIKey), id); status == http.StatusOK {
		t.Errorf("it said they cannot open it, and they can")
	}
}

func TestIssue2947_TheirGroupStillHasIt(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	browserSignIn(t, baseURL(), emailKCAnalyst, passKCAnalyst)
	id, _ := saveReport(t, owner, "2947g")
	if status, got := owner.rest(http.MethodPost, "/api/v1/portal/assets/"+id+"/shares", jsonBody(t, map[string]any{"shared_with_persona": personaAnalyst2604, "permission": "viewer"})); !succeeded(status) {
		t.Fatalf("sharing with %s: %d %v", personaAnalyst2604, status, got)
	}
	for email, want := range map[string]string{
		emailKCAnalyst: "They still have access: the " + personaAnalyst2604 + " group has access.",
		// Somebody who never signed in, whose groups the directory does not hold.
		"acc-2947-" + strings.ToLower(unique1579()) + "@example.com": "could not be checked",
	} {
		owner.share2947(id, email, "viewer")
		held := with2947(t, owner, id, email)
		out := owner.call("manage_asset", map[string]any{"action": "revoke_share", "share_id": held[0]["id"]})
		if !strings.Contains(asString(out["message"]), want) {
			t.Errorf("removing %s while a group has it: %v", email, out)
		}
	}
}
