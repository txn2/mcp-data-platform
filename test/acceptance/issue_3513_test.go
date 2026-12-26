//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3513: the Run failures section says which automations failed.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3513_TheAutomationsThatFailed(t *testing.T) {
	c := connect(t)
	view := section3502(c, "run-failures")
	facts := asMap(view["facts"])
	for _, key := range []string{"runs", "automations"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/run-failures")
}
