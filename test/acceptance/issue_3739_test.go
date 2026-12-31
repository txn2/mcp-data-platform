//go:build integration

package acceptance

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Acceptance for #3739: reports over work items, and reports kept under a name.
// The Reports tab of Work and of a project asks, saves, shares and deletes what
// these criteria do; the widget Report of Home reads the saved report and its
// figures by the same two routes; an assistant has manage_project's report,
// reports, report_save and report_remove.
//
// What the page looks like on a phone is ui/src/components/ui/tabs.test.tsx and
// ui/src/pages/projects/reports' tests.
//
// Wire forms: GET log-report, log-report/entries and log-report.csv take
// log=work_items with states, from, to, tz and the rest of #3714's query; POST
// and PATCH reports take a JSON object whose look is an object of strings and
// whose shared is a string; manage_project's four commands take strings, saved a
// name and an id, shared and its three words, and "none" to leave a choice out;
// PUT me/home takes the widget's setting as a string.

const reports3739 = "/reports"

// department3739 is a choice of two, as an administrator defines it.
func department3739(more map[string]any) map[string]any {
	out := map[string]any{"label": "Department", "type": "choice", "options": []any{
		map[string]any{"label": "Web", "aliases": []any{}}, map[string]any{"label": "Print", "aliases": []any{}},
	}}
	maps.Copy(out, more)
	return out
}

// save3739 saves a report as c's portal does, for a name of this criterion's own.
func save3739(t *testing.T, c *client, name string, look, more map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"name": name + " " + unique1579(), "look": look}
	maps.Copy(body, more)
	made := ask3711(t, c, http.StatusCreated, http.MethodPost, reports3739, body)
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal"+reports3739+"/"+asString(made["id"]), http.NoBody) })
	return made
}

// find3739 is a saved report in what c has of them, or nil.
func find3739(all map[string]any, id any) map[string]any {
	reports := asList(all["reports"])
	if at := slices.IndexFunc(reports, func(r map[string]any) bool { return r["id"] == id }); at >= 0 {
		return reports[at]
	}
	return nil
}

func saved3739(t *testing.T, c *client, id any) map[string]any {
	t.Helper()
	return find3739(portal3712(t, c, reports3739), id)
}

// look3739 is the query a saved report's page asks with.
func look3739(look any) map[string]string {
	out := map[string]string{}
	for k, v := range asMap(look) {
		if k != "dates" {
			out[k] = asString(v)
		}
	}
	return out
}

// of3739 is a report's total for the row whose name begins with this one: a
// criterion's project has a stamp behind its name.
func of3739(r map[string]any, name string) string {
	for cell, text := range lines3714(r) {
		if cell[1] == "" && strings.HasPrefix(cell[0], name) {
			return text
		}
	}
	return ""
}

// lacks3739 is what a report that names something that is not there answers: the
// words, and which choice it is.
func lacks3739(t *testing.T, c *client, args map[string]string) (words, missing string) {
	t.Helper()
	out := ask3711(t, c, http.StatusNotFound, http.MethodGet, "/log-report?"+query3714(args), nil)
	return asString(out["detail"]), asString(out["missing"])
}

