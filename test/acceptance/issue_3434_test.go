//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Issue #3434: the profile says what a person's personas open.
//
// Wire forms: no parameters.

func TestIssue3434_TheProfileNamesThePersonasAndTheirSections(t *testing.T) {
	const account = "/api/v1/portal/me/account"
	analyst, admin := connectAs(t, devAnalystKey).got(account), connect(t).got(account)
	mine := rows(t, analyst, "personas")
	if len(mine) != 1 || mine[0]["display_name"] != "Inventory Analyst" || mine[0]["source"] != "api_key" || analyst["signed_in_with"] != "api_key" {
		t.Fatalf("the analyst's profile: %v", analyst)
	}
	sections := rows(t, mine[0], "sections")
	if named(sections, "key", "assets") == nil {
		t.Errorf("the sections of the analyst: %v", sections)
	}
	for _, s := range sections {
		if asString(s["name"]) == "" {
			t.Errorf("a section without a name: %v", s)
		}
	}
	// A person may not learn of personas they do not hold.
	if strings.Contains(asJSON(analyst), asString(rows(t, admin, "personas")[0]["display_name"])) {
		t.Errorf("the analyst's profile names the administrator's persona: %v", analyst)
	}
}
