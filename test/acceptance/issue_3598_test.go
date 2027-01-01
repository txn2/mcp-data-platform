//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3598: the Timeline of the Inbox. It is the page of a project's
// Timeline over the reader's own routes: what they were told by kind and time,
// and the work and the dates ahead that are theirs. Nobody but the reader has
// it, so no tool answers it; an agent reads the same work with manage_project.
//
// That it opens on an empty state with what appears here, that a line opens what
// it is about, its filters and the keyboard are ui/src/pages/inbox/TimelineTab.test.tsx
// and ui/src/pages/projects/timeline; the widths are the approved pictures 3598-*
// and the phone suite.
//
// Wire forms: GET .../my-timeline/lines, /table, /offered and /planned take from
// and to as days and as times, kind and who repeated, q as text, tz as a name,
// limit and columns as whole numbers and cursor as text, all in the query.

const mine3598 = "/api/v1/portal/my-timeline"

// told3598 is every line of c's timeline, page after page, and how many there are
// said to be, which the drawing has to agree with.
func told3598(t *testing.T, c *client, query string) (lines []map[string]any, total int) {
	t.Helper()
	cursor := ""
	for range 200 {
		page := c.got(mine3598 + "/lines?limit=20" + query + "&cursor=" + url.QueryEscape(cursor))
		lines, total = append(lines, rows3187(t, page, "lines")...), number2588(page["total"])
		if cursor = asString(page["next_cursor"]); cursor == "" {
			break
		}
	}
	drawn := 0
	for _, row := range rows3187(t, c.got(mine3598+"/table?columns=30"+query), "rows") {
		for _, cell := range rows3187(t, row, "cells") {
			drawn += number2588(cell["changes"])
		}
	}
	if total != len(lines) || drawn != total {
		t.Errorf("%q: %d lines are listed, %d counted and %d drawn", query, len(lines), total, drawn)
	}
	return lines, total
}

// about3598 is the lines that name a thing, with where each leads.
func about3598(lines []map[string]any, title string) (kinds, paths []string) {
	for _, l := range lines {
		if said := asList(l["said"]); strings.Contains(asJSON(l), title) && len(said) > 0 {
			kinds, paths = append(kinds, asString(l["kind"])), append(paths, asString(said[len(said)-1]["path"]))
		}
	}
	return kinds, paths
}

// world3598 is a new person on the team of a project, who was named in a comment
// on its work item and given an asset.
type world3598 struct {
	*work3259
	me                keyed2907
	title, ref, asset string
	name              string
}

func newWorld3598(t *testing.T) world3598 {
	t.Helper()
	w := world3598{work3259: newWork3259(t, "Harbor Street"), title: nonce("Order the tills ")}
	w.me = newKeyed2907(t, w.admin, newPersona2290(t, w.admin, "3598", nil), "3598")
	w.member(t, w.me.email, "member")
	item := w.item(t, map[string]any{"title": w.title, "assignee": w.me.email, "due": ahead3594(6)})
	w.ref = asString(item["reference"])
	say3596(t, w.lead, asString(item["id"]), mentionOf(w.me.email)+" how many?", nil)
	w.asset, w.name = asset2907(t, w.lead, "3598")
	share2502(t, w.lead, w.asset, w.me.email, "viewer")
	// Being given the item is told 2 seconds after it, so it comes last (#3756).
	waitFor(t, "the three notifications", func() (bool, string) {
		lines, _ := told3598(t, w.me.c, "")
		mentions, _ := about3598(lines, w.title)
		shares, _ := about3598(lines, w.name)
		return slices.Contains(mentions, "mention") && slices.Contains(mentions, "assigned") && slices.Contains(shares, "share"), asJSON(lines)
	})
	return w
}

