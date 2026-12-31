//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Acceptance for #3725, what the server says: a text about what people record on
// projects, epics and work items says logbook. The commands and fields of
// manage_project, the routes and the links to a report keep their names.
//
// Wire forms: manage_project takes its arguments as JSON strings, values as an
// object; the admin route takes a logbook as v1.201.0 sent it, its budget an
// object of two strings.

// oldNoun3725 is a text that calls a logbook a log. A command, a field and a
// key are written in small letters with an underscore or alone, as in log_add.
var oldNoun3725 = regexp.MustCompile(`(?i)\b(a|an|the|each|one|no|this|that|another|which|such|its|by) logs?\b[^_/]|\blogs? (named|that|of a|has|is|are|takes|counts)\b`)

// TestIssue3725_AgentsReadLogbook: the description of manage_project, those of
// its arguments, its refusals, the built-in page and the Timeline say logbook.
func TestIssue3725_AgentsReadLogbook(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Website care")
	said := map[string]string{}
	for _, tool := range admin.tools() {
		if tool.Name == "manage_project" {
			said["the description"], said["the arguments"] = tool.Description, asJSON(tool.InputSchema)
		}
	}
	page, err := os.ReadFile("../../internal/platform/knowledgebuiltin/pages/projects-and-attributes.md")
	if err != nil {
		t.Fatal(err)
	}
	said["the built-in page"] = string(page)
	said["the refusal of an unknown one"] = w.refusal(t, w.peer, "log_add", map[string]any{"log": "none-of-that-name", "values": map[string]any{"hours": "1h"}})
	said["the refusal of a Member who closes it"] = w.refusal(t, w.peer, "log_close", map[string]any{"log": log, "day": "2026-11-30"})
	for what, text := range said {
		if !strings.Contains(strings.ToLower(text), "logbook") {
			t.Errorf("%s does not say logbook: %.400s", what, text)
		}
		if old := oldNoun3725.FindString(text); old != "" {
			t.Errorf("%s says %q", what, old)
		}
	}
	status, out := admin.rest(http.MethodPost, "/api/v1/admin/logs", jsonBody(t, map[string]any{"log": map[string]any{"label": "Empty " + unique1579(), "on": []string{"project"}, "fields": []any{}}, "new": true}))
	if text := asJSON(out); status != http.StatusBadRequest || !strings.Contains(text, "logbook") {
		t.Errorf("a logbook without a field: %d %s", status, text)
	}
}

// TestIssue3725_WhatV12010MadeWorksAsBefore: a log, its entries and its budget
// made with the requests of v1.201.0, and a report link copied there.
func TestIssue3725_WhatV12010MadeWorksAsBefore(t *testing.T) {
	admin := connect(t)
	b := connected3713(t, admin, hours3713)
	w := newWork3711(t, "Shop fitting")
	it := w.item(t, map[string]any{"title": "Fit the shelves"})
	id := asString(it["id"])
	b.set(t, w, "work_item", it, "10h")
	field := asString(at3712(b.saved, "fields", 0, "key"))
	made := tool3712(w.peer, "log_add", map[string]any{"project": w.id, "ref": it["reference"], "log": b.log, "day": "2026-11-20", "values": map[string]any{field: "2h"}})
	if len(asList(made["entries"])) != 1 {
		t.Fatalf("log_add: %v", made)
	}
	of := asMap(logged3712(portal3712(t, w.peer, "/logged?kind=work_item&id="+id)["logs"], b.log)["budget"])
	if at3712(of, "used", "text") != "2h" || at3712(of, "left", "text") != "8h" {
		t.Errorf("the budget: %v", of)
	}
	// A link holds these choices: ?log=…&rows=…&columns=…&project=….
	link := map[string]string{"log": b.log, "rows": "person", "columns": "month", "project": w.id}
	report := report3714(t, w.peer, link)
	if at3712(report, "all", "total", "text") != "2h" || at3712(report, "rows", "key") != "person" || at3712(report, "columns", "key") != "month" {
		t.Errorf("the report of the link: %v", report)
	}
	if status, _, csv := w.peer.restGet("/api/v1/portal/log-report.csv?"+query3714(link), nil); status != http.StatusOK || !strings.Contains(csv, "Person") {
		t.Errorf("its CSV: %d %.200s", status, csv)
	}
	for command, args := range map[string]map[string]any{
		"logs": {"ref": it["reference"]}, "log_list": {"ref": it["reference"]}, "report": {"log": b.log, "rows": "person"},
	} {
		args["project"] = w.id
		if out := asJSON(tool3712(w.peer, command, args)); !strings.Contains(out, `"2h"`) {
			t.Errorf("%s: %.400s", command, out)
		}
	}
}
