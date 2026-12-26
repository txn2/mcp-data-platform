//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3627: Trash opens with items that have no record of who deleted them.
//
// Wire forms: GET /api/v1/portal/trash/list takes its filters and sort as query
// strings; nothing takes a second JSON form.
//
// What the page shows for such an item ("Unknown") is asserted by
// ui/src/api/list.test.tsx and ui/src/pages/assets/tidy.test.tsx.

// TestIssue3627_TrashListsAnItemWithoutWhoDeletedIt: an item deleted before
// that was recorded is in the list, in every order, without a deleted_by.
func TestIssue3627_TrashListsAnItemWithoutWhoDeletedIt(t *testing.T) {
	c, db := connectAs(t, devOwnerAPIKey), issue1904DB(t)
	name := nonce("acc3627-")
	id := save2507(t, c, name)
	c.call("manage_asset", map[string]any{"action": "delete", "asset_id": id})
	issue1904Exec(t, db, `UPDATE portal_assets SET deleted_by = '' WHERE id = $1`, id)
	for _, order := range []string{"", "&sort=deleted_by", "&sort=-deleted_by", "&sort=owner", "&sort=-deleted"} {
		it := named(rows(t, c.got("/api/v1/portal/trash/list?q="+name+order), "items"), "id", id)
		if it == nil {
			t.Fatalf("sorted by %q the item is not in Trash", order)
		}
		if by, there := it["deleted_by"]; there {
			t.Errorf("deleted_by is %v, want it left out", by)
		}
	}
	if status, out := c.rest(http.MethodPost, "/api/v1/portal/trash/asset/"+id+"/restore", http.NoBody); status != http.StatusOK {
		t.Errorf("restoring it: %d %v", status, out)
	}
}