// TestIssue3739_TheReportIsTheWorkList covers criterion 1: open work items by
// department and state are as many as the Work list has with the same filters,
// each figure opens those items, and an assistant and the file have them too.
func TestIssue3739_TheReportIsTheWorkList(t *testing.T) {
	w := newWork3711(t, "Relaunch")
	key := group3711(t, w.admin, "Planning", kinds3711{kinds: []string{"work_item"}, all: true}, department3739(nil), map[string]any{"label": "Estimate", "type": "duration"})
	item := func(title, state, department, estimate string) string {
		args := map[string]any{"title": title, "state": state}
		values := map[string]any{}
		if department != "" {
			values["department"] = department
		}
		if estimate != "" {
			values["estimate"] = estimate
		}
		if state == "closed" {
			args["outcome"] = "done"
		}
		args["attributes"] = map[string]any{key: values}
		return asString(w.item(t, args)["reference"])
	}
	item("A", "todo", "Web", "1h 30m")
	item("B", "todo", "Web", "45m")
	item("C", "backlog", "Web", "")
	item("D", "todo", "Print", "2h")
	item("E", "todo", "", "")
	item("F", "closed", "Web", "8h")
	w.do(t, "work_archive", map[string]any{"ref": item("G", "closed", "Print", "")})

	asked := map[string]string{"log": "work_items", "project": w.id, "rows": "attribute:" + key + ".department", "columns": "state", "states": "open"}
	r := report3714(t, w.peer, asked)
	got := lines3714(r)
	for cell, want := range map[[2]string]string{{"Web", "To Do"}: "2", {"Web", "Backlog"}: "1", {"Print", "To Do"}: "1", {"None", "To Do"}: "1", {"Web", ""}: "3", {"", ""}: "5"} {
		if got[cell] != want {
			t.Errorf("the report has %q at %v, want %s", got[cell], cell, want)
		}
	}
	told := map[string]any{"command": "report", "report_states": "open"}
	for k, v := range asked {
		if k != "states" {
			told[k] = v
		}
	}
	if tool := lines3714(w.peer.call("manage_project", told)); !maps.Equal(tool, got) {
		t.Errorf("an assistant reads %v and the portal %v", tool, got)
	}
	if file := csv3714(t, w.peer, map[string]string{"log": "work_items", "project": w.id, "states": "open"}); len(file) != 5 {
		t.Errorf("the file has %d open items, want 5: %v", len(file), file)
	}

	// The list of Work with the same filters: the department and the state.
	state := map[string]string{"To Do": "todo", "Backlog": "backlog"}
	columns := map[string]string{}
	for _, c := range asList(r["columns_found"]) {
		columns[asString(c["key"])] = asString(c["label"])
	}
	for _, l := range asList(r["lines"]) {
		label := asString(l["label"])
		attr := key + ".department:is:" + label
		if label == "None" {
			attr = key + ".department:not_set:"
		}
		for column, cell := range asMap(l["cells"]) {
			open := maps.Clone(asked)
			open["row"], open["column"] = asString(l["key"]), column
			page := portal3712(t, w.peer, "/log-report/entries?"+query3714(open))
			q := url.Values{"f.project": {w.id}, "attr": {attr}, "f.state": {state[columns[column]]}}
			listed, whole := list3709(t, w.peer, q.Encode())
			opened := titles3709(asList(page["items"]))
			slices.SortFunc(listed, func(a, b map[string]any) int {
				return strings.Compare(asString(a["title"]), asString(b["title"]))
			})
			sorted := strings.Split(opened, "|")
			slices.Sort(sorted)
			if page["total"] != asMap(cell)["count"] || whole["total"] != page["total"] || titles3709(listed) != strings.Join(sorted, "|") {
				t.Errorf("%s, %s: the figure is %v, opens %s, and the Work list has %s", label, columns[column], cell, opened, titles3709(listed))
			}
		}
	}

	// Added up, closed ones too and archived ones never.
	sums := lines3714(report3714(t, w.peer, map[string]string{"log": "work_items", "project": w.id, "show": key + ".estimate", "rows": "attribute:" + key + ".department", "states": "any"}))
	if sums[[2]string{"Web", ""}] != "10h 15m" || sums[[2]string{"Print", ""}] != "2h" {
		t.Errorf("the estimates by department are %v", sums)
	}
	if n := report3714(t, w.peer, map[string]string{"log": "work_items", "project": w.id, "states": "closed"})["entries"]; n != 1.0 {
		t.Errorf("%v closed items, want 1: the list leaves archived ones out", n)
	}
}

