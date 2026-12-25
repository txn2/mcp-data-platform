//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3445: the Description is saved with what personas make of it in
// sight, and an earlier one is found.
//
// Wire forms: the routes take strings in the address and one JSON object. No
// parameter admits a second form.

func TestIssue3445_TheDescriptionIsSavedAndEarlierOnesAreListed(t *testing.T) {
	c := connect(t)
	const entry = "/api/v1/admin/config/entries/server.description"
	text := func() map[string]any { return c.got("/api/v1/admin/texts/description") }
	before := text()
	t.Cleanup(func() {
		if before["origin"] == "portal" {
			_, _ = c.based(http.MethodPut, entry, "", map[string]any{"value": before["value"]})
			return
		}
		_, _ = c.rest(http.MethodDelete, entry, http.NoBody)
	})
	version, _ := before["version"].(string)
	value := fmt.Sprintf("Sales of all stores, acc3445 %d.", time.Now().UnixNano())
	if status, out := c.based(http.MethodPut, entry, version, map[string]any{"value": value}); status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	now := text()
	if now["value"] != value || now["origin"] != "portal" || now["changed_by"] == nil || now["personas"] == nil {
		t.Errorf("the page reads %v", now)
	}
	if newest := rows(t, c.got("/api/v1/admin/texts/description/versions"), "items")[0]; newest["start"] != value || newest["id"] != now["version"] {
		t.Errorf("the newest text: %v", newest)
	}
	if status, _ := c.based(http.MethodPut, entry, version, map[string]any{"value": "x"}); status != http.StatusConflict {
		t.Errorf("saving over a newer text: %d", status)
	}
	onlyAdministrators(t, "/api/v1/admin/texts/description", "/api/v1/admin/texts/description/versions")
}
