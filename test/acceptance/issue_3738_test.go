//go:build integration

package acceptance

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3738: when what is recorded reaches a percentage of a budget or
// goal, the Leads of the project and the assignee or owner find it in their
// Inbox, and by email as they choose under Settings > Emails. An administrator
// chooses the percentages with the budget under Settings > Logbooks.
//
// Wire forms: the admin route takes the logbook as a JSON object whose budget is
// an object with tell an array of integers, sent and left out, or null;
// notification-prefs takes categories as an object of strings; log_add's values
// is sent as an object and entries as an array and as a string of JSON.

// told3738 is a logbook of hours compared with an attribute.
type told3738 struct {
	group, log string
	saved      map[string]any
	budget     map[string]any
}

// newTold3738 defines a logbook with one field and connects it with an attribute of
// every epic and work item, and of projects.
func newTold3738(t *testing.T, admin *client, field, attribute map[string]any, tell ...int) told3738 {
	t.Helper()
	of := map[string]any{"label": "Budget", "type": field["type"]}
	maps.Copy(of, attribute)
	group := group3711(t, admin, "Plans", kinds3711{kinds: []string{"project", "epic", "work_item"}, epic: true, all: true}, of)
	made := log3712(t, admin, spec3712{label: "Record", fields: []any{field}})
	b := told3738{group: group, log: asString(made["key"])}
	b.budget = map[string]any{"field": at3712(made, "fields", 0, "key"), "attribute": group + "." + strings.ToLower(asString(of["label"]))}
	if len(tell) > 0 {
		b.budget["tell"] = tell
	}
	b.saved = connect3713(t, admin, made, b.budget)
	return b
}

var hours3738 = map[string]any{"label": "Hours", "type": "duration"}

// set gives the project, an epic or a work item of w a budget.
func (b told3738) set(t *testing.T, w *work3259, command, ref string, value any) {
	t.Helper()
	key := strings.TrimPrefix(asString(b.budget["attribute"]), b.group+".")
	args := map[string]any{"attributes": map[string]any{b.group: map[string]any{key: value}}}
	if ref != "" {
		args["ref"] = ref
	} else {
		args["add_group"] = b.group
	}
	w.do(t, command, args)
}

// add records one entry on a work item in the portal.
func (b told3738) add(t *testing.T, c *client, id string, value any) {
	t.Helper()
	add3712(t, c, http.StatusCreated, on3712("work_item", id, b.log, map[string]any{asString(b.budget["field"]): value}, map[string]any{"key": unique1579()}))
}

// inbox3738 is what a person's Inbox says of a budget with some text in it, a
// notice a line, the oldest first.
func inbox3738(t *testing.T, c *client, with string) []string {
	t.Helper()
	out := []string{}
	for _, r := range asList(portal3712(t, c, "/notifications/list?f.category=budget&per_page=200&q="+url.QueryEscape(with))["items"]) {
		out = append(out, asString(r["subject"])+" | "+asString(r["excerpt"]))
	}
	slices.Reverse(out)
	return out
}

// awaitTold3738 waits until a person's Inbox says want about a budget, and that
// alone.
func awaitTold3738(t *testing.T, c *client, who, with string, want ...string) {
	t.Helper()
	waitFor(t, who+"'s Inbox about "+with, func() (bool, string) {
		got := inbox3738(t, c, with)
		return slices.Equal(got, want), strings.Join(got, "; ")
	})
}

