//go:build integration

package acceptance

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Acceptance for #3714: reports over a logbook. The portal's Reports page and the
// Reports tab of a project ask what these criteria ask, open the entries behind
// a figure, and download them as CSV; an assistant asks with manage_project
// command=report.
//
// Wire forms: GET log-report, log-report/entries and log-report.csv take log,
// show, rows, columns, from, to, project and currency in the query, and row and
// column there with a value and empty; manage_project's report takes the same as
// strings, and limit and offset as integers.

// report3714 is a report as c's portal shows it.
func report3714(t *testing.T, c *client, args map[string]string) map[string]any {
	t.Helper()
	return portal3712(t, c, "/log-report?"+query3714(args))
}

func query3714(args map[string]string) string {
	q := url.Values{}
	for k, v := range args {
		q.Set(k, v)
	}
	return q.Encode()
}

// lines3714 is a report's figures by the names of their row and column, with a
// row's total under "" and all of it under two of them.
func lines3714(r map[string]any) map[[2]string]string {
	out := map[[2]string]string{{"", ""}: asString(at3712(r, "all", "total", "text"))}
	columns := map[string]string{}
	for _, c := range asList(r["columns_found"]) {
		columns[asString(c["key"])] = asString(c["label"])
	}
	for _, l := range asList(r["lines"]) {
		row := asString(l["label"])
		out[[2]string{row, ""}] = asString(at3712(l, "total", "text"))
		for key, cell := range asMap(l["cells"]) {
			out[[2]string{row, columns[key]}] = asString(asMap(cell)["text"])
		}
	}
	return out
}

// csv3714 is the lines of a report's file, by the names of its columns.
func csv3714(t *testing.T, c *client, args map[string]string) []map[string]string {
	t.Helper()
	status, head, body := c.restGet("/api/v1/portal/log-report.csv?"+query3714(args), nil)
	if status != http.StatusOK || !strings.HasPrefix(head.Get("Content-Type"), "text/csv") {
		t.Fatalf("the file: %d %s %s", status, head.Get("Content-Type"), body)
	}
	lines, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(lines) == 0 {
		t.Fatalf("the file is no CSV: %v\n%s", err, body)
	}
	out := make([]map[string]string, 0, len(lines)-1)
	for _, l := range lines[1:] {
		row := map[string]string{}
		for i, cell := range l {
			row[lines[0][i]] = cell
		}
		out = append(out, row)
	}
	return out
}

// TestIssue3714_TheSameFigureEverywhere covers criteria 1 and 2: the item, its
// epic, its project, the report, the file and the tool give one figure, and each
// figure opens as many entries as it counts.
func TestIssue3714_TheSameFigureEverywhere(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Harbor Street")
	epic := w.do(t, "epic_create", map[string]any{"title": "Launch"})
	it, other := w.item(t, map[string]any{"title": "Write the text", "epic": epic["reference"]}), w.item(t, map[string]any{"title": "Build the page"})
	id := asString(it["id"])
	hours := func(on, kind, span, day string) any {
		values := map[string]any{"hours": span}
		if kind != "" {
			values["kind"] = kind
		}
		return on3712("work_item", on, log, values, map[string]any{"day": day})
	}
	add3712(t, w.peer, http.StatusCreated, hours(id, "build", "1h 30m", "2026-11-30"), hours(id, "travel", "45m", "2026-12-01"))
	add3712(t, w.lead, http.StatusCreated, hours(id, "", "3h", "2026-12-02"), hours(asString(other["id"]), "build", "1h", "2026-12-02"))
	asked := map[string]string{"log": log, "project": w.id, "show": "hours", "rows": "work_item", "columns": "field:kind"}
	r := report3714(t, w.peer, asked)
	row := asString(it["reference"]) + " Write the text"
	got := lines3714(r)
	for cell, want := range map[[2]string]string{{row, "Build"}: "1h 30m", {row, "Travel"}: "45m", {row, "None"}: "3h", {row, ""}: "5h 15m", {"", ""}: "6h 15m"} {
		if got[cell] != want {
			t.Errorf("the report has %v at %v, want %s", got[cell], cell, want)
		}
	}
	byEpic := maps.Clone(asked)
	byEpic["rows"] = "epic"
	delete(byEpic, "columns")
	told := map[string]any{"command": "report"}
	for k, v := range asked {
		told[k] = v
	}
	tool := lines3714(w.peer.call("manage_project", told))
	item, _ := totals3712(t, w.peer, "work_item", id, log)
	inEpic, _ := totals3712(t, w.peer, "epic", asString(epic["id"]), log)
	all, _ := totals3712(t, w.peer, "project", w.id, log)
	epics := lines3714(report3714(t, w.peer, byEpic))
	launch := ""
	for cell, text := range epics {
		if strings.HasPrefix(cell[0], "Launch") {
			launch = text
		}
	}
	minutes := 0.0
	for _, l := range csv3714(t, w.peer, map[string]string{"log": log, "project": w.id}) {
		if strings.HasSuffix(l["Number"], asString(it["reference"])) {
			var n float64
			_, _ = fmt.Sscan(l["Hours (minutes)"], &n)
			minutes += n
		}
	}
	for where, figure := range map[string]string{
		"the work item": item["hours"], "its epic": inEpic["hours"], "the report by work item": got[[2]string{row, ""}], "the report by epic": launch, "the tool": tool[[2]string{row, ""}],
	} {
		if figure != "5h 15m" {
			t.Errorf("%s says %q, want 5h 15m", where, figure)
		}
	}
	if minutes != 315 || all["hours"] != "6h 15m" {
		t.Errorf("the file has %v minutes and the project %v", minutes, all)
	}

	// Every figure, the ones without a kind too, opens the entries it counts.
	for _, l := range asList(r["lines"]) {
		for key, cell := range asMap(l["cells"]) {
			open := maps.Clone(asked)
			open["row"], open["column"] = asString(l["key"]), key
			page := portal3712(t, w.peer, "/log-report/entries?"+query3714(open))
			if page["total"] != asMap(cell)["count"] || len(asList(page["entries"])) != number2588(page["total"]) {
				t.Errorf("the figure %v opens %v entries", cell, page["total"])
			}
			send := map[string]any{"command": "report"}
			for k, v := range open {
				send[k] = v
			}
			if told := w.peer.call("manage_project", send); told["total"] != page["total"] {
				t.Errorf("an assistant opens %v entries of %v", told["total"], page["total"])
			}
		}
	}
	december := maps.Clone(asked)
	december["from"], december["to"] = "2026-12-01", "2026-12-31"
	if got := lines3714(report3714(t, w.peer, december)); got[[2]string{"", ""}] != "4h 45m" {
		t.Errorf("December has %v", got)
	}
}

