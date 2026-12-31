//go:build integration

package acceptance

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3713: a budget and what is used of it. An administrator
// connects a field of a logbook with an attribute under Settings > Logbooks; the budget
// of a project, an epic or a work item is then shown with what its entries use,
// on its page, on the board's cards and in the lists, and by an assistant.
//
// Wire forms: the admin route takes the logbook as a JSON object with its budget as
// an object ({field, attribute}) and as null; the budget itself is an attribute,
// set through the portal's JSON objects and manage_project's attributes as an
// object; manage_project's log_add takes values as an object, and logs takes ref
// and project as strings.

// budget3713 is a group with an attribute for each kind of budget, and a logbook
// connected with one of them.
type budget3713 struct {
	group, log string
	saved      map[string]any
}

// connected3713 defines a group on every epic and work item and on projects,
// with an attribute called Budget, and connects a new logbook's field with it.
func connected3713(t *testing.T, admin *client, field map[string]any, budget ...map[string]any) budget3713 {
	t.Helper()
	attribute := map[string]any{"label": "Budget", "type": field["type"]}
	for _, b := range budget {
		maps.Copy(attribute, b)
	}
	group := group3711(t, admin, "Planning", kinds3711{kinds: []string{"project", "epic", "work_item"}, epic: true, all: true}, attribute)
	made := log3712(t, admin, spec3712{label: "Spent", fields: []any{field}})
	return budget3713{group: group, log: asString(made["key"]), saved: connect3713(t, admin, made, map[string]any{"field": "used", "attribute": group + ".budget"})}
}

// connect3713 saves a logbook again with its budget, null for none.
func connect3713(t *testing.T, admin *client, log map[string]any, budget any) map[string]any {
	t.Helper()
	sent := map[string]any{"budget": budget}
	for _, k := range []string{"label", "description", "on", "every_project", "others", "fields"} {
		sent[k] = log[k]
	}
	status, got := admin.rest(http.MethodPut, "/api/v1/admin/logs/"+asString(log["key"]), jsonBody(t, map[string]any{"log": sent, "new": true}))
	if status != http.StatusOK || (budget != nil) != (got["budget"] != nil) {
		t.Fatalf("connecting the logbook: %d %v", status, got)
	}
	return got
}

// set3713 gives a project, an epic or a work item a budget.
func (b budget3713) set(t *testing.T, w *work3259, kind string, it map[string]any, value any) {
	t.Helper()
	args := map[string]any{"attributes": map[string]any{b.group: map[string]any{"budget": value}}}
	switch kind {
	case "project":
		w.do(t, "update", map[string]any{"attributes": args["attributes"], "add_group": b.group})
	case "epic":
		args["ref"] = it["reference"]
		w.do(t, "epic_update", args)
	default:
		args["ref"] = it["reference"]
		w.do(t, "work_update", args)
	}
}

// of is a budget as c's portal shows it: what there is, what is used, and what
// is left or over, and "" for none.
func (b budget3713) of(t *testing.T, c *client, kind, id string) string {
	t.Helper()
	return said3713(portal3712(t, c, "/logged?kind="+kind+"&id="+id)["logs"], b.log)
}

func said3713(logs any, log string) string {
	budget := asMap(logged3712(logs, log)["budget"])
	if budget == nil {
		return ""
	}
	out := asString(at3712(budget, "used", "text")) + " of " + asString(at3712(budget, "budget", "text"))
	if over := at3712(budget, "over", "text"); over != nil {
		return out + ", " + asString(over) + " over"
	}
	return out + ", " + asString(at3712(budget, "left", "text")) + " left"
}

var hours3713 = map[string]any{"label": "Used", "type": "duration"}

