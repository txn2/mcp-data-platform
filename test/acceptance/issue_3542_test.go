//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3542: Settings > Embed hosts opens once its list is empty.
// The form opening on an empty list is the vitest cases of
// ui/src/pages/settings/settingsLoadFailed.test.tsx; this criterion holds the
// route to answering an empty list as [], which the form opens on, and never
// as null.
//
// Wire forms: PUT /api/v1/admin/settings/embed-hosts takes a JSON object whose
// hosts is an array, sent empty and as null; GET takes no parameters.

func TestIssue3542_AnEmptyListIsStoredAndReadBackAsAList(t *testing.T) {
	const path = "/api/v1/admin/settings/embed-hosts"
	c := connect(t)
	status, before := c.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the embed hosts: %d %v", status, before)
	}
	t.Cleanup(func() {
		_, _ = c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"hosts": before["hosts"]}))
	})
	for form, hosts := range map[string]any{"[]": []string{}, "null": nil} {
		if status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"hosts": hosts})); status != http.StatusOK {
			t.Fatalf("saving hosts %s: %d %v", form, status, out)
		}
		// Each replica reads the list again within fifteen seconds.
		pollUntil(t, "the empty list after saving "+form, channelWait, func() (bool, string) {
			_, out := c.rest(http.MethodGet, path, http.NoBody)
			list, isList := out["hosts"].([]any)
			return isList && len(list) == 0, asJSON(out)
		})
	}
}
