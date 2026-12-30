//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Issue #3709: the page Work shows the work of every project a person opens: what
// is assigned to them, how much each person and project has, and the items
// themselves, which are changed several at a time.
//
// The page's states, widths and themes are ui/src/pages/work's tests and the
// screenshots of /work; the browser case is in ui/e2e/work.
//
// Wire forms: GET /api/v1/portal/work/list and .../work/summary take q, sort,
// group, by, closed_in, sub_projects and repeated f.person, f.state, f.project
// and f.due in the query; POST .../work/bulk takes a JSON object with items, an
// array of objects of strings with base_version as a number. manage_project
// work_list and work_counts take states, assignees and projects as an array of
// strings, as that array in a string of JSON and as one word, late as a boolean,
// and limit, offset and closed_days as numbers.

// list3709 are the items of the list for the query.
func list3709(t *testing.T, c *client, query string) ([]map[string]any, map[string]any) {
	t.Helper()
	out := c.got("/api/v1/portal/work/list?per_page=200&" + query)
	return rows(t, out, "items"), out
}

// titles3709 are what the items are called, in order.
func titles3709(items []map[string]any) string {
	out := []string{}
	for _, it := range items {
		out = append(out, asString(it["title"]))
	}
	return strings.Join(out, "|")
}

// in3709 is the projects as filters of an address.
func in3709(ids ...string) string {
	return url.Values{"f.project": ids}.Encode()
}

const open3709 = "f.state=backlog&f.state=todo&f.state=blocked"

// TestIssue3709_MyWorkIsEverythingAssignedToMe: ten open items in three projects,
// nine of them without a due date, are all in My work, which its tab counts.
func TestIssue3709_MyWorkIsEverythingAssignedToMe(t *testing.T) {
	ids, word := []string{}, nonce("acc3709")
	made := 0
	for i, n := range []int{4, 3, 3} {
		w := newWork3259(t, fmt.Sprintf("Mine %d", i))
		w.member(t, emailPeer2892, "member")
		ids = append(ids, w.id)
		for range n {
			args := map[string]any{"title": fmt.Sprintf("%s %d", word, made), "assignee": emailPeer2892}
			if made == 0 {
				args["due"] = day3261(2)
			}
			w.item(t, args)
			made++
		}
	}
	peer := connectAs(t, keyPeer2892)
	mine, page := list3709(t, peer, "f.person=me&group=due&sort=due&"+open3709+"&"+in3709(ids...))
	if len(mine) != 10 || number2588(page["total"]) != 10 {
		t.Fatalf("My work has %d of 10: %v", len(mine), page)
	}
	groups := rows(t, page, "groups")
	if len(groups) != 2 || groups[0]["key"] != "7d" || number2588(groups[0]["count"]) != 1 || groups[1]["key"] != "none" || number2588(groups[1]["count"]) != 9 {
		t.Errorf("the headings: %v", groups)
	}
	_, everything := list3709(t, peer, "f.person=me&"+open3709)
	if count := peer.got("/api/v1/portal/my-work/count"); count["open"] != everything["total"] {
		t.Errorf("the tab counts %v, My work has %v", count["open"], everything["total"])
	}
}