// TestIssue3713_UsedAndLeftAreRightEverywhere covers criteria 1, 2 and 3: what
// is used and left on a work item, an epic, a project and the project above, a
// budget that is overrun, and an item that goes to another epic.
func TestIssue3713_UsedAndLeftAreRightEverywhere(t *testing.T) {
	admin := connect(t)
	b := connected3713(t, admin, hours3713)
	w := newWork3711(t, "Client")
	sub := &work3259{id: project2892(t, w.lead, "Client website", w.id), admin: w.admin, lead: w.lead, peer: w.peer, outside: w.outside}
	launch, after := sub.do(t, "epic_create", map[string]any{"title": "Launch"}), sub.do(t, "epic_create", map[string]any{"title": "After"})
	it := sub.item(t, map[string]any{"title": "Write the text", "epic": launch["reference"]})
	id, eid := asString(it["id"]), asString(launch["id"])
	b.set(t, w, "project", nil, "10h")
	b.set(t, sub, "project", nil, "8h")
	b.set(t, sub, "epic", launch, "4h")
	b.set(t, sub, "work_item", it, "2h")
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, b.log, map[string]any{"used": "1h 30m"}))
	want := func(when string, of map[[2]string]string) {
		t.Helper()
		for at, says := range of {
			if got := b.of(t, w.peer, at[0], at[1]); got != says {
				t.Errorf("%s, %s: %s, want %s", when, at[0], got, says)
			}
		}
	}
	want("recorded", map[[2]string]string{
		{"work_item", id}: "1h 30m of 2h, 30m left", {"epic", eid}: "1h 30m of 4h, 2h 30m left",
		{"project", sub.id}: "1h 30m of 8h, 6h 30m left", {"project", w.id}: "1h 30m of 10h, 8h 30m left",
	})
	if out := portal3712(t, w.peer, "/logged?kind=epic&id="+eid); at3712(logged3712(out["logs"], b.log), "budget", "given_out", "text") != "2h" {
		t.Errorf("the budgets of the epic's items add up to %v", out)
	}

	// A budget is a guide: recording goes on past it, and it says by how much.
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, b.log, map[string]any{"used": "1h"}))
	want("overrun", map[[2]string]string{{"work_item", id}: "2h 30m of 2h, 30m over"})
	told := tool3712(w.peer, "logs", map[string]any{"ref": it["reference"], "project": sub.id})
	if got := said3713(at3712(told, "on", "logs"), b.log); got != "2h 30m of 2h, 30m over" {
		t.Errorf("an assistant is told %s", got)
	}
	for _, row := range rows3187(t, portal3712(t, w.peer, "/projects/"+sub.id+"/work/list"), "items") {
		if got := said3713(row["logged"], b.log); row["id"] == id && got != "2h 30m of 2h, 30m over" {
			t.Errorf("the list of work shows %s", got)
		}
	}
	if board := asJSON(portal3712(t, w.peer, "/projects/"+sub.id+"/work")); !strings.Contains(board, `"over":{`) {
		t.Errorf("the board's card does not say it is over: %s", board)
	}

	sub.do(t, "work_update", map[string]any{"ref": it["reference"], "epic": after["reference"]})
	b.set(t, sub, "epic", after, "3h")
	want("moved to another epic", map[[2]string]string{
		{"epic", eid}: "0m of 4h, 4h left", {"epic", asString(after["id"])}: "2h 30m of 3h, 30m left", {"project", sub.id}: "2h 30m of 8h, 5h 30m left",
	})
}

