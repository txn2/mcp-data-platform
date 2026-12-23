//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3545: a list that cannot be loaded says so and offers Retry,
// on Resources, Trash, Assets and the other lists checked with them. What each
// page shows is the vitest cases of ui/src/pages/listLoadFailed.test.tsx and
// ui/src/pages/settings/settingsLoadFailed.test.tsx, which fail each page's
// read. This criterion holds the three routes to what the pages tell the two
// apart by: a loaded list is a list, never null, and a refused read is an
// error with no list in it.
//
// Wire forms: GET /api/v1/resources takes scope and limit in the query; GET
// /api/v1/portal/trash and GET /api/v1/portal/assets take limit in the query.

func TestIssue3545_ALoadedListIsAListAndAFailedReadIsNot(t *testing.T) {
	c := connect(t)
	for path, key := range map[string]string{
		"/api/v1/resources?scope=global&limit=1": "resources",
		"/api/v1/portal/trash?limit=1":           "items",
		"/api/v1/portal/assets?limit=1":          "data",
	} {
		status, out := c.rest(http.MethodGet, path, http.NoBody)
		if _, isList := out[key].([]any); status != http.StatusOK || !isList {
			t.Errorf("GET %s: %d with %s = %v, want a list", path, status, key, out[key])
		}
		status, out = rest2559(t, "acc-3545-not-a-key", http.MethodGet, path, nil)
		if succeeded(status) {
			t.Errorf("GET %s with no identity answered %d", path, status)
		}
		if _, listed := out[key]; listed {
			t.Errorf("GET %s refused, and still answered a list: %v", path, out)
		}
	}
}