// TestIssue3709_OnlyTheProjectsAPersonOpens: a person on two of three projects is
// shown the items, the names and the numbers of those two, in the list, the
// summaries and manage_project; an administrator has all three.
func TestIssue3709_OnlyTheProjectsAPersonOpens(t *testing.T) {
	word := nonce("acc3709")
	var hidden *work3259
	for i := range 3 {
		w := newWork3259(t, fmt.Sprintf("Seen %d", i))
		if i < 2 {
			w.member(t, emailPeer2892, "member")
		} else {
			hidden = w
		}
		w.item(t, map[string]any{"title": fmt.Sprintf("%s item %d", word, i), "assignee": devOwnerEmail})
	}
	for who, one := range map[string]struct {
		c    *client
		want int
	}{"a person on two of them": {hidden.peer, 2}, "an administrator": {hidden.admin, 3}, "a person on none": {hidden.outside, 0}} {
		items, page := list3709(t, one.c, "group=project&q="+word)
		if len(items) != one.want || number2588(page["total"]) != one.want || len(rows(t, page, "groups")) != one.want {
			t.Errorf("%s is listed %d of %d: %v", who, len(items), one.want, page)
		}
		answers := []string{asJSON(page)}
		for _, by := range []string{"person", "project"} {
			sum := one.c.got("/api/v1/portal/work/summary?by=" + by + "&q=" + word)
			if number2588(asMap(sum["total"])["open"]) != one.want {
				t.Errorf("%s: the summary by %s counts %v, want %d", who, by, sum["total"], one.want)
			}
			answers = append(answers, asJSON(sum))
		}
		listed := one.c.call("manage_project", map[string]any{"command": "work_list", "query": word})
		counted := one.c.call("manage_project", map[string]any{"command": "work_counts", "query": word})
		if len(rows3187(t, listed, "work_items")) != one.want || number2588(listed["total"]) != one.want || number2588(asMap(counted["total"])["open"]) != one.want {
			t.Errorf("%s: manage_project answers %v and %v, want %d", who, listed, counted, one.want)
		}
		answers = append(answers, asJSON(listed), asJSON(counted))
		for _, a := range answers {
			if one.want < 3 && (strings.Contains(a, hidden.id) || strings.Contains(a, word+" item 2")) {
				t.Errorf("%s is told of the project they are not on: %s", who, a)
			}
		}
	}
	if said, made := hidden.refusal(t, hidden.peer, "work_list", nil), refused2892(t, hidden.peer, map[string]any{"command": "work_list", "project": "prj_not_there"}); withoutHint3259(strings.ReplaceAll(said, hidden.id, "X")) != withoutHint3259(strings.ReplaceAll(made, "prj_not_there", "X")) {
		t.Errorf("a project they are not on is told from one there is not: %q and %q", said, made)
	}
}

// TestIssue3709_EachNumberOpensAsManyItems: every number of the summary, by
// person and by project and in the last row, is how many items its link lists.
func TestIssue3709_EachNumberOpensAsManyItems(t *testing.T) {
	word := nonce("acc3709")
	w := newWork3259(t, "Counted")
	w.member(t, emailPeer2892, "member")
	below := project2892(t, w.lead, "Counted below", w.id)
	for _, one := range []struct {
		project string
		args    map[string]any
	}{
		{w.id, map[string]any{"state": "backlog"}},
		{w.id, map[string]any{"state": "todo", "due": day3261(-2), "assignee": emailPeer2892}},
		{w.id, map[string]any{"state": "blocked", "blocked_reason": "The paint dries", "assignee": devOwnerEmail}},
		{below, map[string]any{"state": "todo", "assignee": devOwnerEmail}},
		{below, map[string]any{"state": "closed", "outcome": "done", "assignee": devOwnerEmail}},
	} {
		one.args["command"], one.args["project"], one.args["title"] = "work_create", one.project, word
		w.lead.call("manage_project", one.args)
	}
	columns := map[string]string{"open": open3709, "backlog": "f.state=backlog", "todo": "f.state=todo", "blocked": "f.state=blocked", "late": "f.due=late", "closed": "f.state=closed"}
	for by, filter := range map[string]string{"person": "f.person", "project": "f.project"} {
		sum := w.lead.got("/api/v1/portal/work/summary?closed_in=14d&by=" + by + "&q=" + word)
		all := rows(t, sum, "rows")
		if want := map[string]int{"person": 3, "project": 2}[by]; len(all) != want {
			t.Errorf("by %s there are %d rows, want %d: %v", by, len(all), want, all)
		}
		check := func(row map[string]any, one string) {
			t.Helper()
			for column, state := range columns {
				if _, page := list3709(t, w.lead, "closed_in=14d&q="+word+"&"+state+one); page["total"] != row[column] {
					t.Errorf("by %s%s, %s is %v and opens %v", by, one, column, row[column], page["total"])
				}
			}
		}
		for _, row := range all {
			check(row, "&"+url.Values{filter: {asString(row["key"])}}.Encode())
			if by == "project" && row["key"] == below && row["parent"] != w.id {
				t.Errorf("the project below does not say what it is in: %v", row)
			}
		}
		check(asMap(sum["total"]), "")
	}
}

