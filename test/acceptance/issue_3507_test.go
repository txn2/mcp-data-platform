//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3507: the Platform feedback section says how many reports came and
// what stopped them.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3507_TheFiguresOfTheSection(t *testing.T) {
	c := connect(t)
	view := section3502(c, "platform-feedback")
	facts := asMap(view["facts"])
	for _, key := range []string{"reports", "blocked", "ideas", "refused", "yesterday"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/platform-feedback")
}
