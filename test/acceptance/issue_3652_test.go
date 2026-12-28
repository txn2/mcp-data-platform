//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3652: every widget has the same frame and the same settings,
// which are kept, and a widget that is hidden while empty comes back by itself.
// The browser cases are in ui/e2e/home.
//
// Wire forms: the page sends PUT and DELETE /api/v1/portal/me/home, whose forms
// are named in issue_3650_test.go; PUT /api/v1/portal/favorites/{kind}/{id}
// takes its values in the path.

func TestIssue3652_SettingsAreKeptAndTakenBack(t *testing.T) {
	who := person3650(t, "3652set", nil)
	browser3650(t, "settings are kept, and a widget is reset and removed with Undo", who.key)
	_, widgets := stored3650(t, who.c)
	for _, w := range widgets {
		settings, _ := w["settings"].(map[string]any)
		if w["kind"] == "projects" && (len(settings) != 1 || number2588(settings["n"]) != 8) {
			t.Errorf("the settings of Projects are %v", settings)
		}
		if w["kind"] != "projects" && len(settings) != 0 {
			t.Errorf("%v holds settings nobody changed: %v", w["kind"], settings)
		}
	}
	if len(widgets) != 9 {
		t.Errorf("Home has %d widgets, want 9", len(widgets))
	}
}

func TestIssue3652_AWidgetHiddenWhileEmptyComesBack(t *testing.T) {
	who := person3650(t, "3652hide", nil)
	if status, out := save3650(t, who.c, 0, widget3650("favorites", 0, 4, map[string]any{"hide": true}), widget3650("waiting", 4, 2, nil)); status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	browser3650(t, "shows the default", who.key, "HOME_WIDGETS=Waiting for you")
	asset := issue2290Asset(t, who.c, "3652 star")
	if status, out := who.c.rest(http.MethodPut, "/api/v1/portal/favorites/asset/"+asset, http.NoBody); status != http.StatusNoContent {
		t.Fatalf("starring: %d %v", status, out)
	}
	browser3650(t, "a widget hidden while empty appears by itself", who.key, "HOME_WIDGETS=Favorites")
}