// TestIssue3709_WhatIsBlockedSaysWhy: one person and Blocked is what they have
// blocked, each with its reason and since when.
func TestIssue3709_WhatIsBlockedSaysWhy(t *testing.T) {
	began := time.Now().Add(-time.Minute)
	w := newWork3259(t, "Blocked")
	w.member(t, emailPeer2892, "member")
	w.item(t, map[string]any{"title": "Hang the sign", "state": "blocked", "blocked_reason": "The permit is not here", "assignee": emailPeer2892})
	w.item(t, map[string]any{"title": "Paint the wall", "state": "blocked", "blocked_reason": "No paint", "assignee": devOwnerEmail})
	w.item(t, map[string]any{"title": "Order the tills", "state": "todo", "assignee": emailPeer2892})
	items, _ := list3709(t, w.lead, "f.state=blocked&f.person="+url.QueryEscape(emailPeer2892)+"&"+in3709(w.id))
	if titles3709(items) != "Hang the sign" || items[0]["blocked_reason"] != "The permit is not here" {
		t.Fatalf("what the person has blocked: %v", items)
	}
	since, err := time.Parse(time.RFC3339, asString(items[0]["state_at"]))
	if err != nil || since.Before(began) {
		t.Errorf("blocked since %v: %v", items[0]["state_at"], err)
	}
}

// TestIssue3709_WorkOfNobodyIsListedAndCounted, for a person and for an agent.
func TestIssue3709_WorkOfNobodyIsListedAndCounted(t *testing.T) {
	w := newWork3259(t, "Nobody")
	w.item(t, map[string]any{"title": "Nobody has this"})
	w.item(t, map[string]any{"title": "The Lead has this", "assignee": devOwnerEmail})
	items, page := list3709(t, w.lead, "f.person=&group=person&"+in3709(w.id))
	if titles3709(items) != "Nobody has this" || rows(t, page, "groups")[0]["key"] != "" {
		t.Errorf("assigned to nobody: %v", page)
	}
	if row := named(rows(t, w.lead.got("/api/v1/portal/work/summary?"+in3709(w.id)), "rows"), "key", ""); number2588(row["open"]) != 1 {
		t.Errorf("the row of work assigned to nobody: %v", row)
	}
	for form, who := range map[string]any{"an array": []any{"none"}, "a string of JSON": `["none"]`, "one word": "none"} {
		if got := w.do(t, "work_list", map[string]any{"assignees": who}); titles3709(rows3187(t, got, "work_items")) != "Nobody has this" {
			t.Errorf("work_list assignees as %s: %v", form, got)
		}
	}
	if row := named(rows3187(t, w.do(t, "work_counts", nil), "rows"), "key", ""); number2588(row["backlog"]) != 1 {
		t.Errorf("work_counts of nobody's work: %v", row)
	}
}

