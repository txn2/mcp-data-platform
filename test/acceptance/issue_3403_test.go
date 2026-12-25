//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3403: every endpoint, for administrators.
//
// Wire forms: query strings. No
// parameter admits a second form.

// TestIssue3403_AnEndpointIsListedWithItsRequests, and the automations that
// could answer requests come first when a new one is made.
func TestIssue3403_AnEndpointIsListedWithItsRequests(t *testing.T) {
	admin := connect(t)
	name := publicEndpoint(t, admin, "acc-3403")
	list := "/api/v1/admin/script-endpoints/list?at=24h&tz=UTC&q=" + name
	awaited(t, "the request is counted", func() bool {
		row := named(rows(t, admin.got(list), "items"), "name", name)
		n, _ := row["requests"].(float64)
		return n >= 1 && row["form"] == false && row["access"] == "public"
	})
	candidates := "/api/v1/admin/script-endpoints/automations?q=" + name
	if row := named(rows(t, admin.got(candidates), "items"), "name", name); row == nil || row["can_answer"] != true || row["endpoints"] != float64(1) {
		t.Errorf("the automation reads %v", row)
	}
	onlyAdministrators(t, list, candidates)
}
