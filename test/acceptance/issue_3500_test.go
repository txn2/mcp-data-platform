//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Issue #3500: an administrator sees how often the agents of each persona were
// asked to report, and how much they did.
//
// Wire forms: the routes take strings in the address. No parameter admits a
// second form.

func TestIssue3500_ReportsAreCountedForEachPersona(t *testing.T) {
	c := connect(t)
	const page = "/api/v1/admin/platform-feedback/asked/list"
	report3498(t, c)
	out := c.got(page + "?days=7&sort=-reports")
	first := rows(t, out, "items")[0]
	if n, _ := first["reports"].(float64); n < 1 || first["title"] == "" {
		t.Errorf("the report is not counted: %v", out)
	}
	if sums, _ := out["sums"].(map[string]any); sums["asked"] == nil {
		t.Errorf("no sums: %v", out)
	}
	if status, _ := c.rest(http.MethodGet, page+"?days=8", http.NoBody); status != http.StatusBadRequest {
		t.Errorf("8 days: %d", status)
	}
	onlyAdministrators(t, page)
}