// TestIssue3598_EachNotificationIsThereOnceAndOpensTheRightThing: at the time the
// Notifications page has for it, in the row of its kind.
func TestIssue3598_EachNotificationIsThereOnceAndOpensTheRightThing(t *testing.T) {
	w := newWorld3598(t)
	lines, total := told3598(t, w.me.c, "")
	listed := w.me.c.got("/api/v1/portal/notifications/list?per_page=200")
	at := map[string]time.Time{}
	for _, n := range rows3187(t, listed, "items") {
		at[asJSON(n["id"])], _ = time.Parse(time.RFC3339, asString(n["received_at"]))
	}
	if len(at) != total {
		t.Errorf("the timeline has %d notifications and the list %d", total, len(at))
	}
	seen := map[string]bool{}
	for _, l := range lines {
		id := asString(l["id"])
		when, err := time.Parse(time.RFC3339, asString(l["at"]))
		if seen[id] || err != nil || !when.Equal(at[id]) {
			t.Errorf("line %s at %v is there twice, or not at the time of the list, %v", id, l["at"], at[id])
		}
		seen[id] = true
	}
	kinds, paths := about3598(lines, w.title)
	if n := slices.Index(kinds, "mention"); n < 0 || !strings.Contains(paths[n], "/projects/"+w.id+"/work/"+w.ref) {
		t.Errorf("being named on %s is %q and opens %q", w.ref, kinds, paths)
	}
	if kinds, paths = about3598(lines, w.name); !slices.Equal(kinds, []string{"share"}) || paths[0] != "/portal/assets/"+w.asset {
		t.Errorf("what was shared is %q and opens %q", kinds, paths)
	}

	today := ahead3594(0)
	for query, want := range map[string]bool{
		"&kind=mention":            true,
		"&kind=share":              false,
		"&kind=share&kind=mention": true,
		"&who=" + url.QueryEscape("asset.owner@example.com"): true,
		"&who=-":                             false,
		"&q=" + url.QueryEscape(w.title):     true,
		"&q=" + url.QueryEscape("%"+w.title): false,
		"&tz=Europe%2FBerlin&from=" + ahead3594(-2) + "&to=" + ahead3594(1): true,
		"&to=" + ahead3594(-1): false,
		"&from=" + today + "T00:00:00Z&to=" + ahead3594(1) + "T00:00:00Z": true,
	} {
		lines, _ := told3598(t, w.me.c, query)
		if kinds, _ := about3598(lines, w.title); slices.Contains(kinds, "mention") != want {
			t.Errorf("%s keeps %q of the item, want the mention %t", query, kinds, want)
		}
	}
	offered := w.me.c.got(mine3598 + "/offered")
	if number2588(offered["all"]) != total || !strings.Contains(asJSON(offered["kinds"]), `"mention"`) || strings.Contains(asJSON(offered["kinds"]), `"budget"`) {
		t.Errorf("the filters offer %v of %d", offered, total)
	}
	for _, query := range []string{"?from=" + today + "&to=" + ahead3594(-3), "?tz=Nowhere", "?cursor=x"} {
		if status, out := w.me.c.rest(http.MethodGet, mine3598+"/lines"+query, http.NoBody); status != http.StatusBadRequest {
			t.Errorf("%s is answered %d %v", query, status, out)
		}
	}
	if lines, _ := told3598(t, w.peer, ""); strings.Contains(asJSON(lines), w.title) {
		t.Error("another person has the notification")
	}
}

// TestIssue3598_WhatIsPlannedIsTheReadersOwn: the epics they own, the work
// assigned to them and the dates of their projects, each with its project.
func TestIssue3598_WhatIsPlannedIsTheReadersOwn(t *testing.T) {
	w := newWorld3598(t)
	w.do(t, "epic_create", map[string]any{"title": "Fit out the store", "due": ahead3594(9), "owner": w.me.email})
	w.do(t, "epic_create", map[string]any{"title": "Somebody else's", "due": ahead3594(9)})
	w.item(t, map[string]any{"title": "Nobody's", "due": ahead3594(6)})
	w.do(t, "date_set", map[string]any{"name": "Supplier closed", "first": ahead3594(12)})
	query := "/planned?from=" + ahead3594(0) + "&to=" + ahead3594(20)
	got := w.me.c.got(mine3598 + query)
	titles := []string{}
	for title, l := range lines3594(t, got) {
		titles = append(titles, title)
		if l["project_name"] == "" || l["project"] != w.id {
			t.Errorf("%s names the project %v", title, l["project_name"])
		}
	}
	slices.Sort(titles)
	if want := []string{"Fit out the store", w.title}; !slices.Equal(titles, want) {
		t.Errorf("planned for the reader is %q, want %q", titles, want)
	}
	if dates := rows3187(t, got, "dates"); len(dates) != 1 || dates[0]["name"] != "Supplier closed" {
		t.Errorf("the dates of their projects are %v", dates)
	}
	if to := w.me.c.got(mine3598 + "/offered")["planned_to"]; to != ahead3594(12) {
		t.Errorf("their plans go ahead to %v", to)
	}
}

