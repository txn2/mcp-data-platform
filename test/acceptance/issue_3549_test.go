//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3549: deleting an asset or a collection puts it in Trash for
// the platform's own number of days, which is what the delete question says;
// deleting it from Trash cannot be undone. The words of the three questions
// are the vitest cases of ui/src/components/DeleteToTrashDialog.test.tsx; this
// criterion holds the platform to them.
//
// Wire forms: DELETE /api/v1/portal/{assets,collections}/{id}, POST
// /api/v1/portal/trash/{kind}/{id}/restore and DELETE
// /api/v1/portal/trash/{kind}/{id} take no body; GET /api/v1/portal/trash
// takes limit in the query.

func TestIssue3549_ADeletedItemIsInTrashForTheDaysSaidAndComesBack(t *testing.T) {
	c := connect(t)
	asset, _ := saveReport(t, c, "3549")
	collection := collection1832(t, c, "Acc 3549 "+unique1579(), nil)
	for kind, item := range map[string]struct{ page, id string }{
		"asset":      {"/api/v1/portal/assets/" + asset, asset},
		"collection": {"/api/v1/portal/collections/" + collection, collection},
	} {
		remove := func() {
			t.Helper()
			if status, out := c.rest(http.MethodDelete, item.page, http.NoBody); !succeeded(status) {
				t.Fatalf("deleting the %s: %d %v", kind, status, out)
			}
			if days, held := inTrash3549(t, c, item.id); !held || days < 1 {
				t.Fatalf("the deleted %s: in Trash %v, kept for %v days", kind, held, days)
			}
		}
		opens := func() bool {
			status, _ := c.rest(http.MethodGet, item.page, http.NoBody)
			return status == http.StatusOK
		}
		trash := "/api/v1/portal/trash/" + kind + "/" + item.id
		remove()
		if opens() {
			t.Errorf("the deleted %s still opens", kind)
		}
		if status, out := c.rest(http.MethodPost, trash+"/restore", http.NoBody); !succeeded(status) || !opens() {
			t.Errorf("restoring the %s: %d %v, opens %v", kind, status, out, opens())
		}
		remove()
		if status, out := c.rest(http.MethodDelete, trash, http.NoBody); !succeeded(status) {
			t.Errorf("deleting the %s from Trash: %d %v", kind, status, out)
		}
		if status, _ := c.rest(http.MethodPost, trash+"/restore", http.NoBody); status != http.StatusNotFound {
			t.Errorf("a %s deleted from Trash was restored: %d", kind, status)
		}
	}
}

// inTrash3549 is whether the item is in the caller's Trash, and the days Trash says it keeps items.
func inTrash3549(t *testing.T, c *client, id string) (days float64, held bool) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/trash?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading Trash: %d %v", status, out)
	}
	for _, item := range listOf(out, "items") {
		held = held || item["id"] == id
	}
	return number(t, out, "retention_days"), held
}