// TestIssue3714_EachReaderHasTheirOwnFigures covers criterion 3: the same report
// is of the projects its reader opens, and a field for Leads only is refused to
// anyone else in the words for one that does not exist.
func TestIssue3714_EachReaderHasTheirOwnFigures(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	open := newWork3711(t, "Website")
	closed := &work3259{id: project2892(t, open.lead, "Payroll", ""), admin: open.admin, lead: open.lead, peer: open.peer, outside: open.outside}
	rate := map[string]any{"amount": "80", "currency": "USD"}
	add3712(t, open.lead, http.StatusCreated, on3712("project", open.id, log, map[string]any{"hours": "1h", "rate": rate}), on3712("project", closed.id, log, map[string]any{"hours": "2h", "rate": rate}))
	asked := map[string]string{"log": log, "rows": "project"}
	mine, theirs := lines3714(report3714(t, open.lead, asked)), lines3714(report3714(t, open.peer, asked))
	if mine[[2]string{"", ""}] != "3h" || theirs[[2]string{"", ""}] != "1h" || len(theirs) != 2 {
		t.Errorf("the Lead of both reads %v and a Member of one reads %v", mine, theirs)
	}
	if got := lines3714(report3714(t, open.lead, map[string]string{"log": log, "show": "rate"})); got[[2]string{"", ""}] != "160.00 USD" {
		t.Errorf("a Lead of every project reads the rates as %v", got)
	}
	refusal := func(show string) string {
		t.Helper()
		status, out := open.peer.rest(http.MethodGet, "/api/v1/portal/log-report?"+query3714(map[string]string{"log": log, "show": show}), http.NoBody)
		if status != http.StatusNotFound {
			t.Errorf("a Member who shows %s is answered %d %v", show, status, out)
		}
		return asString(out["detail"])
	}
	if hidden, none := refusal("rate"), refusal("nothing"); hidden != none {
		t.Errorf("a field for Leads only is refused with %q, and one that does not exist with %q", hidden, none)
	}
	if got := asJSON(report3714(t, open.peer, asked)); strings.Contains(got, "rate") || strings.Contains(got, "Payroll") {
		t.Errorf("a Member's report tells of what they cannot read: %s", got)
	}
	for _, l := range csv3714(t, open.peer, map[string]string{"log": log}) {
		if _, there := l["Rate"]; there || strings.HasPrefix(l["Project"], "Payroll") {
			t.Errorf("a Member's file holds %v", l)
		}
	}
	ask3711(t, open.peer, http.StatusNotFound, http.MethodGet, "/log-report?"+query3714(map[string]string{"log": log, "project": closed.id}), nil)
}

