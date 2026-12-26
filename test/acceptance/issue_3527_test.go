//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3527: the Access requests section says how many requests wait.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3527_HowManyRequestsWait(t *testing.T) {
	if _, ok := facts3502(connect(t), "access-requests")["waiting"].(float64); !ok {
		t.Error("the section does not say how many requests wait")
	}
}
