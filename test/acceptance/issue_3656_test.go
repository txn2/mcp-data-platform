//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"
)

// Acceptance for #3656: My work on Home reads the open work given to a person, late work
// first and work without a due date last, as its settings ask.
//
// Wire forms: GET /api/v1/portal/work/list takes sort, per_page and repeated f.person,
// f.state, f.due and f.project in the query; PATCH .../work/{ref} takes a JSON object of
// strings.

func TestIssue3656_MyOpenWorkInTheOrderOfItsDays(t *testing.T) {
	w, other := newWork3259(t, "Shop"), newWork3259(t, "Books")
	w.member(t, emailPeer2892, "member")
	other.member(t, emailPeer2892, "member")
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	ref := func(p *work3259, title, due string) string {
		args := map[string]any{"title": title, "assignee": emailPeer2892}
		if due != "" {
			args["due"] = due
		}
		return asString(p.item(t, args)["reference"])
	}
	none, later, week := ref(w, "Collect ideas", ""), ref(w, "Plan the photo day", day(20)), ref(other, "Agree on a date", day(6))
	now, late, latest := ref(w, "Send the form", day(0)), ref(w, "Order the shelves", day(-2)), ref(other, "Check the invoices", day(-9))
	w.item(t, map[string]any{"title": "Nobody has it", "due": day(0)})

	list := func(c *client, q url.Values) []string {
		t.Helper()
		q["f.person"], q["f.state"], q["sort"] = []string{"me"}, []string{"backlog", "todo", "blocked"}, []string{"due"}
		out := []string{}
		for _, row := range rows(t, c.got("/api/v1/portal/work/list?"+q.Encode()), "items") {
			out = append(out, asString(row["reference"]))
		}
		return out
	}
	both := []string{w.id, other.id}
	for name, c := range map[string]struct {
		asked url.Values
		want  []string
	}{
		"overdue and today":       {url.Values{"f.due": {"late", "today"}, "f.project": both}, []string{latest, late, now}},
		"overdue and next 7 days": {url.Values{"f.due": {"late", "today", "7d"}, "f.project": both}, []string{latest, late, now, week}},
		"all open work":           {url.Values{"f.project": both}, []string{latest, late, now, week, later, none}},
		"one project":             {url.Values{"f.project": {other.id}}, []string{latest, week}},
		"at most two":             {url.Values{"f.project": both, "per_page": {"2"}}, []string{latest, late}},
	} {
		if got := list(w.peer, c.asked); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}

	// The same items as Work in the bar counts (#3709), whatever else this person has.
	due := number2588(w.peer.got("/api/v1/portal/my-work/count")["due"])
	if got := list(w.peer, url.Values{"f.due": {"late", "today"}, "per_page": {"200"}}); len(got) != due {
		t.Errorf("overdue and today lists %d, Work in the bar counts %d", len(got), due)
	}

	// A blocked item says what it waits for, and a closed one is gone.
	change := func(p *work3259, ref string, to map[string]any) {
		t.Helper()
		if status, out := p.peer.rest(http.MethodPatch, p.path("/work/"+ref), jsonBody(t, to)); status != http.StatusOK {
			t.Fatalf("%v: %d %v", to, status, out)
		}
	}
	change(w, late, map[string]any{"state": "blocked", "blocked_reason": "waiting for the tills"})
	row := named(rows(t, w.peer.got("/api/v1/portal/work/list?f.person=me&f.state=blocked&f.project="+w.id), "items"), "reference", late)
	if row == nil || row["blocked_reason"] != "waiting for the tills" || row["project_name"] == "" {
		t.Errorf("the blocked item: %v", row)
	}
	change(other, latest, map[string]any{"state": "closed", "outcome": "done"})
	if got := list(w.peer, url.Values{"f.project": both, "f.due": {"late", "today"}}); !slices.Equal(got, []string{late, now}) {
		t.Errorf("after closing one: %v", got)
	}

	// Somebody who may not open the projects gets nothing of them.
	if got := list(w.outside, url.Values{"f.project": both}); len(got) != 0 {
		t.Errorf("someone on neither team is shown %v", got)
	}
}