// TestIssue3714_ALogWithNothingToAddUpIsCounted covers criterion 4.
func TestIssue3714_ALogWithNothingToAddUpIsCounted(t *testing.T) {
	admin := connect(t)
	log := asString(log3712(t, admin, spec3712{label: "Site visits", fields: []any{field3712("Passed", "yes_no"), field3712("Inspector", "text")}})["key"])
	w := newWork3711(t, "Shop")
	for _, passed := range []bool{true, true, false} {
		ask3711(t, w.peer, http.StatusCreated, http.MethodPost, "/log-entries", map[string]any{"again": true, "entries": []any{on3712("project", w.id, log, map[string]any{"passed": passed})}})
	}
	r := report3714(t, w.peer, map[string]string{"log": log, "rows": "field:passed"})
	if got := lines3714(r); r["show"] != "count" || got[[2]string{"Yes", ""}] != "2" || got[[2]string{"No", ""}] != "1" || r["entries"] != 3.0 {
		t.Errorf("visits by whether they passed: %v", got)
	}
}

// TestIssue3714_TheFileIsText covers criterion 5: a note that starts like a
// formula is text in the file, and amounts of two currencies are never added.
func TestIssue3714_TheFileIsText(t *testing.T) {
	admin := connect(t)
	log := asString(log3712(t, admin, spec3712{label: "Expenses", fields: []any{field3712("Amount", "money")}})["key"])
	w := newWork3711(t, "Travel")
	const formula = `=HYPERLINK("https://example.com","Open")`
	spend := func(amount, currency, note string) any {
		return on3712("project", w.id, log, map[string]any{"amount": map[string]any{"amount": amount, "currency": currency}}, map[string]any{"note": note})
	}
	add3712(t, w.peer, http.StatusCreated, spend("185", "USD", formula), spend("40", "EUR", "Taxi"), spend("15", "USD", ""))
	lines := csv3714(t, w.peer, map[string]string{"log": log, "project": w.id})
	notes := []string{}
	for _, l := range lines {
		notes = append(notes, l["Note"])
	}
	if len(lines) != 3 || !slices.Contains(notes, "'"+formula) || slices.Contains(notes, formula) {
		t.Errorf("the file's notes are %q", notes)
	}
	status, out := w.peer.rest(http.MethodGet, "/api/v1/portal/log-report?log="+log, http.NoBody)
	if status != http.StatusBadRequest || asJSON(out["currencies"]) != `["EUR","USD"]` {
		t.Errorf("amounts in two currencies: %d %v", status, out)
	}
	if got := lines3714(report3714(t, w.peer, map[string]string{"log": log, "currency": "USD"})); got[[2]string{"", ""}] != "200.00 USD" {
		t.Errorf("dollars alone are %v", got)
	}
}

// TestIssue3714_AHundredThousandEntriesAreQuick covers criterion 6. The entries
// are written to the database, for the two thousand calls they would take.
func TestIssue3714_AHundredThousandEntriesAreQuick(t *testing.T) {
	admin := connect(t)
	made := log3712(t, admin, spec3712{label: "Time", fields: []any{field3712("Hours", "duration")}})
	log := asString(made["key"])
	w := newWork3711(t, "Archive")
	add3712(t, w.peer, http.StatusCreated, on3712("project", w.id, log, map[string]any{"hours": "1h"}, map[string]any{"day": "2026-01-01"}))
	conn, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // test
	const many = 100_000
	prefix := "ent_" + unique1579() + "_"
	for _, stmt := range []string{
		`INSERT INTO project_log_entries (id, log_id, item_kind, item_id, person, day)
		 SELECT $1::text || n, e.log_id, 'project', e.item_id, 'person.' || n % 25 || '@example.com', DATE '2025-01-01' + n % 700
		   FROM project_log_entries e, generate_series(1, $2::int) n WHERE e.item_id = $3`,
		`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, number_value, display)
		 SELECT 'val_' || $1::text || n, 'log_entry', $1::text || n, v.attribute_id, '30', 30, '30m'
		   FROM item_attribute_values v JOIN project_log_entries e ON e.id = v.item_id AND e.id NOT LIKE $1::text || '%', generate_series(1, $2::int) n
		  WHERE v.item_kind = 'log_entry' AND e.item_id = $3`,
	} {
		if _, err := conn.ExecContext(t.Context(), stmt, prefix, many, w.id); err != nil {
			t.Fatal(err)
		}
	}
	recounted(t, conn, "project_log_entries, item_attribute_values")
	var r map[string]any
	testdb.Within(t, 2*time.Second, "a report of 100,000 entries", func() error {
		r = report3714(t, w.peer, map[string]string{"log": log, "rows": "person", "columns": "month"})
		return nil
	})
	if r["entries"] != float64(many+1) {
		t.Errorf("the report counts %v entries", r["entries"])
	}
}
