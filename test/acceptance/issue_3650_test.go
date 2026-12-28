//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Acceptance for #3650: each person has their own arrangement of Home, saved on
// the server. A person who changed nothing has none and sees the default, one
// person's is out of reach of another, and an older window overwrites nothing.
// The browser cases are in ui/e2e/home.
//
// Wire forms: PUT /api/v1/portal/me/home takes the JSON object {version,
// widgets}: version is a number, and each widget an object {kind, column, width,
// settings} whose settings are numbers, strings, booleans and lists of strings.
// DELETE takes version in the query.

const home3650 = "/api/v1/portal/me/home"

// member3650 is what a member sees whose drafts and shared sites are empty.
const member3650 = "Waiting for you|Calendar|My work|Recently opened|Projects|Shared with you|Favorites"

// browser3650 runs one case of ui/e2e/home as the person whose key it is.
func browser3650(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/home/playwright.config.ts", "--grep", regexp.QuoteMeta(grep)+"$")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "HOME_BASE_URL="+baseURL(), "HOME_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// person3650 is a new person of a persona of their own, who has one asset
// shared with them, so that their Home is not that of a first day. One from
// outside has no session, for they have no tools.
func person3650(t *testing.T, label string, persona map[string]any) keyed2907 {
	t.Helper()
	admin := connect(t)
	p := newPersona2290(t, admin, label, persona)
	var who keyed2907
	if persona["external"] == true {
		who.email, who.key = signIn2907(t, admin, p, label)
	} else {
		who = newKeyed2907(t, admin, p, label)
	}
	issue2290Share(t, admin, issue2290Asset(t, admin, label), map[string]any{"shared_with_persona": p.name, "permission": "viewer"})
	return who
}

func save3650(t *testing.T, c *client, version int, widgets ...any) (status int, out map[string]any) {
	t.Helper()
	if widgets == nil {
		widgets = []any{}
	}
	return c.rest(http.MethodPut, home3650, jsonBody(t, map[string]any{"version": version, "widgets": widgets}))
}

func stored3650(t *testing.T, c *client) (version int, widgets []map[string]any) {
	t.Helper()
	out := c.got(home3650)
	return number2588(out["version"]), rows(t, out, "widgets")
}

func reset3650(c *client, version int) int {
	status, _ := c.rest(http.MethodDelete, home3650+"?version="+strconv.Itoa(version), http.NoBody)
	return status
}

func widget3650(kind string, column, width int, settings map[string]any) map[string]any {
	w := map[string]any{"kind": kind, "column": column, "width": width}
	if settings != nil {
		w["settings"] = settings
	}
	return w
}

func TestIssue3650_APersonWhoChangedNothingSeesTheDefault(t *testing.T) {
	who := person3650(t, "3650member", nil)
	if version, widgets := stored3650(t, who.c); version != 0 || len(widgets) != 0 {
		t.Fatalf("a person who changed nothing has %v widgets at version %v", widgets, version)
	}
	browser3650(t, "shows the default", who.key, "HOME_WIDGETS="+member3650)
	if version, _ := stored3650(t, who.c); version != 0 {
		t.Error("looking at Home stored an arrangement")
	}
	outside := person3650(t, "3650outside", map[string]any{"external": true})
	browser3650(t, "shows the default", outside.key, "HOME_WIDGETS=Shared with you|Recently opened|Favorites")
}

func TestIssue3650_AFirstDayIsWelcomed(t *testing.T) {
	admin := connect(t)
	who := newKeyed2907(t, admin, newPersona2290(t, admin, "3650first", nil), "3650first")
	browser3650(t, "welcomes a person who has nothing", who.key, "HOME_WIDGETS=Welcome")
}

func TestIssue3650_AnArrangementIsOnBothReplicasAndGoneAfterAReset(t *testing.T) {
	a, b := connectReplicaPair(t)
	had, before := stored3650(t, a)
	t.Cleanup(func() {
		now, _ := stored3650(t, a)
		if had == 0 {
			reset3650(a, now)
			return
		}
		again := make([]any, len(before))
		for i, w := range before {
			again[i] = w
		}
		save3650(t, a, now, again...)
	})
	status, out := save3650(t, a, had, widget3650("projects", 0, 4, map[string]any{"n": 8, "sort": "late"}), widget3650("projects", 4, 2, map[string]any{"show": "lead", "n": 5}))
	if status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	version, widgets := stored3650(t, b)
	if version != number2588(out["version"]) || len(widgets) != 2 {
		t.Fatalf("the other replica has %v at %v", widgets, version)
	}
	// 8 differs from the default and 5 is the default, which is not kept.
	for i, want := range []map[string]any{{"n": 8.0, "sort": "late"}, {"show": "lead"}} {
		if got, _ := widgets[i]["settings"].(map[string]any); len(got) != len(want) || !reflect.DeepEqual(got["show"], want["show"]) || !reflect.DeepEqual(got["sort"], want["sort"]) {
			t.Errorf("the settings of widget %d are %v, want %v", i, got, want)
		}
	}
	if status := reset3650(b, version); status != http.StatusOK {
		t.Fatalf("resetting: %d", status)
	}
	if version, widgets = stored3650(t, a); version != 0 || len(widgets) != 0 {
		t.Errorf("after a reset there is still %v at %v", widgets, version)
	}
}

func TestIssue3650_OneIsOutOfReachOfAnother(t *testing.T) {
	one, other := person3650(t, "3650one", nil), person3650(t, "3650other", nil)
	status, out := save3650(t, one.c, 0, widget3650("work", 0, 6, nil))
	if status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	version := number2588(out["version"])
	if v, widgets := stored3650(t, other.c); v != 0 || len(widgets) != 0 {
		t.Errorf("another person reads %v at %v", widgets, v)
	}
	if status, _ := save3650(t, other.c, version); status != http.StatusConflict {
		t.Errorf("saving over another person's version answers %d, want 409", status)
	}
	reset3650(other.c, version)
	// A name in the request changes nothing: the owner is who asks.
	other.c.rest(http.MethodPut, home3650+"?owner="+one.email, jsonBody(t, map[string]any{"version": 0, "owner": one.email, "widgets": []any{}}))
	if v, widgets := stored3650(t, one.c); v != version || len(widgets) != 1 {
		t.Errorf("another person changed it to %v at %v", widgets, v)
	}
}

func TestIssue3650_WhatDoesNotExistIsRefused(t *testing.T) {
	who := person3650(t, "3650bad", nil)
	for name, bad := range map[string]any{
		"a kind":     widget3650("weather", 0, 2, nil),
		"a setting":  widget3650("work", 0, 2, map[string]any{"color": "red"}),
		"a value":    widget3650("work", 0, 2, map[string]any{"n": 7}),
		"a form":     widget3650("work", 0, 2, map[string]any{"n": "5"}),
		"a kind of":  widget3650("recent", 0, 2, map[string]any{"kinds": []string{"weather"}}),
		"a width":    widget3650("work", 0, 5, nil),
		"a place":    widget3650("work", 4, 4, nil),
		"a yes":      widget3650("work", 0, 2, map[string]any{"hide": "true"}),
		"no kind of": widget3650("recent", 0, 2, map[string]any{"kinds": []string{}}),
	} {
		if status, out := save3650(t, who.c, 0, bad); status != http.StatusBadRequest {
			t.Errorf("%s that does not exist answers %d %v, want 400", name, status, out)
		}
	}
	many := make([]any, 25)
	for i := range many {
		many[i] = widget3650("work", 0, 2, nil)
	}
	if status, _ := save3650(t, who.c, 0, many...); status != http.StatusBadRequest {
		t.Errorf("25 widgets answer %d, want 400", status)
	}
	if status, _ := save3650(t, who.c, 0, many[:24]...); status != http.StatusOK {
		t.Errorf("24 widgets answer %d, want 200", status)
	}
}

func TestIssue3650_AnOlderWindowOverwritesNothing(t *testing.T) {
	who := person3650(t, "3650window", nil)
	_, first := save3650(t, who.c, 0, widget3650("work", 0, 2, nil))
	status, second := save3650(t, who.c, number2588(first["version"]), widget3650("calendar", 0, 2, map[string]any{"start": "sun"}))
	if status != http.StatusOK {
		t.Fatalf("a save over the version it read answers %d %v", status, second)
	}
	for _, old := range []int{0, number2588(first["version"])} {
		status, out := save3650(t, who.c, old, widget3650("projects", 0, 2, nil))
		if detail := asString(out["detail"]); status != http.StatusConflict || !strings.Contains(detail, "another window") {
			t.Errorf("a save over version %v answers %d %q", old, status, detail)
		}
		if status := reset3650(who.c, old); status != http.StatusConflict {
			t.Errorf("a reset of version %v answers %d, want 409", old, status)
		}
	}
	if version, widgets := stored3650(t, who.c); version != number2588(second["version"]) || len(widgets) != 1 || widgets[0]["kind"] != "calendar" {
		t.Errorf("the newer arrangement is now %v at %v", widgets, version)
	}
}