// TestIssue3709_SeveralAreAssignedAcrossProjects: assigning twenty items of four
// projects changes those of the projects where the person may, and names each of
// the others with the reason. A Viewer changes none, and an item of a project the
// person does not open answers as one that is not there.
func TestIssue3709_SeveralAreAssignedAcrossProjects(t *testing.T) {
	sent, allowed, refused := []any{}, map[string]*work3259{}, map[string]bool{}
	var last *work3259
	for i := range 4 {
		w := newWork3259(t, fmt.Sprintf("Bulk %d", i))
		last = w
		w.member(t, emailPeer2892, map[bool]string{true: "member", false: "viewer"}[i < 3])
		for n := range 5 {
			it := w.item(t, map[string]any{"title": fmt.Sprintf("Item %d", n)})
			id := asString(it["id"])
			sent = append(sent, map[string]any{"ref": id, "base_version": it["version"], "assignee": emailPeer2892})
			if i < 3 {
				allowed[id] = w
			} else {
				refused[id] = true
			}
		}
	}
	status, out := last.peer.rest(http.MethodPost, "/api/v1/portal/work/bulk", jsonBody(t, map[string]any{"items": sent}))
	if status != http.StatusOK || len(rows(t, out, "items")) != 15 || len(rows(t, out, "refused")) != 5 {
		t.Fatalf("assigning twenty: %d %v", status, out)
	}
	for _, it := range rows(t, out, "items") {
		if allowed[asString(it["id"])] == nil || it["assignee"] != emailPeer2892 {
			t.Errorf("changed: %v", it)
		}
	}
	for _, r := range rows(t, out, "refused") {
		if !refused[asString(r["ref"])] || asString(r["reason"]) == "" {
			t.Errorf("not changed: %v", r)
		}
	}
	if items, _ := list3709(t, last.lead, "f.person="+url.QueryEscape(emailPeer2892)+"&"+in3709(last.id)); len(items) != 0 {
		t.Errorf("a Viewer assigned %v", items)
	}
	// Somebody on no team is told the same of an item there is and one there is not.
	real := asString(asMap(sent[0])["ref"])
	status, none := last.outside.rest(http.MethodPost, "/api/v1/portal/work/bulk", jsonBody(t, map[string]any{"items": []any{
		map[string]any{"ref": real, "state": "todo"}, map[string]any{"ref": "kp_not_there", "state": "todo"},
	}}))
	turned := rows(t, none, "refused")
	if status != http.StatusOK || len(turned) != 2 || strings.ReplaceAll(asString(turned[0]["reason"]), real, "X") != strings.ReplaceAll(asString(turned[1]["reason"]), "kp_not_there", "X") {
		t.Errorf("somebody on no team: %d %v", status, none)
	}
	// Changed since it was read: refused, and left as it is.
	stale := asMap(sent[0])
	status, late := last.peer.rest(http.MethodPost, "/api/v1/portal/work/bulk", jsonBody(t, map[string]any{"items": []any{map[string]any{"ref": stale["ref"], "base_version": stale["base_version"], "assignee": ""}}}))
	if status != http.StatusOK || len(rows(t, late, "items")) != 0 || len(rows(t, late, "refused")) != 1 {
		t.Errorf("a change made from an old page: %d %v", status, late)
	}
}

// TestIssue3709_EachViewAnswersInTwoSecondsAtScale: with 300 projects and 20,000
// work items, My work, the two summaries, All work and a search of it each
// answer in under two seconds.
func TestIssue3709_EachViewAnswersInTwoSecondsAtScale(t *testing.T) {
	admin := connect(t)
	seedScale3709(t)
	for view, path := range map[string]string{
		"My work":             "/api/v1/portal/work/list?f.person=me&group=due&sort=due&per_page=100&" + open3709,
		"Summary by person":   "/api/v1/portal/work/summary?by=person&closed_in=14d",
		"Summary by project":  "/api/v1/portal/work/summary?by=project&closed_in=14d",
		"All work":            "/api/v1/portal/work/list?group=person&sort=due&per_page=100&" + open3709,
		"All work, by change": "/api/v1/portal/work/list?group=project&sort=-changed&per_page=100&" + open3709,
		"All work, a search":  "/api/v1/portal/work/list?q=scale+delivery&sort=title&per_page=100&" + open3709,
	} {
		var out map[string]any
		testdb.Within(t, 2*time.Second, view, func() error { out = admin.got(path); return nil })
		if view == "All work" && number2588(out["total"]) < 15000 {
			t.Errorf("%s has %v items; the seed is not there", view, out["total"])
		}
	}
}

