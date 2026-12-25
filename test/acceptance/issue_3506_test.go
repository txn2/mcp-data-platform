//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3506: the General feedback section says how many posts wait for an
// answer.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3506_TheFiguresOfTheSection(t *testing.T) {
	c := connect(t)
	view := section3502(c, "general-feedback")
	facts := asMap(view["facts"])
	for _, key := range []string{"posts", "unanswered"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/general-feedback")
}
