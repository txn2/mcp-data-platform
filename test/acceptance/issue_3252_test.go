//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Issue #3252: a script pins the library version it loads, and a newer save
// of the library does not move it. These criteria save a library at three
// versions, each with its change summary, and two scripts loading it at
// version 1 and version 3, then read what manage_script get, list and the
// portal routes say about who is behind. Being behind is never an error:
// nothing here is refused and nothing moves a script.
//
// Wire forms: manage_script's command, name, source, description,
// change_summary and behind_on are strings and user_agreed a boolean, each
// admitting one JSON form, sent as literal tools/call parameters; the portal
// list's behind_on is a query parameter, sent as one string.

// issue3252Library is the library at factor, with the test a save requires.
func issue3252Library(factor int) string {
	return fmt.Sprintf(`"""Scales numbers."""

def scale(n):
    """Multiplies n by the library's factor."""
    return n * %[1]d

def test_scale():
    """Scales one."""
    assert.eq(scale(1), %[1]d)
`, factor)
}

// issue3252Fixture is a library at version 3 and two scripts loading it at 1
// (behind) and at 3 (up to date).
type issue3252Fixture struct {
	lib, behind, current string
}

func issue3252Setup(t *testing.T, c *client) issue3252Fixture {
	t.Helper()
	stamp := issue1941Stamp()
	f := issue3252Fixture{
		lib:     "acc-3252-dates-" + stamp,
		behind:  "acc-3252-weekly-" + stamp,
		current: "acc-3252-daily-" + stamp,
	}
	issue1941CreateLibrary(t, c, f.lib, issue3252Library(2))
	for _, step := range []struct {
		factor  int
		summary string
	}{{3, "Adds week_start(tz)."}, {4, "Fixes month_end() in leap years."}} {
		out := c.call("manage_script", map[string]any{
			"command": "update", "name": f.lib, "source": issue3252Library(step.factor),
			"change_summary": step.summary, "user_agreed": true,
		})
		if out["status"] != "updated" {
			t.Fatalf("a new version of the library was not saved: %v", out)
		}
	}
	for name, version := range map[string]int{f.behind: 1, f.current: 3} {
		c.saveScript(map[string]any{
			"command": "create", "name": name, "source": issue1941Caller(f.lib, version),
			"description": "Acceptance #3252: a script loading a library.",
		}, nil)
		t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	}
	return f
}

// issue3252Pin is the libraries entry naming lib.
func issue3252Pin(t *testing.T, libraries any, lib string) map[string]any {
	t.Helper()
	list, _ := libraries.([]any)
	for _, l := range list {
		if m, _ := l.(map[string]any); m["name"] == lib {
			return m
		}
	}
	t.Fatalf("libraries does not name %s: %v", lib, libraries)
	return nil
}

// TestIssue3252_GetShowsThePinnedAndLatestVersionAndWhatChanged: get of a
// script loading the library at 1 says pinned 1, latest 3, behind, and the
// change summaries of versions 2 and 3 in order; one loading 3 is up to date
// with no changes listed.
func TestIssue3252_GetShowsThePinnedAndLatestVersionAndWhatChanged(t *testing.T) {
	c := connect(t)
	f := issue3252Setup(t, c)

	got := c.call("manage_script", map[string]any{"command": "get", "name": f.behind})
	pin := issue3252Pin(t, got["libraries"], f.lib)
	if fmt.Sprint(pin["version"], pin["latest"], pin["behind"]) != "1 3 true" {
		t.Fatalf("version, latest, behind = %v %v %v; want 1 3 true", pin["version"], pin["latest"], pin["behind"])
	}
	changes, _ := pin["changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("want the 2 versions not taken, got %v", changes)
	}
	first, _ := changes[0].(map[string]any)
	second, _ := changes[1].(map[string]any)
	if fmt.Sprint(first["version"]) != "2" || first["summary"] != "Adds week_start(tz)." ||
		fmt.Sprint(second["version"]) != "3" || second["summary"] != "Fixes month_end() in leap years." {
		t.Errorf("changes are not versions 2 and 3 with their summaries: %v", changes)
	}

	up := issue3252Pin(t, c.call("manage_script", map[string]any{"command": "get", "name": f.current})["libraries"], f.lib)
	if up["behind"] != false || fmt.Sprint(up["latest"]) != "3" {
		t.Errorf("a script loading the newest version is not up to date: %v", up)
	}
	if list, _ := up["changes"].([]any); list == nil || len(list) != 0 {
		t.Errorf("an up-to-date library lists changes [] (never null): %v", up["changes"])
	}

	report := c.call("manage_script", map[string]any{"command": "validate", "source": issue1941Caller(f.lib, 1)})
	if issue3252Pin(t, report["libraries"], f.lib)["behind"] != true {
		t.Errorf("validate does not say the load is behind: %v", report["libraries"])
	}
}

