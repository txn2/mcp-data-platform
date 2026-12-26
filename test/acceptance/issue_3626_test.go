//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Issue #3626: an administrator opens every asset, at every address of it, and
// everybody else is refused at each of them unless it is shared with them.
//
// Wire forms: addresses only; the asset is saved with save_asset, whose
// parameters used here are strings.

// addresses3626 are the addresses that read an asset.
var addresses3626 = []string{"", "/content", "/thumbnail", "/versions", "/versions/1/content", "/provenance", "/content-url"}

// TestIssue3626_AnAdministratorOpensEveryAsset: at each address the
// administrator is answered as the owner is, and the peer is refused.
func TestIssue3626_AnAdministratorOpensEveryAsset(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	id := saveAsset1787(t, owner, "text/csv", "store,units\nNorth,3\n")
	for _, address := range addresses3626 {
		path := "/api/v1/portal/assets/" + id + address
		theirs, _ := owner.rest(http.MethodGet, path, http.NoBody)
		if address != "/thumbnail" && theirs != http.StatusOK {
			t.Fatalf("the owner's %s: %d", path, theirs)
		}
		// A picture that is not drawn yet is 404 for whoever may ask for it.
		if got, out := admin.rest(http.MethodGet, path, http.NoBody); got != theirs && got != http.StatusOK {
			t.Errorf("the administrator's %s: %d %v, the owner's %d", path, got, out, theirs)
		}
		if got, out := peer.rest(http.MethodGet, path, http.NoBody); got != http.StatusForbidden {
			t.Errorf("the peer's %s: %d %v, want 403", path, got, out)
		}
	}
	_, asset := admin.rest(http.MethodGet, "/api/v1/portal/assets/"+id, http.NoBody)
	if asset["is_owner"] != false || asset["share_permission"] != nil {
		t.Errorf("the administrator is told is_owner %v, share_permission %v", asset["is_owner"], asset["share_permission"])
	}
	if status, _ := peer.rest(http.MethodPut, "/api/v1/portal/assets/"+id, jsonBody(t, map[string]any{"name": "Mine"})); succeeded(status) {
		t.Error("the peer renamed the asset")
	}
}

// TestIssue3626_SharedWithMeDoesNotChange: the asset an administrator opened is
// not in their "Shared with me".
func TestIssue3626_SharedWithMeDoesNotChange(t *testing.T) {
	admin, owner := connect(t), connectAs(t, devOwnerAPIKey)
	id := saveAsset1787(t, owner, "text/csv", "store,units\nNorth,3\n")
	admin.got("/api/v1/portal/assets/" + id)
	status, out := admin.rest(http.MethodGet, "/api/v1/portal/shared-with-me?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("shared with me: %d %v", status, out)
	}
	if strings.Contains(asJSON(out), id) {
		t.Error("the asset is in Shared with me of an administrator it is not shared with")
	}
}

// TestIssue3626_AListSaysWhichSourceOpens: a table made from the owner's file is
// a row of everybody's list. It says that the source opens for the owner and
// the administrator, and that it does not for the peer.
func TestIssue3626_AListSaysWhichSourceOpens(t *testing.T) {
	admin, owner, peer := connect(t), connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	stamp := unique1579()
	register2131(t, owner, file2131(t, owner, stamp, "3626"), "acc3626_"+stamp)
	for who, tc := range map[string]struct {
		c    *client
		want bool
	}{"the owner": {owner, true}, "the administrator": {admin, true}, "the peer": {peer, false}} {
		out := tc.c.got("/api/v1/tables/list?q=acc3626_" + stamp)
		items := listOf(out, "items")
		if len(items) != 1 {
			t.Errorf("%s is given %d tables: %v", who, len(items), out)
			continue
		}
		if got := under(items[0], "source", "may_open"); got != tc.want {
			t.Errorf("%s: may_open is %v, want %v", who, got, tc.want)
		}
	}
}
