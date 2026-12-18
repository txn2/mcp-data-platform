//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3144: manage_project list takes status "any" and answers
// active and archived projects together; update refuses "any", naming the
// two statuses a project can be set to.
//
// Wire forms: manage_project takes command, project, name, description and
// status as strings, sent as literal tools/call params; its schema admits only
// that form.

// TestIssue3144_ListAnyAnswersActiveAndArchived: an archived and an active
// project are both in list status=any, only the active one in a plain list.
func TestIssue3144_ListAnyAnswersActiveAndArchived(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	active := project2892(t, c, "Acceptance 3144 active", "")
	archived := project2892(t, c, "Acceptance 3144 archived", "")
	c.call("manage_project", map[string]any{"command": "update", "project": archived, "status": "archived"})

	ids := func(args map[string]any) map[string]bool {
		_, text, err := c.callRaw("manage_project", args)
		if err != nil {
			t.Fatalf("manage_project list %v: %v", args, err)
		}
		return map[string]bool{active: strings.Contains(text, active), archived: strings.Contains(text, archived)}
	}
	if got := ids(map[string]any{"command": "list", "status": "any"}); !got[active] || !got[archived] {
		t.Errorf("list status=any did not answer both projects: %v", got)
	}
	if got := ids(map[string]any{"command": "list"}); !got[active] || got[archived] {
		t.Errorf("a plain list should answer the active project only: %v", got)
	}
}

// TestIssue3144_UpdateRefusesAnyNamingBothStatuses: update with status=any is
// refused with a message naming active and archived.
func TestIssue3144_UpdateRefusesAnyNamingBothStatuses(t *testing.T) {
	c := connectAs(t, keyOwner2892)
	id := project2892(t, c, "Acceptance 3144 update", "")
	text := refused2892(t, c, map[string]any{"command": "update", "project": id, "status": "any"})
	if !strings.Contains(text, "active") || !strings.Contains(text, "archived") {
		t.Errorf("the refusal does not name active and archived: %s", text)
	}
}
