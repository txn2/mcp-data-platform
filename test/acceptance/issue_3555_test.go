//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"testing"
)

// Acceptance for #3555: Reconcile opened without admin rights says an
// administrator is needed and links to Scratch Tables. The page is the vitest
// case of ui/src/pages/scratch-tables/reconcile.test.tsx; this criterion holds
// the routes to the page being right: the reconcile is refused to a person who
// is no administrator, and the list the page links to is not.
//
// Wire forms: GET /api/v1/admin/tables/reconcile takes connection in the
// query; POST takes a JSON object of connection and repair.

func TestIssue3555_TheReconcileNeedsAnAdministrator(t *testing.T) {
	path := "/api/v1/admin/tables/reconcile"
	query := path + "?connection=" + url.QueryEscape(scratchResourceConnection)
	if status, out := connect(t).rest(http.MethodGet, query, http.NoBody); status != http.StatusOK {
		t.Fatalf("an administrator's reconcile: %d %v", status, out)
	}
	peer := connectAs(t, devPeerAPIKey)
	if status, out := peer.rest(http.MethodGet, query, http.NoBody); status != http.StatusForbidden {
		t.Errorf("the reconcile for a person who is no administrator: %d %v", status, out)
	}
	repair := map[string]any{"connection": scratchResourceConnection, "repair": []any{}}
	if status, out := peer.rest(http.MethodPost, path, jsonBody(t, repair)); status != http.StatusForbidden {
		t.Errorf("a repair by a person who is no administrator: %d %v", status, out)
	}
}