// TestIssue3738_EachLeadAndTheAssigneeAreToldOnce covers criterion 1: an entry
// past 80% tells the Lead and the assignee once, with two entries at the same
// moment on two replicas; the notice opens the item, and is emailed. An entry past
// the budget is recorded.
func TestIssue3738_EachLeadAndTheAssigneeAreToldOnce(t *testing.T) {
	admin := connect(t)
	b := newTold3738(t, admin, hours3738, nil)
	if tell := asJSON(at3712(b.saved, "budget", "tell")); tell != "[80,100]" {
		t.Errorf("a new budget tells at %s", tell)
	}
	w := newWork3711(t, "Website care")
	it := w.item(t, map[string]any{"title": "Send the survey", "assignee": emailPeer2892})
	id, ref := asString(it["id"]), asString(it["reference"])
	b.set(t, w, "work_update", ref, "10h")
	var both sync.WaitGroup
	for _, r := range replicas(t) {
		c := connectAt(t, r.base, keyPeer2892)
		both.Go(func() {
			if status, out := c.rest(http.MethodPost, "/api/v1/portal/log-entries", jsonBody(t, map[string]any{"again": true, "entries": []any{on3712("work_item", id, b.log, map[string]any{"hours": "4h"})}})); status != http.StatusCreated {
				t.Errorf("recording on %s: %d %v", r.name, status, out)
			}
		})
	}
	both.Wait()
	if len(replicas(t)) == 1 {
		b.add(t, w.peer, id, "4h")
	}
	eighty := ref + " has used 80% of its hours budget | 8h of 10h, 2h left. Send the survey"
	awaitTold3738(t, w.lead, "the Lead", ref, eighty)
	awaitTold3738(t, w.peer, "the assignee", ref, eighty)
	b.add(t, w.peer, id, "30m")
	b.add(t, w.peer, id, "2h")
	full := ref + " has used 100% of its hours budget | 10h 30m of 10h. Send the survey"
	awaitTold3738(t, w.lead, "the Lead", ref, eighty, full)
	awaitTold3738(t, w.peer, "the assignee", ref, eighty, full)
	for _, r := range asList(portal3712(t, w.peer, "/notifications/list?f.category=budget&q="+ref)["items"]) {
		if link := asString(r["link"]); !strings.HasSuffix(link, "/projects/"+w.id+"/work/"+ref) {
			t.Errorf("the notice opens %s", link)
		}
	}
	waitFor(t, "two emails to the assignee", func() (bool, string) {
		mails := mailsWith2906(t, emailPeer2892, ref+" has used")
		return len(mails) == 2 && slices.ContainsFunc(mails, func(m mail2743) bool { return strings.Contains(m.text, "8h of 10h, 2h left") }), asJSON(len(mails))
	})
	if n := len(asList(tool3712(w.peer, "log_list", map[string]any{"project": w.id, "ref": ref})["entries"])); n != 4 {
		t.Errorf("%d entries, want 4: one past the budget is recorded", n)
	}
}

// TestIssue3738_AHigherBudgetStartsAgain covers criterion 2: a higher budget and
// fewer hours take back what was told, and it is told the next time.
func TestIssue3738_AHigherBudgetStartsAgain(t *testing.T) {
	admin := connect(t)
	b := newTold3738(t, admin, hours3738, nil)
	w := newWork3711(t, "Fit out")
	it := w.item(t, map[string]any{"title": "Fit the shelves"})
	id, ref := asString(it["id"]), asString(it["reference"])
	b.set(t, w, "work_update", ref, "10h")
	b.add(t, w.peer, id, "8h")
	says := func(figures string) string {
		return ref + " has used 80% of its hours budget | " + figures + " left. Fit the shelves"
	}
	awaitTold3738(t, w.lead, "the Lead", ref, says("8h of 10h, 2h"))
	b.set(t, w, "work_update", ref, "20h")
	b.add(t, w.peer, id, "8h")
	awaitTold3738(t, w.lead, "the Lead", ref, says("8h of 10h, 2h"), says("16h of 20h, 4h"))

	entry := asString(at3712(portal3712(t, w.peer, "/log-entries?kind=work_item&id="+id), "entries", 0, "id"))
	ask3711(t, w.peer, http.StatusOK, http.MethodDelete, "/log-entries/"+entry, nil)
	// The platform looks once what is going on has ended, so the hours are to be
	// fewer for that long.
	waitFor(t, "what was told is taken back", func() (bool, string) {
		n := 0
		err := devDB(t).QueryRowContext(t.Context(), `SELECT COUNT(*) FROM project_budget_told WHERE item_id = $1 AND percent > 0`, id).Scan(&n)
		return err == nil && n == 0, asJSON(n)
	})
	b.add(t, w.peer, id, "8h")
	awaitTold3738(t, w.lead, "the Lead", ref, says("8h of 10h, 2h"), says("16h of 20h, 4h"), says("16h of 20h, 4h"))
	if got := inbox3738(t, w.peer, ref); len(got) != 0 {
		t.Errorf("a Member it is not assigned to is told %v", got)
	}
}

