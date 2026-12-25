//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3508: the API changes section says which catalogs are checked.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3508_TheCatalogsThatAreChecked(t *testing.T) {
	c := connect(t)
	view := section3502(c, "api-changes")
	facts := asMap(view["facts"])
	for _, key := range []string{"total", "checked"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/api-changes")
}
