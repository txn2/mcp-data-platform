//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3509: the Application databases section says the worst value of
// each level now and what is over one.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3509_TheLevelsNow(t *testing.T) {
	c := connect(t)
	view := section3502(c, "application-databases")
	facts := asMap(view["facts"])
	for _, key := range []string{"now", "over"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/application-databases")
}