// TestIssue3738_EachBudgetAboveTellsItsOwnPeople covers criterion 3: an entry
// counts in the item, its epic, its project and the project above, and the people
// of each are told of their own budget; a work item that goes to another epic
// counts there.
func TestIssue3738_EachBudgetAboveTellsItsOwnPeople(t *testing.T) {
	admin := connect(t)
	b := newTold3738(t, admin, hours3738, nil)
	w := newWork3711(t, "Client")
	sub := &work3259{id: project2892(t, w.lead, "Client website", w.id), admin: w.admin, lead: w.lead, peer: w.peer, outside: w.outside}
	first, second := sub.do(t, "epic_create", map[string]any{"title": "Launch " + unique1579()}), sub.do(t, "epic_create", map[string]any{"title": "After " + unique1579(), "owner": emailPeer2892})
	it := sub.item(t, map[string]any{"title": "Write the text", "epic": first["reference"]})
	id, ref := asString(it["id"]), asString(it["reference"])
	b.set(t, w, "update", "", "10h")
	b.set(t, sub, "update", "", "20h")
	b.set(t, sub, "epic_update", asString(second["reference"]), "10h")
	b.add(t, w.peer, id, "8h")
	name := asString(at3712(w.do(t, "get", nil), "name"))
	awaitTold3738(t, w.lead, "the Lead", name, name+" has used 80% of its hours budget | 8h of 10h, 2h left")
	title := asString(second["title"])
	if got := inbox3738(t, w.peer, title); len(got) != 0 {
		t.Errorf("before the item is in the epic, its owner is told %v", got)
	}
	sub.do(t, "work_update", map[string]any{"ref": ref, "epic": second["reference"]})
	of := "The epic " + title + " has used 80% of its hours budget | 8h of 10h, 2h left"
	awaitTold3738(t, w.peer, "the owner of the epic", title, of)
	awaitTold3738(t, w.lead, "the Lead", title, of)
	if got := inbox3738(t, w.peer, name); len(got) != 0 {
		t.Errorf("the owner of the epic is told of the project's budget: %v", got)
	}
}

// TestIssue3738_NobodyIsToldWhatTheyMayNotRead covers criterion 4: an assignee
// who may not read the budget gets no notice, no email and no count, and what
// somebody was told is gone once they do not read it or do not open the item; the
// audit log names the budget and the percentage, and no amount.
func TestIssue3738_NobodyIsToldWhatTheyMayNotRead(t *testing.T) {
	admin := connect(t)
	money := map[string]any{"label": "Spent", "type": "money", "currency": "USD"}
	b := newTold3738(t, admin, money, map[string]any{"currency": "USD", "visibility": "managers"})
	open := newTold3738(t, admin, hours3738, nil)
	w := newWork3711(t, "Payroll")
	it := w.item(t, map[string]any{"title": "Pay the invoice", "assignee": emailPeer2892})
	id, ref := asString(it["id"]), asString(it["reference"])
	usd := func(amount string) map[string]any { return map[string]any{"amount": amount, "currency": "USD"} }
	b.set(t, w, "work_update", ref, usd("413.37"))
	// Other notices reach them meanwhile, so what is counted is compared with
	// what is listed, which has none of this budget.
	counted := func(when string) {
		t.Helper()
		if got := inbox3738(t, w.peer, ref); len(got) != 0 {
			t.Errorf("%s, the assignee is told %v", when, got)
		}
		eventually(t, when+", the number of notices not read is that of the list", func() bool {
			return portal3712(t, w.peer, "/notifications/unread-count")["unread"] == portal3712(t, w.peer, "/notifications/list?f.unread=yes")["total"]
		})
	}
	b.add(t, w.peer, id, usd("400"))
	awaitTold3738(t, w.lead, "the Lead", ref, ref+" has used 80% of its spent budget | 400.00 USD of 413.37 USD, 13.37 USD left. Pay the invoice")
	db := devDB(t)
	n := 0
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM notifications WHERE recipient = $1 AND payload::text LIKE '%' || $2 || '%'`, emailPeer2892, "413.37").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if mails := mailsWith2906(t, emailPeer2892, ref+" has used"); n != 0 || len(mails) != 0 {
		t.Errorf("for the assignee there are %d notices and %d emails", n, len(mails))
	}
	counted("with a budget for Leads")
	eventually(t, "the audit log says that people were told", func() bool {
		err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM audit_logs WHERE parameters::jsonb->>'action' = 'tell_budget' AND parameters::text LIKE '%' || $1 || '%' AND parameters::jsonb->>'percent' = '80'`, b.log).Scan(&n)
		return err == nil && n == 1
	})
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM audit_logs a WHERE parameters::jsonb->>'action' = 'tell_budget' AND (a::text LIKE '%413.37%' OR a::text LIKE '%400.00%')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d audit rows hold an amount (%v)", n, err)
	}

	// What they could read then, and cannot now.
	open.set(t, w, "work_update", ref, "10h")
	open.add(t, w.peer, id, "9h")
	hours := ref + " has used 80% of its hours budget | 9h of 10h, 1h left. Pay the invoice"
	awaitTold3738(t, w.peer, "the assignee", ref, hours)
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	counted("off the team")
	w.member(t, emailPeer2892, "member")
	awaitTold3738(t, w.peer, "back on the team", ref, hours)
}