// TestIssue3709_TheOldAddressAndHomeLeadToTheNewPage: in the browser, the Inbox's
// old My work address and Home's My work lead to Work, and the bar shows what is
// overdue or due today.
func TestIssue3709_TheOldAddressAndHomeLeadToTheNewPage(t *testing.T) {
	admin := connect(t)
	me := newKeyed2907(t, admin, newPersona2290(t, admin, "3709", nil), "3709")
	w := newWork3259(t, "Browser")
	w.member(t, me.email, "member")
	w.item(t, map[string]any{"title": "Order the tills", "assignee": me.email, "due": day3261(-2)})
	w.item(t, map[string]any{"title": "Collect ideas", "assignee": me.email})
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/work/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "WORK_BASE_URL="+baseURL(), "WORK_API_KEY="+me.key)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser cases failed: %v", err)
	}
}

// scale3709 is 300 projects, a third of them in another, with 20,000 work items
// of 80 people, a quarter closed and a third without a due date. They are written
// to the database: making them through the platform takes most of an hour.
var scale3709 = []string{
	`INSERT INTO projects (id, name, created_by, parent_id) SELECT 'acc3709_' || i, 'Acceptance scale ' || i, 'acceptance', CASE WHEN i % 3 = 0 THEN 'acc3709_' || i - 1 END FROM generate_series(1, 300) i`,
	`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind, created_by)
	 SELECT 'acc3709w' || i, 'Scale item ' || i, 'What to do about delivery ' || i || '.', 'acc3709_' || i % 300 + 1, 'work_item', 'acceptance' FROM generate_series(1, 20000) i`,
	`INSERT INTO project_work (page_id, project_id, kind, number, epic_id, rank)
	 SELECT 'acc3709w' || i, 'acc3709_' || i % 300 + 1, 'work_item', i + 10, (SELECT e.page_id FROM project_work e WHERE e.project_id = 'acc3709_' || i % 300 + 1 AND e.kind = 'epic' LIMIT 1), i FROM generate_series(1, 20000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, set_at)
	 SELECT 'acc3709s' || i, 'knowledge_page', 'acc3709w' || i, 'atr_work_state', (ARRAY['ato_work_backlog', 'ato_work_todo', 'ato_work_blocked', 'ato_work_closed'])[i % 4 + 1], NOW() - i % 60 * INTERVAL '1 day' FROM generate_series(1, 20000) i`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'acc3709a' || i, 'knowledge_page', 'acc3709w' || i, 'atr_work_assignee', CASE WHEN i % 81 = 1 THEN 'admin@example.com' ELSE 'acc3709-' || i % 81 || '@example.com' END FROM generate_series(1, 20000) i WHERE i % 81 > 0`,
	`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
	 SELECT 'acc3709d' || i, 'knowledge_page', 'acc3709w' || i, 'atr_work_due', to_char(NOW() + (i % 90 - 30) * INTERVAL '1 day', 'YYYY-MM-DD') FROM generate_series(1, 20000) i WHERE i % 3 > 0`,
}

// seedScale3709 writes scale3709, which goes when the test ends.
func seedScale3709(t *testing.T) {
	t.Helper()
	db := devDB(t)
	t.Cleanup(func() {
		for _, stmt := range []string{
			`DELETE FROM item_attribute_values WHERE item_id LIKE 'acc3709w%'`,
			`DELETE FROM portal_knowledge_pages WHERE id LIKE 'acc3709w%'`,
			`DELETE FROM projects WHERE id LIKE 'acc3709\_%' AND parent_id IS NOT NULL`,
			`DELETE FROM projects WHERE id LIKE 'acc3709\_%'`,
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Errorf("removing the seeded work: %v", err)
			}
		}
	})
	for _, stmt := range scale3709 {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seeding the work: %v", err)
		}
	}
	recounted(t, db, "projects, portal_knowledge_pages, project_work, item_attribute_values")
}

// recounted has the database count tables again after a test wrote thousands of
// rows to them. A running database does so by itself within about a minute;
// until then it plans for the few rows it knew, and a read is timed at twice
// what it takes.
func recounted(t *testing.T, db *sql.DB, tables string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), "ANALYZE "+tables); err != nil {
		t.Fatalf("counting %s again: %v", tables, err)
	}
}
