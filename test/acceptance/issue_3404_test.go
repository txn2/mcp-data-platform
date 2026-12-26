//go:build integration

package acceptance

import (
	"testing"
)

// Issue #3404: the page of one endpoint.
//
// Wire forms: query strings. No
// parameter admits a second form.

// TestIssue3404_AnEndpointsNumbers beside those of the time before, one step
// for each hour or day.
func TestIssue3404_AnEndpointsNumbers(t *testing.T) {
	admin := connect(t)
	name := publicEndpoint(t, admin, "acc-3404")
	path := "/api/v1/admin/script-endpoints/" + name + "/numbers?tz=UTC&at="
	awaited(t, "the request is counted", func() bool {
		n, _ := under(admin.got(path+"24h"), "now", "requests").(float64)
		return n >= 1
	})
	out := admin.got(path + "7d")
	if days := len(rows(t, out, "steps")); days < 7 || days > 8 {
		t.Errorf("7 days have %d steps", days)
	}
	if under(out, "before", "requests") != float64(0) || out["version"] == nil {
		t.Errorf("the page reads %v", out)
	}
	onlyAdministrators(t, path+"24h")
}