// TestIssue3713_ALeadsOnlyBudgetIsNotTold covers criterion 4: a Member finds no
// budget, nor what is used or over of it, in the portal or through the tool.
func TestIssue3713_ALeadsOnlyBudgetIsNotTold(t *testing.T) {
	admin := connect(t)
	b := connected3713(t, admin, map[string]any{"label": "Used", "type": "money", "currency": "USD"}, map[string]any{"currency": "USD", "visibility": "managers"})
	w := newWork3711(t, "Fit out")
	it := w.item(t, map[string]any{"title": "Buy the shelves"})
	id := asString(it["id"])
	b.set(t, w, "work_item", it, map[string]any{"amount": "413.37", "currency": "USD"})
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, b.log, map[string]any{"used": map[string]any{"amount": 1000, "currency": "USD"}}))
	if got := b.of(t, w.lead, "work_item", id); got != "1000.00 USD of 413.37 USD, 586.63 USD over" {
		t.Errorf("a Lead is shown %s", got)
	}
	// Three digits before a decimal point are in no name, id or time.
	for where, v := range map[string]any{
		"the item": portal3712(t, w.peer, "/logged?kind=work_item&id="+id), "the list": portal3712(t, w.peer, "/projects/"+w.id+"/work/list"),
		"the board": portal3712(t, w.peer, "/projects/"+w.id+"/work"), "the work page": portal3712(t, w.peer, "/projects/"+w.id+"/work/"+asString(it["reference"])),
		"the logs": portal3712(t, w.peer, "/logs"), "the entries": portal3712(t, w.peer, "/log-entries?kind=work_item&id="+id),
		"the tool": tool3712(w.peer, "logs", map[string]any{"ref": it["reference"], "project": w.id}), "work_get": w.get(t, w.peer, asString(it["reference"])),
	} {
		if text := asJSON(v); strings.Contains(text, "413.37") || strings.Contains(text, "586.63") || strings.Contains(text, b.group+".budget") {
			t.Errorf("%s tells a Member of the budget: %s", where, text)
		}
	}
}

// TestIssue3713_AnAttributeThatIsThereIsConnected covers criterion 5: a budget
// kept in an attribute before there were logs is shown as soon as it is
// connected, its later changes say what it was, and disconnecting loses nothing.
func TestIssue3713_AnAttributeThatIsThereIsConnected(t *testing.T) {
	admin := connect(t)
	group := group3711(t, admin, "Estimates", kinds3711{kinds: []string{"work_item"}, all: true}, map[string]any{"label": "Budget", "type": "duration"})
	made := log3712(t, admin, spec3712{label: "Hours", fields: []any{hours3713, field3712("Cost", "money")}})
	b := budget3713{group: group, log: asString(made["key"])}
	w := newWork3711(t, "Tills")
	it := w.item(t, map[string]any{"title": "Order the tills"})
	id, ref := asString(it["id"]), asString(it["reference"])
	b.set(t, w, "work_item", it, "5h")
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, b.log, map[string]any{"used": "2h"}))
	if got := b.of(t, w.peer, "work_item", id); got != "" {
		t.Errorf("before it is connected: %s", got)
	}
	offered := asJSON(admin.got("/api/v1/admin/logs")["connectable"])
	if !strings.Contains(offered, group+".budget") {
		t.Errorf("the attribute is not offered: %s", offered)
	}
	// An amount of money is not compared with a length of time.
	status, got := admin.rest(http.MethodPut, "/api/v1/admin/logs/"+b.log, jsonBody(t, map[string]any{"new": true, "log": map[string]any{
		"label": made["label"], "on": made["on"], "every_project": true, "others": "leads", "fields": made["fields"], "budget": map[string]any{"field": "cost", "attribute": group + ".budget"},
	}}))
	if status != http.StatusBadRequest {
		t.Errorf("money compared with hours: %d %v", status, got)
	}
	saved := connect3713(t, admin, made, map[string]any{"field": "used", "attribute": group + ".budget"})
	if got := b.of(t, w.peer, "work_item", id); got != "2h of 5h, 3h left" {
		t.Errorf("connected: %s", got)
	}
	b.set(t, w, "work_item", it, "6h")
	item := asMap(portal3712(t, w.peer, "/projects/"+w.id+"/work/"+ref)["work_item"])
	if !slices.ContainsFunc(asList(item["history"]), func(h map[string]any) bool { return h["before"] == "5h" && h["after"] == "6h" }) {
		t.Errorf("the history does not say what the budget was: %v", item["history"])
	}
	connect3713(t, admin, saved, nil)
	if got := b.of(t, w.peer, "work_item", id); got != "" {
		t.Errorf("disconnected: %s", got)
	}
	if got := values3156(groupOf3156(w.get(t, w.peer, ref), group)); !slices.Equal(got["budget"], []string{"6h"}) {
		t.Errorf("disconnected, the attribute holds %v", got)
	}
}
