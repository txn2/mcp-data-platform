//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3515: the Webhooks section says what its levels are about now.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3515_TheLevelsNow(t *testing.T) {
	c := connect(t)
	if _, ok := facts3502(c, "webhooks")["over"].([]any); !ok {
		t.Errorf("the section does not say what is over a level: %v", section3502(c, "webhooks"))
	}
}
