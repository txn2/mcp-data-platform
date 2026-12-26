//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3512: the Knowledge review section says how many suggestions wait.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3512_TheSuggestionsThatWait(t *testing.T) {
	c := connect(t)
	view := section3502(c, "knowledge-review")
	facts := asMap(view["facts"])
	for _, key := range []string{"waiting", "first"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/knowledge-review")
}