// TestIssue3738_AnImportTellsOnce covers criterion 5: 5,000 entries that are
// brought in, 50 at a time, tell a person once of each budget, the higher
// percentage of the two they pass.
func TestIssue3738_AnImportTellsOnce(t *testing.T) {
	admin := connect(t)
	b := newTold3738(t, admin, hours3738, nil)
	w := newWork3711(t, "Time from before")
	it := w.item(t, map[string]any{"title": "Everything so far", "assignee": emailPeer2892})
	id, ref := asString(it["id"]), asString(it["reference"])
	b.set(t, w, "work_update", ref, "60h")
	b.set(t, w, "update", "", "80h")
	mark := unique1579()
	for batch := range 100 {
		entries := make([]any, 50)
		for i := range entries {
			entries[i] = map[string]any{"key": mark + "-" + asJSON(batch*50+i), "values": map[string]any{"hours": "1m"}}
		}
		sent := map[string]any{"project": w.id, "ref": ref, "log": b.log, "entries": entries}
		if batch%2 == 1 {
			sent["entries"] = asJSON(entries)
		}
		tool3712(w.lead, "log_add", sent)
	}
	if _, n := totals3712(t, w.lead, "work_item", id, b.log); n != 5000 {
		t.Fatalf("%v entries", n)
	}
	name := asString(at3712(w.do(t, "get", nil), "name"))
	item := ref + " has used 100% of its hours budget | 83h 20m of 60h. Everything so far"
	awaitTold3738(t, w.peer, "the assignee", ref, item)
	awaitTold3738(t, w.lead, "the Lead", ref, item)
	awaitTold3738(t, w.lead, "the Lead", name, name+" has used 100% of its hours budget | 83h 20m of 80h")
}

// TestIssue3738_APersonAndAnAdministratorChoose: an administrator chooses the
// percentages and a person whether it is emailed; an attribute that is a goal is
// told as one.
func TestIssue3738_APersonAndAnAdministratorChoose(t *testing.T) {
	admin := connect(t)
	b := newTold3738(t, admin, map[string]any{"label": "Answers", "type": "whole_number"}, map[string]any{"label": "Goal"}, 100, 50)
	if tell := asJSON(at3712(b.saved, "budget", "tell")); tell != "[50,100]" {
		t.Errorf("it tells at %s", tell)
	}
	w := newWork3711(t, "Customer survey")
	it := w.item(t, map[string]any{"title": "Ask the customers", "assignee": emailPeer2892})
	id, ref := asString(it["id"]), asString(it["reference"])
	was := asMap(portal3712(t, w.peer, "/notification-prefs")["categories"])
	if was["budget"] == nil {
		t.Fatalf("there is no choice for budgets: %v", was)
	}
	choose := func(mode any) {
		ask3711(t, w.peer, http.StatusOK, http.MethodPut, "/notification-prefs", map[string]any{"categories": map[string]any{"budget": mode}})
	}
	choose("off")
	t.Cleanup(func() { choose(was["budget"]) })
	b.set(t, w, "work_update", ref, 500)
	b.add(t, w.peer, id, 300)
	says := ref + " has reached 50% of its goal for answers | 300 of 500, 200 left. Ask the customers"
	awaitTold3738(t, w.peer, "the assignee", ref, says)
	waitFor(t, "the Lead's email", func() (bool, string) {
		return len(mailsWith2906(t, "asset.owner@example.com", ref+" has reached")) == 1, "none"
	})
	if n := len(mailsWith2906(t, emailPeer2892, ref+" has reached")); n != 0 {
		t.Errorf("%d emails to somebody who turned them off", n)
	}
	budget := maps.Clone(b.budget)
	budget["tell"] = []int{101}
	sent := map[string]any{"budget": budget}
	for _, k := range []string{"label", "description", "on", "every_project", "others", "fields"} {
		sent[k] = b.saved[k]
	}
	path := "/api/v1/admin/logs/" + b.log
	if status, out := admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"log": sent, "new": true})); status != http.StatusBadRequest {
		t.Errorf("a percentage of 101: %d %v", status, out)
	}
	if status, out := w.lead.rest(http.MethodPut, path, jsonBody(t, map[string]any{"log": sent, "new": true})); status != http.StatusForbidden {
		t.Errorf("a Lead who is no administrator: %d %v", status, out)
	}
	delete(budget, "tell")
	if status, out := admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"log": sent, "new": true})); status != http.StatusOK || asJSON(at3712(out, "budget", "tell")) != "[50,100]" {
		t.Errorf("saved without them: %d %v", status, out)
	}
}
