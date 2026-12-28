//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3657: the calendar holds the open work and epics due between two days,
// and the planned runs of a person's automations, and nothing of a project they cannot
// open.
//
// Wire forms: GET /api/v1/portal/calendar takes from, to, project, tz, late and a
// repeated kind in the query; the days are texts such as 2026-12-27. PATCH
// .../work/{ref} takes a JSON object of strings.

const calendar3657 = "/api/v1/portal/calendar?"

func day3657(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

// held3657 is the days of what the answer holds, by reference or by automation.
func held3657(t *testing.T, out map[string]any) map[string][]string {
	t.Helper()
	held := map[string][]string{}
	for _, it := range rows(t, out, "items") {
		key := asString(it["reference"])
		if it["kind"] == "run" {
			key = asString(it["id"])
		}
		held[key] = append(held[key], asString(it["day"]))
	}
	return held
}

func TestIssue3657_WhatIsDueIsOnItsDay(t *testing.T) {
	w := newWork3259(t, "Calendar")
	w.member(t, emailPeer2892, "member")
	mine := asString(w.item(t, map[string]any{"title": "Send the form", "assignee": emailPeer2892, "due": day3657(0)})["reference"])
	late := asString(w.item(t, map[string]any{"title": "Order the shelves", "assignee": emailPeer2892, "due": day3657(-3)})["reference"])
	team := asString(w.item(t, map[string]any{"title": "Hang the signs", "due": day3657(2)})["reference"])
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Interior", "due": day3657(4)})["reference"])
	if epic == "" {
		t.Fatal("the epic has no reference")
	}
	days := calendar3657 + "from=" + day3657(0) + "&to=" + day3657(13) + "&project=" + w.id
	every := "&kind=work&kind=team&kind=epic&kind=run"

	// A due date is the same day in every time zone.
	for _, zone := range []string{"America/Los_Angeles", "Pacific/Auckland", "UTC"} {
		if got := held3657(t, w.peer.got(days+"&tz="+zone))[mine]; !slices.Equal(got, []string{day3657(0)}) {
			t.Errorf("in %s it is on %v", zone, got)
		}
	}
	for _, c := range []struct {
		name, asked string
		want        []string
	}{
		{"without a kind", days, []string{mine, epic}},
		{"work", days + "&kind=work", []string{mine}},
		{"work of the team", days + "&kind=team", []string{team}},
		{"epics", days + "&kind=epic", []string{epic}},
		{"with late work", days + "&late=true", []string{late, mine, epic}},
	} {
		got := []string{}
		for _, it := range rows(t, w.peer.got(c.asked), "items") {
			got = append(got, asString(it["reference"]))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// Another due date is on its new day, and a closed item on none.
	change := func(to map[string]any) {
		t.Helper()
		if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+mine), jsonBody(t, to)); status != http.StatusOK {
			t.Fatalf("%v: %d %v", to, status, out)
		}
	}
	change(map[string]any{"due": day3657(5)})
	if got := held3657(t, w.peer.got(days))[mine]; !slices.Equal(got, []string{day3657(5)}) {
		t.Errorf("after the change it is on %v", got)
	}
	change(map[string]any{"state": "closed", "outcome": "done"})
	if got := held3657(t, w.peer.got(days))[mine]; got != nil {
		t.Errorf("closed, it is on %v", got)
	}

	// A person on neither team is told what they are told of a project that never was.
	gone, never := w.outside.got(days+every), w.outside.got(strings.Replace(days, w.id, "prj_never", 1)+every)
	if gone["project_gone"] != true || len(rows(t, gone, "items")) != 0 || never["project_gone"] != true {
		t.Errorf("someone on neither team: %v, and %v of no project", gone, never)
	}
	all := calendar3657 + "from=" + day3657(0) + "&to=" + day3657(13) + "&late=true" + every
	for ref := range held3657(t, w.outside.got(all)) {
		if slices.Contains([]string{mine, late, team, epic}, ref) {
			t.Errorf("someone on neither team is shown %s", ref)
		}
	}
	w.lead.call("manage_project", map[string]any{"command": "remove_member", "project": w.id, "email": emailPeer2892})
	if out := w.peer.got(days + every); out["project_gone"] != true || len(rows(t, out, "items")) != 0 {
		t.Errorf("a person who was taken off the team: %v", out)
	}
}

func TestIssue3657_RunsOnceADayOrLess(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	daily, _ := c.automation("acc3657daily", regionReport, nil, nil)
	c.starts(daily, map[string]any{"kind": "schedule", "cron": "30 5 * * *", "timezone": "UTC"})
	often, _ := c.automation("acc3657often", regionReport, nil, nil)
	c.starts(often, map[string]any{"kind": "schedule", "cron": "*/10 * * * *", "timezone": "UTC"})

	days := calendar3657 + "from=" + day3657(1) + "&to=" + day3657(7)
	held := held3657(t, c.got(days+"&kind=run&tz=UTC"))
	want := []string{}
	for n := 1; n <= 7; n++ {
		want = append(want, day3657(n))
	}
	if !slices.Equal(held[daily], want) {
		t.Errorf("the daily automation is on %v, want %v", held[daily], want)
	}
	if held[often] != nil {
		t.Errorf("the one of every 10 minutes is on %v", held[often])
	}
	// 5:30 in UTC is the evening before in Los Angeles.
	if got := held3657(t, c.got(days+"&kind=run&tz=America/Los_Angeles"))[daily]; len(got) != 7 || got[0] != day3657(1) {
		t.Errorf("in Los Angeles the daily automation is on %v", got)
	}
	if got := held3657(t, c.got(days)); got[daily] != nil {
		t.Error("runs are shown without being asked for")
	}
	if got := held3657(t, connectAs(t, keyOutsider2892).got(days+"&kind=run")); got[daily] != nil {
		t.Error("somebody else is shown the runs")
	}
}

func TestIssue3657_WhatIsRefused(t *testing.T) {
	c := connectAs(t, keyPeer2892)
	for name, asked := range map[string]string{
		"more than six weeks": "from=" + day3657(0) + "&to=" + day3657(42), "no days": "", "the last day first": "from=" + day3657(1) + "&to=" + day3657(0),
		"another kind": "from=" + day3657(0) + "&to=" + day3657(1) + "&kind=date", "no such zone": "from=" + day3657(0) + "&to=" + day3657(1) + "&tz=Mars/Base",
	} {
		if status, out := c.rest(http.MethodGet, calendar3657+asked, http.NoBody); status != http.StatusBadRequest || asString(out["detail"]) == "" {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	admin := connect(t)
	outside := newPerson2290(t, admin, newPersona2290(t, admin, "3657ext", map[string]any{"external": true}), "3657ext")
	if status, out := outside.do(t, http.MethodGet, calendar3657+"from="+day3657(0)+"&to="+day3657(1), nil); status != http.StatusForbidden {
		t.Errorf("a person from outside: %d %v", status, out)
	}
}