// TestIssue3739_ASharedReportIsOfWhoOpensIt covers criteria 2 and 3: two readers
// of one shared report have their own figures, neither is told of a project they
// do not open, and an attribute for Leads only is refused as one that does not exist.
func TestIssue3739_ASharedReportIsOfWhoOpensIt(t *testing.T) {
	// Found by names of this run, since the reports are over every project of these people.
	website, payroll := "Website "+unique1579(), "Payroll "+unique1579()
	open := newWork3711(t, website)
	closed := &work3259{id: project2892(t, open.lead, payroll, ""), admin: open.admin, lead: open.lead, peer: open.peer, outside: open.outside}
	key := group3711(t, open.admin, "Money", kinds3711{kinds: []string{"work_item"}, all: true}, map[string]any{"label": "Agreed fee", "type": "money", "visibility": "managers"})
	open.item(t, map[string]any{"title": "Draw the page", "attributes": map[string]any{key: map[string]any{"agreed-fee": "40 USD"}}})
	closed.item(t, map[string]any{"title": "Pay the wages"})
	made := save3739(t, open.lead, "Work by project", map[string]any{"log": "work_items", "rows": "project", "dates": "all"}, map[string]any{"shared": "everyone"})

	theirs := saved3739(t, open.peer, made["id"])
	if theirs == nil || theirs["can_change"] != false || asString(at3712(theirs, "owner", "email")) != asString(at3712(made, "owner", "email")) {
		t.Fatalf("a Member of one project reads the report as %v", theirs)
	}
	mine, answer := report3714(t, open.lead, look3739(made["look"])), report3714(t, open.peer, look3739(theirs["look"]))
	told := open.peer.call("manage_project", map[string]any{"command": "report", "saved": made["id"]})
	if of3739(mine, payroll) != "1" || of3739(mine, website) != "1" {
		t.Errorf("the Lead of both reads %v", lines3714(mine))
	}
	for by, r := range map[string]map[string]any{"the portal": answer, "an assistant": told} {
		if of3739(r, website) != "1" || strings.Contains(asJSON(r), payroll) || strings.Contains(asJSON(r), closed.id) {
			t.Errorf("a Member of one is told by %s %s", by, asJSON(r))
		}
	}

	money := save3739(t, open.lead, "Fees", map[string]any{"log": "work_items", "show": key + ".agreed-fee", "rows": "project", "dates": "all", "project": open.id}, map[string]any{"shared": "project", "project": open.id})
	if got := lines3714(report3714(t, open.lead, look3739(money["look"]))); got[[2]string{"", ""}] != "40.00 USD" {
		t.Errorf("a Lead reads the fees as %v", got)
	}
	never := look3739(money["look"])
	never["show"] = key + ".never"
	hidden, which := lacks3739(t, open.peer, look3739(money["look"]))
	if none, _ := lacks3739(t, open.peer, never); hidden != none || which != "show" || strings.Contains(hidden, "fee") {
		t.Errorf("an attribute for Leads only is refused with %q (%s), and one that does not exist with %q", hidden, which, none)
	}
	hidden = refused2892(t, open.peer, map[string]any{"command": "report", "saved": money["id"]})
	if none := refused2892(t, open.peer, map[string]any{"command": "report", "saved": money["id"], "show": key + ".never"}); hidden != none {
		t.Errorf("an assistant is refused with %q, and for one that does not exist with %q", hidden, none)
	}
	if saved3739(t, open.outside, money["id"]) != nil {
		t.Errorf("a report shared with a project is listed to somebody who is not on it")
	}
	// Off the team, it is gone from what they have.
	open.member(t, emailPeer2892, "viewer")
	if saved3739(t, open.peer, money["id"]) == nil {
		t.Errorf("a Viewer does not have the report shared with the project")
	}
	open.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	if saved3739(t, open.peer, money["id"]) != nil {
		t.Errorf("a report shared with a project stays with a person who left it")
	}
}

