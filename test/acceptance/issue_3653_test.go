//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3653: Add widget offers what the person's persona opens, reads
// only the one in the preview, and each widget can be added and kept. The
// browser case is in ui/e2e/home.
//
// Wire forms: the page sends PUT /api/v1/portal/me/home, whose forms are named
// in issue_3650_test.go.

func TestIssue3653_EveryWidgetCanBeAdded(t *testing.T) {
	who := person3650(t, "3653add", nil)
	// The default and one of each are more than Home holds.
	if status, out := save3650(t, who.c, 0, widget3650("projects", 0, 2, nil)); status != http.StatusOK {
		t.Fatalf("saving a Home of one widget: %d %v", status, out)
	}
	all := []string{"Waiting for you", "My work", "Calendar", "Recently opened", "Report", "Favorites", "Drafts", "Shared with you", "Sites shared with you", "Projects", "Assets", "Prompts", "Automations", "Applications", "Sites", "Knowledge", "Resources"}
	browser3650(t, "every widget can be added and kept", who.key, "HOME_WIDGETS="+strings.Join(all, "|"))
	_, widgets := stored3650(t, who.c)
	kinds := map[any]int{}
	for _, w := range widgets {
		kinds[w["kind"]]++
	}
	if len(kinds) != 17 || kinds["assets"] != 1 || kinds["projects"] != 2 {
		t.Errorf("Home has %d widgets of %d kinds", len(widgets), len(kinds))
	}
}

func TestIssue3653_APersonFromOutsideIsOfferedFive(t *testing.T) {
	outside := person3650(t, "3653out", map[string]any{"external": true})
	browser3650(t, "every widget can be added and kept", outside.key, "HOME_WIDGETS=Waiting for you|Recently opened|Favorites|Shared with you|Sites shared with you")
}
