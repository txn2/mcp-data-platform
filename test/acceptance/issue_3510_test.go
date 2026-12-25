//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3510: the Approvals section says how many requests wait and since
// when.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3510_TheRequestsThatWait(t *testing.T) {
	c := connect(t)
	view := section3502(c, "approvals-queue")
	facts := asMap(view["facts"])
	for _, key := range []string{"waiting", "first"} {
		if _, ok := facts[key]; !ok {
			t.Errorf("the figures have no %s: %v", key, view)
		}
	}
	if asMap(view["usual"]) == nil || asMap(view["sources"]) == nil {
		t.Errorf("the section does not say its usual values: %v", view)
	}
	onlyAdministrators(t, sections3502+"/approvals-queue")
}