// TestIssue3739_WhatWasDeletedIsSaid covers criterion 4: a report whose logbook,
// field or attribute is gone is still there, says which choice is missing, and is
// changed to one that is there. An attribute that has values is not deleted but
// retired, which takes it from every report too.
func TestIssue3739_WhatWasDeletedIsSaid(t *testing.T) {
	admin := connect(t)
	w := newWork3711(t, "Shop")
	w.item(t, map[string]any{"title": "Order the tills"})
	area := map[string]any{"label": "Area", "type": "choice", "options": []any{map[string]any{"label": "Front", "aliases": []any{}}}}
	status, made := admin.rest(http.MethodPost, "/api/v1/admin/logs", jsonBody(t, map[string]any{"new": true, "log": map[string]any{
		"label": "Visits " + unique1579(), "on": []any{"project"}, "every_project": true, "fields": []any{field3712("Hours", "duration"), area},
	}}))
	log := asString(made["key"])
	if status != http.StatusCreated || log == "" {
		t.Fatalf("defining the logbook: %d %v", status, made)
	}
	group := defineGroup3156(t, admin, "Planning "+unique1579(), []string{"project"}, department3739(nil))
	reports := map[string]map[string]any{
		"log":  save3739(t, w.peer, "Visits", map[string]any{"log": log, "show": "hours", "rows": "field:area", "dates": "all"}, nil),
		"rows": save3739(t, w.peer, "By department", map[string]any{"log": "work_items", "rows": "project:" + group + ".department", "dates": "all"}, nil),
	}
	for _, r := range reports {
		report3714(t, w.peer, look3739(r["look"]))
	}
	never := look3739(reports["log"]["look"])
	never["rows"] = "field:never"
	if _, missing := lacks3739(t, w.peer, never); missing != "rows" {
		t.Errorf("a field that is not there is told as %q, want rows", missing)
	}
	if status, got := admin.rest(http.MethodDelete, "/api/v1/admin/logs/"+log, http.NoBody); status != http.StatusOK {
		t.Fatalf("deleting the logbook: %d %v", status, got)
	}
	retired := department3739(map[string]any{"retired": true, "options": optionsNow3156(t, admin, group, "department")})
	if status, got := admin.rest(http.MethodPut, "/api/v1/admin/attribute-groups/"+group+"/attributes/department", jsonBody(t, retired)); status != http.StatusOK {
		t.Fatalf("retiring the attribute: %d %v", status, got)
	}
	for want, r := range reports {
		still := saved3739(t, w.peer, r["id"])
		if still == nil {
			t.Fatalf("the report %v is gone with what it is of", r["name"])
		}
		if words, missing := lacks3739(t, w.peer, look3739(still["look"])); missing != want || words == "" {
			t.Errorf("%v says %q and that %q is missing, want %s", r["name"], words, missing, want)
		}
		if told := refused2892(t, w.peer, map[string]any{"command": "report", "saved": r["id"]}); !strings.Contains(told, "("+want+")") {
			t.Errorf("an assistant is told %q", told)
		}
		changed := ask3711(t, w.peer, http.StatusOK, http.MethodPatch, reports3739+"/"+asString(r["id"]), map[string]any{"look": map[string]any{"log": "work_items", "rows": "state", "dates": "all"}})
		if got := report3714(t, w.peer, look3739(changed["look"])); got["entries"] == 0.0 {
			t.Errorf("changed, it reads %v", got)
		}
	}
}

