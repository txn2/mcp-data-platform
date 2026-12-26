//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3520: all files of an archive together cannot be allowed less than
// its largest file.
//
// Wire forms: PUT /api/v1/admin/settings/resources takes a JSON object of numbers.

func TestIssue3520_TheLimitsAgreeWithEachOther(t *testing.T) {
	c := connect(t)
	status, out := c.rest(http.MethodPut, "/api/v1/admin/settings/resources", jsonBody(t, map[string]any{
		"extract_max_member_bytes": 2 << 20, "extract_max_total_bytes": 1 << 20,
	}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "at least as large as the largest file") {
		t.Errorf("limits that contradict each other: %d %v", status, out)
	}
	if asMap(section3502(c, "resources")["usual"]) == nil {
		t.Error("the section does not say its usual values")
	}
}
