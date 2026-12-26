//go:build integration

package acceptance

import (
	"testing"
)

// Acceptance for #3523: the References section says the word references start with, and
// that it cannot be saved.
//
// Wire forms: GET /api/v1/admin/settings/sections/{section} takes no parameters.

func TestIssue3523_TheWordOfTheReferences(t *testing.T) {
	c := connect(t)
	view := section3502(c, "references")
	if facts := asMap(view["facts"]); asString(facts["scheme"]) == "" || facts["canonical"] != "mcp" {
		t.Errorf("the references: %v", view)
	}
	if view["can_save"] != false || asString(view["why_not"]) == "" {
		t.Errorf("the section does not say that it cannot be saved: %v", view)
	}
}