// TestIssue3739_HomeShowsTheReportItNames covers criterion 5: the widget keeps
// which report it is of and no figure, reads it as the person does, and has
// nothing of a project they left; one that is deleted is no longer listed.
func TestIssue3739_HomeShowsTheReportItNames(t *testing.T) {
	who := person3650(t, "3739home", nil)
	w := newWork3711(t, "Counter")
	w.member(t, who.email, "member")
	w.item(t, map[string]any{"title": "Order the tills"})
	made := save3739(t, w.lead, "Counter work", map[string]any{"log": "work_items", "rows": "project", "dates": "all"}, map[string]any{"shared": "everyone"})
	setting := map[string]any{"report": made["id"]}
	status, out := save3650(t, who.c, 0, widget3650("report", 0, 4, setting))
	if status != http.StatusOK {
		t.Fatalf("putting the report on Home: %d %v", status, out)
	}
	if _, widgets := stored3650(t, who.c); len(widgets) != 1 || asJSON(widgets[0]["settings"]) != asJSON(setting) {
		t.Errorf("Home keeps %v, want which report it is and no more", widgets)
	}
	figures := func() map[[2]string]string {
		t.Helper()
		return lines3714(report3714(t, who.c, look3739(saved3739(t, who.c, made["id"])["look"])))
	}
	if got := figures(); len(got) != 2 || got[[2]string{"", ""}] != "1" {
		t.Errorf("the widget reads %v", got)
	}
	w.do(t, "remove_member", map[string]any{"email": who.email})
	if got := figures(); len(got) != 1 || got[[2]string{"", ""}] != "0" {
		t.Errorf("after they left the project the widget reads %v", got)
	}
	ask3711(t, w.lead, http.StatusOK, http.MethodDelete, reports3739+"/"+asString(made["id"]), nil)
	if got := saved3739(t, who.c, made["id"]); got != nil {
		t.Errorf("a deleted report is still read by the widget: %v", got)
	}
	for name, bad := range map[string]any{"a number": 7, "several": []string{"rep_a"}, "an address": "../reports", "nothing": nil} {
		if status, out := save3650(t, who.c, number2588(out["version"]), widget3650("report", 0, 4, map[string]any{"report": bad})); status != http.StatusBadRequest {
			t.Errorf("%s in place of a report's id answers %d %v, want 400", name, status, out)
		}
	}
}