// TestIssue3252_TheLibrarysUsedByMarksWhoIsBehind: get of the library lists
// both scripts, the one at 1 behind and the one at 3 not.
func TestIssue3252_TheLibrarysUsedByMarksWhoIsBehind(t *testing.T) {
	c := connect(t)
	f := issue3252Setup(t, c)

	got := c.call("manage_script", map[string]any{"command": "get", "name": f.lib})
	users, _ := got["used_by"].([]any)
	seen := map[string]string{}
	for _, u := range users {
		m, _ := u.(map[string]any)
		seen[fmt.Sprint(m["name"])] = fmt.Sprint(m["version"], " ", m["latest"], " ", m["behind"])
	}
	if seen[f.behind] != "1 3 true" || seen[f.current] != "3 3 false" {
		t.Errorf("used_by does not mark who is behind: %v", seen)
	}
}

// TestIssue3252_ListNarrowsToTheScriptsBehindOnALibrary: list behind_on names
// the script at 1 and not the one at 3; a library nobody is behind on lists
// none, and the call is never refused.
func TestIssue3252_ListNarrowsToTheScriptsBehindOnALibrary(t *testing.T) {
	c := connect(t)
	f := issue3252Setup(t, c)

	listed := asJSON(c.call("manage_script", map[string]any{"command": "list", "behind_on": f.lib}))
	if !strings.Contains(listed, f.behind) || strings.Contains(listed, f.current) {
		t.Errorf("behind_on=%s should list %s alone: %s", f.lib, f.behind, listed)
	}
	none, text, err := c.callRaw("manage_script", map[string]any{"command": "list", "behind_on": "acc-3252-no-such-library"})
	if err != nil || none.IsError || strings.Contains(text, f.behind) {
		t.Errorf("behind_on a library nobody loads: %v %s", err, text)
	}
}

// TestIssue3252_ThePortalShowsTheLibrariesAndListsWhoIsBehind: the script
// page's route answers libraries with the same pin, latest and changes, and
// the Automations listing narrows by behind_on.
func TestIssue3252_ThePortalShowsTheLibrariesAndListsWhoIsBehind(t *testing.T) {
	c := connect(t)
	f := issue3252Setup(t, c)
	id := fmt.Sprint(c.call("manage_script", map[string]any{"command": "get", "name": f.behind})["id"])

	status, page := c.rest(http.MethodGet, "/api/v1/portal/scripts/"+url.PathEscape(id), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET the script page: %d %v", status, page)
	}
	pin := issue3252Pin(t, page["libraries"], f.lib)
	if fmt.Sprint(pin["version"], pin["latest"], pin["behind"]) != "1 3 true" {
		t.Errorf("the page's libraries do not say behind: %v", pin)
	}
	if changes, _ := pin["changes"].([]any); len(changes) != 2 {
		t.Errorf("the page does not list the 2 versions not taken: %v", pin["changes"])
	}

	status, list := c.rest(http.MethodGet, "/api/v1/portal/scripts?behind_on="+url.QueryEscape(f.lib), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET the listing: %d %v", status, list)
	}
	body := asJSON(list)
	if !strings.Contains(body, f.behind) || strings.Contains(body, f.current) {
		t.Errorf("the listing behind_on=%s should hold %s alone: %s", f.lib, f.behind, body)
	}
	if fmt.Sprint(list["total"]) != "1" {
		t.Errorf("the total counts what the listing holds: %v", list["total"])
	}
}
