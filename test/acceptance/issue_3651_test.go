//go:build integration

package acceptance

import "testing"

// Acceptance for #3651: Home is edited by dragging and from the keyboard, and
// goes back to the default in one step. The browser cases are in ui/e2e/home;
// what each leaves on the server is checked here.
//
// Wire forms: the page sends PUT and DELETE /api/v1/portal/me/home, whose forms
// are named in issue_3650_test.go.

func TestIssue3651_AWidgetIsDraggedAndMovedByKeyboard(t *testing.T) {
	who := person3650(t, "3651drag", nil)
	browser3650(t, "a widget dragged to the top left stays there", who.key)
	_, widgets := stored3650(t, who.c)
	if len(widgets) != 9 || widgets[0]["kind"] != "work" || number2588(widgets[0]["column"]) != 0 {
		t.Fatalf("after the drag the server has %v", widgets)
	}
	who = person3650(t, "3651keys", nil)
	browser3650(t, "every move and width is made from the keyboard", who.key)
	_, widgets = stored3650(t, who.c)
	for i, w := range widgets {
		if w["kind"] != "calendar" {
			continue
		}
		if i <= 1 || number2588(w["width"]) != 6 || number2588(w["column"]) != 0 {
			t.Errorf("the calendar is number %d: %v", i+1, w)
		}
	}
}

func TestIssue3651_AResetGivesTheDefault(t *testing.T) {
	who := person3650(t, "3651reset", nil)
	if status, out := save3650(t, who.c, 0, widget3650("projects", 1, 3, map[string]any{"sort": "late"}), widget3650("knowledge", 0, 6, nil)); status != 200 {
		t.Fatalf("saving: %d %v", status, out)
	}
	browser3650(t, "a reset shows the default, and comes back with Undo", who.key)
	if version, widgets := stored3650(t, who.c); version != 0 || len(widgets) != 0 {
		t.Errorf("after a reset the server has %v at %v", widgets, version)
	}
}