// TestIssue3739_FiftyThousandWorkItemsAreQuick covers criterion 6. The items are
// written to the database, for the thousands of calls they would take.
func TestIssue3739_FiftyThousandWorkItemsAreQuick(t *testing.T) {
	admin := connect(t)
	w := newWork3259(t, "Archive of work")
	key := group3711(t, admin, "Planning", kinds3711{kinds: []string{"work_item"}, all: true}, department3739(nil))
	w.item(t, map[string]any{"title": "The first", "attributes": map[string]any{key: map[string]any{"department": "Web"}}})
	db := devDB(t)
	prefix := "acc3739w" + unique1579() + "_"
	t.Cleanup(func() {
		for _, stmt := range []string{`DELETE FROM item_attribute_values WHERE item_id LIKE $1 || '%'`, `DELETE FROM portal_knowledge_pages WHERE id LIKE $1 || '%'`} {
			if _, err := db.Exec(stmt, prefix); err != nil {
				t.Errorf("removing the seeded work: %v", err)
			}
		}
	})
	const many = 50_000
	for _, stmt := range []string{
		`INSERT INTO portal_knowledge_pages (id, title, body, project_id, work_kind, created_by)
		 SELECT $1::text || i, 'Item ' || i, '', $3, 'work_item', 'acceptance' FROM generate_series(1, $2::int) i`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id, rank)
		 SELECT $1::text || i, $3, 'work_item', i + 1000, (SELECT e.page_id FROM project_work e WHERE e.project_id = $3 AND e.kind = 'epic' LIMIT 1), i FROM generate_series(1, $2::int) i`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, set_at)
		 SELECT $1::text || 's' || i, 'knowledge_page', $1::text || i, 'atr_work_state', (ARRAY['ato_work_backlog', 'ato_work_todo', 'ato_work_closed'])[i % 3 + 1], NOW() - i % 700 * INTERVAL '1 day'
		   FROM generate_series(1, $2::int) i WHERE $3 <> ''`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value)
		 SELECT $1::text || 'd' || i, v.item_kind, $1::text || i, v.attribute_id, v.text_value
		   FROM generate_series(1, $2::int) i, item_attribute_values v JOIN project_work w ON w.page_id = v.item_id AND w.project_id = $3 AND w.number < 1000
		   JOIN attributes a ON a.id = v.attribute_id AND a.key = 'department' WHERE i % 4 > 0`,
	} {
		if _, err := db.ExecContext(t.Context(), stmt, prefix, many, w.id); err != nil {
			t.Fatal(err)
		}
	}
	recounted(t, db, "portal_knowledge_pages, project_work, item_attribute_values")
	for name, asked := range map[string]map[string]string{
		"by department and state": {"rows": "attribute:" + key + ".department", "columns": "state"},
		"by month of creation":    {"rows": "created_month", "columns": "project"},
	} {
		asked["log"], asked["project"], asked["states"] = "work_items", w.id, "any"
		var r map[string]any
		testdb.Within(t, 2*time.Second, "a report "+name+" of 50,000 work items", func() error {
			r = report3714(t, w.lead, asked)
			return nil
		})
		if r["entries"] != float64(many+1) {
			t.Errorf("the report %s counts %v items", name, r["entries"])
		}
	}
}

// TestIssue3739_AnAssistantKeepsReportsByTheRulesOfThePortal: report_save,
// reports and report_remove do what the portal does, for a Viewer, a Member and a
// Lead, and refuse in its words (#3742).
func TestIssue3739_AnAssistantKeepsReportsByTheRulesOfThePortal(t *testing.T) {
	w := newWork3711(t, "Signs")
	w.item(t, map[string]any{"title": "Paint the sign"})
	name := "Sign work " + unique1579()
	made := asMap(w.peer.call("manage_project", map[string]any{"command": "report_save", "name": name, "log": "work_items", "rows": "state", "columns": "person", "project": w.id, "shared": "project", "shared_with": w.id})["report"])
	id := asString(made["id"])
	t.Cleanup(func() { w.admin.rest(http.MethodDelete, "/api/v1/portal"+reports3739+"/"+id, http.NoBody) })
	if got := saved3739(t, w.lead, id); got == nil || got["name"] != name || asJSON(got["look"]) != asJSON(made["look"]) {
		t.Fatalf("saved by an assistant, the portal has %v", got)
	}
	for _, by := range []string{name, id} {
		if got := w.lead.call("manage_project", map[string]any{"command": "report", "saved": by}); got["entries"] != 1.0 || asString(at3712(got, "saved", "id")) != id {
			t.Errorf("opened by %q it is %v", by, got)
		}
	}
	changed := asMap(w.peer.call("manage_project", map[string]any{"command": "report_save", "saved": id, "rows": "project", "columns": "none"})["report"])
	if look := asMap(changed["look"]); look["rows"] != "project" || look["columns"] != nil || changed["name"] != name {
		t.Errorf("changed by an assistant it is %v", changed)
	}

	path := reports3739 + "/" + id
	refusals := map[string]struct {
		c      *client
		want   int
		method string
		path   string
		body   map[string]any
		tool   map[string]any
	}{
		"a Lead who changes a Member's":  {w.lead, http.StatusForbidden, http.MethodPatch, path, map[string]any{"name": "Mine"}, map[string]any{"command": "report_save", "saved": id, "name": "Mine"}},
		"a Lead who deletes a Member's":  {w.lead, http.StatusForbidden, http.MethodDelete, path, nil, map[string]any{"command": "report_remove", "saved": id}},
		"somebody outside who changes":   {w.outside, http.StatusNotFound, http.MethodPatch, path, map[string]any{"name": "Mine"}, map[string]any{"command": "report_save", "saved": id, "name": "Mine"}},
		"somebody outside who shares":    {w.outside, http.StatusBadRequest, http.MethodPost, reports3739, map[string]any{"name": "Out", "look": map[string]any{"log": "work_items", "dates": "all"}, "shared": "project", "project": w.id}, map[string]any{"command": "report_save", "name": "Out", "log": "work_items", "shared": "project", "shared_with": w.id}},
		"a name that is taken":           {w.peer, http.StatusConflict, http.MethodPost, reports3739, map[string]any{"name": " " + strings.ToUpper(name), "look": map[string]any{"log": "work_items", "dates": "all"}}, map[string]any{"command": "report_save", "name": strings.ToUpper(name), "log": "work_items"}},
		"a name that holds a credential": {w.peer, http.StatusBadRequest, http.MethodPost, reports3739, map[string]any{"name": "password=hunter2hunter2", "look": map[string]any{"log": "work_items", "dates": "all"}}, map[string]any{"command": "report_save", "name": "password=hunter2hunter2", "log": "work_items"}},
	}
	check := func(who string) {
		t.Helper()
		for what, r := range refusals {
			portal := asString(ask3711(t, r.c, r.want, r.method, r.path, r.body)["detail"])
			if told := refused2892(t, r.c, r.tool); portal == "" || !strings.Contains(strings.ToLower(told), strings.ToLower(portal)) || strings.Contains(told, "hunter2") {
				t.Errorf("%s, %s: the portal says %q and an assistant %q", who, what, portal, told)
			}
		}
	}
	check("a Member's report")

	// A Viewer saves for themselves, and does not share with the project.
	w.member(t, emailPeer2892, "viewer")
	share := map[string]any{"name": "Seen " + unique1579(), "look": map[string]any{"log": "work_items", "dates": "all"}, "shared": "project", "project": w.id}
	portal := asString(ask3711(t, w.peer, http.StatusForbidden, http.MethodPost, reports3739, share)["detail"])
	if told := refused2892(t, w.peer, map[string]any{"command": "report_save", "name": share["name"], "log": "work_items", "shared": "project", "shared_with": w.id}); !strings.Contains(told, portal) {
		t.Errorf("a Viewer who shares is told %q by an assistant and %q by the portal", told, portal)
	}
	save3739(t, w.peer, "My own", map[string]any{"log": "work_items", "dates": "all"}, nil)

	gone := ask3711(t, w.peer, http.StatusOK, http.MethodDelete, path, nil)
	if saved3739(t, w.lead, id) != nil {
		t.Errorf("deleted in the portal, it is still listed")
	}
	undo3349(t, w.peer, gone)
	if left := w.lead.call("manage_project", map[string]any{"command": "reports"}); find3739(left, id) == nil {
		t.Errorf("put back, it is not there: %v", left)
	}
	w.peer.call("manage_project", map[string]any{"command": "report_remove", "saved": id})
	if left := w.lead.call("manage_project", map[string]any{"command": "reports"}); find3739(left, id) != nil {
		t.Errorf("deleted by an assistant, it is still listed: %v", left)
	}
}

// TestIssue3739_NoFigureIsKept covers the threat model: a look is the choices the
// page writes and nothing else, so nothing a reader was shown is kept for another,
// and a persona that shares nothing shares no report.
func TestIssue3739_NoFigureIsKept(t *testing.T) {
	admin := connect(t)
	look := map[string]any{"log": "work_items", "rows": "state", "dates": "all"}
	alone := newKeyed2907(t, admin, newPersona2290(t, admin, "3739", map[string]any{"allow_sharing": false}), "3739")
	for name, more := range map[string]map[string]any{
		"a figure": {"lines": []any{map[string]any{"label": "Payroll", "total": 7}}},
		"a number": {"rows": 7},
		"a length": {"rows": strings.Repeat("x", 5000)},
		"no dates": {"dates": ""},
	} {
		bad := maps.Clone(look)
		maps.Copy(bad, more)
		if status, got := alone.c.rest(http.MethodPost, "/api/v1/portal"+reports3739, jsonBody(t, map[string]any{"name": "Bad", "look": bad})); status != http.StatusBadRequest {
			t.Errorf("a look with %s is answered %d %v, want 400", name, status, got)
		}
	}
	body := map[string]any{"name": "For all " + unique1579(), "look": look, "shared": "everyone"}
	portal := asString(ask3711(t, alone.c, http.StatusForbidden, http.MethodPost, reports3739, body)["detail"])
	told := refused2892(t, alone.c, map[string]any{"command": "report_save", "name": body["name"], "log": "work_items", "shared": "everyone"})
	if !strings.Contains(portal, "cannot share") || !strings.Contains(told, portal) {
		t.Errorf("a persona that shares nothing is told %q by the portal and %q by an assistant", portal, told)
	}
	save3739(t, alone.c, "For myself", look, nil)
}