// TestIssue3598_WhatIsOpenedNoMoreIsNotThereAndNotCounted: a person taken off the
// team has neither what they were told of the project nor what was planned in it.
func TestIssue3598_WhatIsOpenedNoMoreIsNotThereAndNotCounted(t *testing.T) {
	w := newWorld3598(t)
	w.do(t, "date_set", map[string]any{"name": "Supplier closed", "first": ahead3594(12)})
	_, before := told3598(t, w.me.c, "")
	w.do(t, "remove_member", map[string]any{"email": w.me.email})
	lines, after := told3598(t, w.me.c, "")
	if kinds, _ := about3598(lines, w.title); len(kinds) != 0 || after >= before {
		t.Errorf("after they left, %q of the item are there, and %d are counted of %d", kinds, after, before)
	}
	if kinds, _ := about3598(lines, w.name); len(kinds) != 1 {
		t.Errorf("what was shared with them is %q", kinds)
	}
	offered := w.me.c.got(mine3598 + "/offered")
	if number2588(offered["all"]) != after || strings.Contains(asJSON(offered["kinds"]), `"mention"`) || offered["planned_to"] != nil {
		t.Errorf("the filters still offer %v", offered)
	}
	planned := w.me.c.got(mine3598 + "/planned?to=" + ahead3594(30))
	if len(rows3187(t, planned, "lines")) != 0 || len(rows3187(t, planned, "dates")) != 0 {
		t.Errorf("planned is still %v", planned)
	}
}

// TestIssue3598_APersonWithNothingIsAnsweredNothing: which the page shows as what
// appears here. A person from outside reads theirs too, and has no planned work.
func TestIssue3598_APersonWithNothingIsAnsweredNothing(t *testing.T) {
	admin := connect(t)
	for label, extra := range map[string]map[string]any{"3598none": nil, "3598out": {"external": true}} {
		s := newPerson2290(t, admin, newPersona2290(t, admin, label, extra), label)
		for path, lists := range map[string][]string{"/lines": {"lines"}, "/table": {"rows"}, "/offered": {"kinds", "people"}, "/planned": {"lines", "dates"}} {
			status, got := s.do(t, http.MethodGet, mine3598+path, nil)
			if status != http.StatusOK {
				t.Fatalf("%s: %s is answered %d %v", label, path, status, got)
			}
			for _, list := range lists {
				if some, ok := got[list].([]any); !ok || len(some) != 0 {
					t.Errorf("%s: %s has the %s %v", label, path, list, got[list])
				}
			}
			if got["planned_to"] != nil {
				t.Errorf("%s: planned to %v", label, got["planned_to"])
			}
		}
	}
}

// TestIssue3598_FiveThousandInAQuarterAreDrawnInASecond.
func TestIssue3598_FiveThousandInAQuarterAreDrawnInASecond(t *testing.T) {
	const many = 5000
	admin, db := connect(t), devDB(t)
	me := newKeyed2907(t, admin, newPersona2290(t, admin, "3598many", nil), "3598many")
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM notifications WHERE recipient = $1`, me.email) })
	if _, err := db.Exec(`INSERT INTO notifications (recipient, category, payload, visible_at, status)
		SELECT $1, (ARRAY['share','mention','script_run'])[i % 3 + 1],
		       jsonb_build_object('kind', (ARRAY['asset','mention','script_run'])[i % 3 + 1], 'actor', 'p' || i % 40 || '@example.com', 'item_title', 'Report ' || i, 'message', 'What it says.', 'item_id', 'none' || i),
		       NOW() - i * INTERVAL '25 minutes', 'inbox' FROM generate_series(1, $2::int) i`, me.email, many); err != nil {
		t.Fatal(err)
	}
	quarter := "?from=" + ahead3594(-90) + "&to=" + ahead3594(0)
	for _, path := range []string{"/table" + quarter, "/lines" + quarter, "/offered" + quarter, "/planned" + quarter, "/lines" + quarter + "&q=report+4999"} {
		var got map[string]any
		readWithin(t, path, time.Second, func() { got = me.c.got(mine3598 + path) })
		if n := number2588(asMap(got["sum"])["changes"]); strings.HasPrefix(path, "/table") && n < many {
			t.Errorf("the drawing counts %d", n)
		}
	}
}
