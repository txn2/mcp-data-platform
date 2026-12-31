//go:build integration

package acceptance

import (
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3712: logbooks. An administrator defines a logbook and its fields in
// Settings; people record entries on a project, an epic or a work item, with
// the Add button of the portal, which sends what these criteria send, or through
// an assistant with manage_project; and every total is added up from the entries
// the reader opens.
//
// Wire forms: manage_project's values is sent as an object and as a string of
// JSON, and entries as an array and as a string of JSON; in values a length of
// time is a string ("1h 30m"), an amount of money an object ({amount, currency})
// and a string ("185 USD"), a number a JSON number and a string, a yes or no a
// boolean, and an option its key as a string. log, ref, project, entry, person,
// day, note, key, from, to, show, rows and columns are strings, again a boolean,
// base_version, limit and offset integers. The portal's routes take JSON objects
// (POST and PATCH log-entries, PUT projects/{id}/logs/{log}) and parameters in
// the query; the admin routes take the logbook as a JSON object.

// spec3712 is a logbook as an administrator saves it.
type spec3712 struct {
	label  string
	fields []any
	// extra is what replaces the usual settings: on everything, on every
	// project, others recorded for by Leads.
	extra map[string]any
}

// log3712 defines a logbook and answers it as the settings do. It is deleted when
// the criterion ends, which takes its entries to be gone: define it before the
// projects it is recorded on, so that they are deleted first.
func log3712(t *testing.T, admin *client, in spec3712) map[string]any {
	t.Helper()
	sent := map[string]any{
		"label": in.label + " " + unique1579(), "description": "Acceptance #3712", "on": []any{"project", "epic", "work_item"},
		"every_project": true, "others": "leads", "fields": in.fields,
	}
	maps.Copy(sent, in.extra)
	status, got := admin.rest(http.MethodPost, "/api/v1/admin/logs", jsonBody(t, map[string]any{"log": sent, "new": true}))
	key := asString(got["key"])
	if status != http.StatusCreated || key == "" {
		t.Fatalf("defining the logbook: %d %v", status, got)
	}
	t.Cleanup(func() {
		if status, got := admin.rest(http.MethodDelete, "/api/v1/admin/logs/"+key, http.NoBody); status != http.StatusOK {
			t.Errorf("deleting the logbook: %d %v", status, got)
		}
	})
	return got
}

// field3712 is a field of a logbook.
func field3712(label, kind string, more ...map[string]any) map[string]any {
	out := map[string]any{"label": label, "type": kind}
	for _, m := range more {
		maps.Copy(out, m)
	}
	return out
}

var leadsOnly3712 = map[string]any{"visibility": "managers"}

// time3712 is a logbook of hours by kind, with a rate for Leads only.
func time3712(t *testing.T, admin *client, extra map[string]any) string {
	t.Helper()
	return asString(log3712(t, admin, spec3712{label: "Time", extra: extra, fields: []any{
		field3712("Hours", "duration", map[string]any{"required": true}),
		field3712("Kind", "choice", map[string]any{"options": []any{map[string]any{"label": "Build"}, map[string]any{"label": "Travel"}}}),
		field3712("Rate", "money", leadsOnly3712),
	}})["key"])
}

// at3712 reads a path of keys and indexes, nil where there is nothing.
func at3712(v any, path ...any) any {
	for _, p := range path {
		switch at := p.(type) {
		case string:
			v = asMap(v)[at]
		case int:
			list, _ := v.([]any)
			if at >= len(list) {
				return nil
			}
			v = list[at]
		}
	}
	return v
}

// portal3712 is a portal read of c's.
func portal3712(t *testing.T, c *client, path string) map[string]any {
	t.Helper()
	return ask3711(t, c, http.StatusOK, http.MethodGet, path, nil)
}

// totals3712 is what a logbook's entries on something add up to, by field, and how
// many there are, as c's portal shows it.
func totals3712(t *testing.T, c *client, kind, id, log string) (sums map[string]string, count float64) {
	t.Helper()
	return sums3712(portal3712(t, c, "/logged?kind="+kind+"&id="+url.QueryEscape(id))["logs"], log)
}

func sums3712(logs any, log string) (sums map[string]string, count float64) {
	sums = map[string]string{}
	of := logged3712(logs, log)
	for _, a := range asList(of["totals"]) {
		field := asString(a["field"])
		sums[field] = strings.TrimPrefix(sums[field]+" and "+asString(a["text"]), " and ")
	}
	count, _ = of["count"].(float64)
	return sums, count
}

func logged3712(logs any, log string) map[string]any {
	for _, l := range asList(logs) {
		if l["log"] == log {
			return l
		}
	}
	return nil
}

// add3712 records entries in the portal and answers what came of them.
func add3712(t *testing.T, c *client, want int, entries ...any) map[string]any {
	t.Helper()
	return ask3711(t, c, want, http.MethodPost, "/log-entries", map[string]any{"entries": entries})
}

func on3712(kind, id, log string, values map[string]any, more ...map[string]any) map[string]any {
	out := map[string]any{"log": log, "kind": kind, "id": id, "values": values}
	for _, m := range more {
		maps.Copy(out, m)
	}
	return out
}

// tool3712 is a manage_project command of c's agent.
func tool3712(c *client, command string, args map[string]any) map[string]any {
	c.t.Helper()
	send := map[string]any{"command": command}
	maps.Copy(send, args)
	return c.call("manage_project", send)
}

// TestIssue3712_ThreeUnlikeLogsRecordTheSameWay covers criteria 1 and 9: logs of
// hours, of money and of a yes or no are defined and recorded in by the same
// calls, and the tool's arguments name none of them.
func TestIssue3712_ThreeUnlikeLogsRecordTheSameWay(t *testing.T) {
	admin := connect(t)
	hours := time3712(t, admin, nil)
	spent := asString(log3712(t, admin, spec3712{label: "Expenses", fields: []any{
		field3712("Amount", "money", map[string]any{"currency": "USD"}), field3712("Distance", "number", map[string]any{"unit": "miles"}),
	}})["key"])
	checks := asString(log3712(t, admin, spec3712{label: "Site visits", fields: []any{field3712("Passed", "yes_no"), field3712("Inspector", "text")}})["key"])
	w := newWork3711(t, "Harbor Street")
	it := w.item(t, map[string]any{"title": "Fit the shelves"})
	id, ref := asString(it["id"]), asString(it["reference"])
	for log, values := range map[string]map[string]any{
		hours:  {"hours": "1h 30m", "kind": "build"},
		spent:  {"amount": map[string]any{"amount": 185, "currency": "USD"}, "distance": 21},
		checks: {"passed": true, "inspector": "Harbor Inspections"},
	} {
		made := add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, values, map[string]any{"note": "At the shop"}))
		if at3712(made, "entries", 0, "log") != log || at3712(made, "entries", 0, "by_agent") != false || at3712(made, "entries", 0, "person", "email") != emailPeer2892 {
			t.Errorf("%s in the portal: %v", log, made)
		}
		// The same values as a string of JSON are the same entry.
		again := tool3712(w.peer, "log_add", map[string]any{"ref": ref, "log": log, "values": asJSON(values), "note": "At the shop"})
		if at3712(again, "existing", 0, "id") != at3712(made, "entries", 0, "id") {
			t.Errorf("%s: values as a string of JSON are not the same entry: %v", log, again)
		}
	}
	if got, _ := totals3712(t, w.peer, "work_item", id, spent); got["amount"] != "185.00 USD" || got["distance"] != "21 miles" {
		t.Errorf("money and miles add up to %v", got)
	}
	if got, count := totals3712(t, w.peer, "work_item", id, checks); len(got) != 0 || count != 1 {
		t.Errorf("a logbook with nothing to add up is %v of %v entries", got, count)
	}

	tools, err := w.peer.session.ListTools(w.peer.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "manage_project" {
			continue
		}
		for _, name := range []string{"log", "values", "show", "rows", "columns"} {
			p := asMap(at3712(roundTrip3712(t, tool.InputSchema), "properties", name))
			if p == nil || p["enum"] != nil || p["default"] != nil {
				t.Errorf("the argument %s is %v", name, p)
			}
		}
	}
}

// roundTrip3712 is v as it is sent.
func roundTrip3712(t *testing.T, v any) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal([]byte(asJSON(v)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestIssue3712_TotalsAreRightEverywhere covers criterion 2: entries on a work
// item, an epic and a project, from the portal and from an assistant, count
// there and in everything above.
func TestIssue3712_TotalsAreRightEverywhere(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Client")
	sub := &work3259{id: project2892(t, w.lead, "Client website", w.id), admin: w.admin, lead: w.lead, peer: w.peer, outside: w.outside}
	epic := sub.do(t, "epic_create", map[string]any{"title": "Launch"})
	it := sub.item(t, map[string]any{"title": "Write the text", "epic": epic["reference"]})
	id, ref, eid := asString(it["id"]), asString(it["reference"]), asString(epic["id"])
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "1h 30m"}))
	said := tool3712(w.peer, "log_add", map[string]any{"ref": ref, "project": sub.id, "log": log, "values": map[string]any{"hours": "45m"}})
	if at3712(said, "entries", 0, "by_agent") != true || asString(at3712(said, "entries", 0, "day")) == "" {
		t.Errorf("log_add answers %v", said)
	}
	if got, _ := sums3712(at3712(said, "totals", 0, "logged"), log); got["hours"] != "2h 15m" {
		t.Errorf("log_add answers a new total of %v", got)
	}
	tool3712(w.lead, "log_add", map[string]any{"log": log, "entries": []any{map[string]any{"ref": epic["reference"], "project": sub.id, "values": map[string]any{"hours": "1h"}}}})
	tool3712(w.lead, "log_add", map[string]any{"log": log, "entries": asJSON([]any{map[string]any{"project": sub.id, "values": map[string]any{"hours": "2h"}}})})
	add3712(t, w.lead, http.StatusCreated, on3712("project", w.id, log, map[string]any{"hours": "15m"}))
	for _, c := range []struct {
		kind, id, want string
		count          float64
	}{{"work_item", id, "2h 15m", 2}, {"epic", eid, "3h 15m", 3}, {"project", sub.id, "5h 15m", 4}, {"project", w.id, "5h 30m", 5}} {
		if got, count := totals3712(t, w.peer, c.kind, c.id, log); got["hours"] != c.want || count != c.count {
			t.Errorf("%s: %v of %v entries, want %s of %v", c.kind, got, count, c.want, c.count)
		}
		listed := portal3712(t, w.peer, "/log-entries?under=true&log="+log+"&kind="+c.kind+"&id="+url.QueryEscape(c.id))
		if got, _ := sums3712(listed["totals"], log); listed["total"] != c.count || got["hours"] != c.want {
			t.Errorf("%s lists %v entries of %v", c.kind, listed["total"], got)
		}
	}
	list := portal3712(t, w.peer, "/projects/"+sub.id+"/work/list")
	for _, row := range rows3187(t, list, "items") {
		if got, _ := sums3712(row["logged"], log); row["id"] == id && got["hours"] != "2h 15m" {
			t.Errorf("the list of work shows %v", row["logged"])
		}
	}
	day := time.Now().UTC()
	mine := portal3712(t, w.peer, "/my-entries?from="+day.AddDate(0, 0, -7).Format(time.DateOnly)+"&to="+day.AddDate(0, 0, 1).Format(time.DateOnly))
	if got, _ := sums3712(mine["totals"], log); got["hours"] != "2h 15m" {
		t.Errorf("My entries adds up to %v", got)
	}
}

// TestIssue3712_AMemberRecordsForOthersWhereTheLogSays covers criterion 3 and
// who changes what: with Leads only, a Member records for nobody else in the
// portal or through the tool, and changes nobody else's entry.
func TestIssue3712_AMemberRecordsForOthersWhereTheLogSays(t *testing.T) {
	admin := connect(t)
	leads, members := time3712(t, admin, nil), time3712(t, admin, map[string]any{"others": "members"})
	w := newWork3711(t, "Warehouse")
	it := w.item(t, map[string]any{"title": "Count the stock"})
	id, ref := asString(it["id"]), asString(it["reference"])
	const lead = "asset.owner@example.com"
	forLead := map[string]any{"person": lead}
	hour := map[string]any{"hours": "1h"}
	add3712(t, w.peer, http.StatusForbidden, on3712("work_item", id, leads, hour, forLead))
	w.refusal(t, w.peer, "log_add", map[string]any{"ref": ref, "log": leads, "values": hour, "person": lead})
	if _, count := totals3712(t, w.lead, "work_item", id, leads); count != 0 {
		t.Errorf("a refused entry was kept: %v", count)
	}
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, members, hour, forLead))
	made := add3712(t, w.lead, http.StatusCreated, on3712("work_item", id, leads, hour, map[string]any{"person": emailPeer2892}))
	if at3712(made, "entries", 0, "person", "email") != emailPeer2892 || at3712(made, "entries", 0, "by", "email") == emailPeer2892 {
		t.Errorf("an entry of a Lead's for a Member: %v", made)
	}
	// Somebody who cannot open the project has no entry in it.
	add3712(t, w.lead, http.StatusBadRequest, on3712("work_item", id, leads, hour, map[string]any{"person": "nobody." + unique1579() + "@example.com"}))
	own := add3712(t, w.lead, http.StatusCreated, on3712("work_item", id, leads, hour))
	entry := asString(at3712(own, "entries", 0, "id"))
	ask3711(t, w.peer, http.StatusForbidden, http.MethodPatch, "/log-entries/"+entry, map[string]any{"note": "Mine", "base_version": 1})
	ask3711(t, w.peer, http.StatusForbidden, http.MethodDelete, "/log-entries/"+entry, nil)
	w.refusal(t, w.peer, "log_remove", map[string]any{"entry": entry})
	tool3712(w.lead, "log_update", map[string]any{"entry": at3712(made, "entries", 0, "id"), "values": map[string]any{"hours": "2h"}, "base_version": 1})
}

// TestIssue3712_TheSameEntryIsSavedOnce covers criteria 4 and 5: an equal entry
// is answered with the one there is, an import sent twice adds nothing, and two
// calls at once with one key on two replicas save one.
func TestIssue3712_TheSameEntryIsSavedOnce(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Imports")
	it := w.item(t, map[string]any{"title": "Move the desks"})
	id, ref := asString(it["id"]), asString(it["reference"])
	count := func() float64 { _, n := totals3712(t, w.lead, "work_item", id, log); return n }
	send := map[string]any{"ref": ref, "log": log, "day": "2026-12-01", "values": map[string]any{"hours": "1h"}}
	first, second := tool3712(w.peer, "log_add", send), tool3712(w.peer, "log_add", send)
	if at3712(second, "existing", 0, "id") != at3712(first, "entries", 0, "id") || count() != 1 {
		t.Errorf("an equal entry: %v, and %v entries", second, count())
	}
	twice := maps.Clone(send)
	twice["again"] = true
	tool3712(w.peer, "log_add", twice)
	if count() != 2 {
		t.Errorf("again records %v entries", count())
	}
	rows := make([]any, 0, 3)
	for _, day := range []string{"2026-12-02", "2026-12-03", "2026-12-04"} {
		rows = append(rows, map[string]any{"day": day, "values": map[string]any{"hours": "2h"}, "key": "row " + day})
	}
	for range 2 {
		tool3712(w.peer, "log_add", map[string]any{"ref": ref, "log": log, "entries": rows})
	}
	if count() != 5 {
		t.Errorf("an import sent twice leaves %v entries, want 5", count())
	}
	bad := append(slices.Clone(rows), map[string]any{"values": map[string]any{"hours": "a while"}, "key": "bad"}, map[string]any{"values": map[string]any{"hours": "1h"}, "key": "new"})
	if text := w.refusal(t, w.peer, "log_add", map[string]any{"ref": ref, "log": log, "entries": bad}); !strings.Contains(text, "entry 4") || count() != 5 {
		t.Errorf("one bad entry of five: %q, and %v entries", text, count())
	}

	peers := []*client{}
	for _, r := range replicas(t) {
		peers = append(peers, connectAt(t, r.base, keyPeer2892))
	}
	type answer struct {
		failed bool
		text   string
	}
	answers := make(chan answer)
	for _, c := range peers {
		go func() {
			res, text, err := c.callRaw("manage_project", map[string]any{"command": "log_add", "project": w.id, "ref": ref, "log": log, "key": "at once", "values": map[string]any{"hours": "3h"}})
			answers <- answer{failed: err != nil || res.IsError, text: text}
		}()
	}
	for range peers {
		if got := <-answers; got.failed {
			t.Errorf("one of two calls at once failed: %s", got.text)
		}
	}
	if count() != 6 {
		t.Errorf("two calls at once with one key leave %v entries, want 6", count())
	}
}

// TestIssue3712_SomeoneOutsideIsToldNothing covers criterion 6: a person who
// cannot open the project finds no entry, total or name of it anywhere.
func TestIssue3712_SomeoneOutsideIsToldNothing(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, map[string]any{"every_project": false})
	w := newWork3711(t, "Payroll")
	ask3711(t, w.lead, http.StatusOK, http.MethodPut, "/projects/"+w.id+"/logs/"+log, map[string]any{"on": true})
	it := w.item(t, map[string]any{"title": "Close the books"})
	id := asString(it["id"])
	secret := "Quarter end " + unique1579()
	made := add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "7h 7m"}, map[string]any{"note": secret}))
	entry := asString(at3712(made, "entries", 0, "id"))
	out := w.outside
	for _, path := range []string{
		"/logged?kind=project&id=" + w.id, "/logged?kind=work_item&id=" + id, "/log-entries?kind=work_item&id=" + id, "/log-entries/" + entry + "/history",
		"/projects/" + w.id + "/logs", "/log-report?log=" + log, "/log-report?log=" + log + "&project=" + w.id, "/log-report/entries?log=" + log, "/log-report.csv?log=" + log,
	} {
		if status, got := out.rest(http.MethodGet, "/api/v1/portal"+path, http.NoBody); status != http.StatusNotFound || strings.Contains(asJSON(got), secret) {
			t.Errorf("%s answers somebody outside %d %v", path, status, got)
		}
	}
	for _, path := range []string{"/logs", "/log-entries", "/log-entries?person=" + emailPeer2892, "/my-entries?from=2026-12-01&to=2026-12-31"} {
		if got := asJSON(portal3712(t, out, path)); strings.Contains(got, secret) || strings.Contains(got, `"`+log+`"`) || strings.Contains(got, w.id) {
			t.Errorf("%s tells somebody outside %s", path, got)
		}
	}
	ask3711(t, out, http.StatusNotFound, http.MethodPatch, "/log-entries/"+entry, map[string]any{"note": "", "base_version": 1})
	ask3711(t, out, http.StatusNotFound, http.MethodDelete, "/log-entries/"+entry, nil)
	add3712(t, out, http.StatusBadRequest, on3712("work_item", id, log, map[string]any{"hours": "1h"}))
	for command, args := range map[string]map[string]any{
		"logs": {"project": w.id}, "log_add": {"project": w.id, "log": log, "values": map[string]any{"hours": "1h"}}, "log_list": {"project": w.id},
		"log_update": {"entry": entry, "note": "x"}, "log_remove": {"entry": entry}, "report": {"log": log},
	} {
		send := map[string]any{"command": command}
		maps.Copy(send, args)
		if text := refused2892(t, out, send); strings.Contains(text, secret) || strings.Contains(text, "Payroll") {
			t.Errorf("%s tells somebody outside %q", command, text)
		}
	}
}

// Criterion: what only the Leads of a project read does not leave it with an
// entry. A Member who leads another project cannot take their entry there, in
// the portal or through an assistant, and neither refusal says what is hidden.
func TestIssue3712_AMemberTakesNothingForLeadsElsewhere(t *testing.T) {
	log := time3712(t, connect(t), nil)
	w := newWork3711(t, "Shop signs")
	own := project2892(t, w.peer, "Own shop", "")
	made := add3712(t, w.peer, http.StatusCreated, on3712("project", w.id, log, map[string]any{"hours": "1h"}))
	entry := asString(at3712(made, "entries", 0, "id"))
	ask3711(t, w.lead, http.StatusOK, http.MethodPatch, "/log-entries/"+entry, map[string]any{"values": map[string]any{"rate": "85.17 USD"}, "base_version": 1})

	// No time holds 85.17: seconds end at 59.
	said := asJSON(ask3711(t, w.peer, http.StatusForbidden, http.MethodPatch, "/log-entries/"+entry, map[string]any{"kind": "project", "id": own, "base_version": 2}))
	said += w.refusal(t, w.peer, "log_update", map[string]any{"entry": entry, "project": own, "base_version": 2})
	said += asJSON(portal3712(t, w.peer, "/log-entries/"+entry+"/history"))
	if strings.Contains(said, "85.17") || strings.Contains(said, "Rate") {
		t.Fatalf("a Member is told of the rate: %s", said)
	}
	if _, count := totals3712(t, w.peer, "project", own, log); count != 0 {
		t.Fatalf("the entry went to the other project")
	}
}

// TestIssue3712_AChangeKeepsWhatWasThereAndADeleteComesBack covers criterion 7.
func TestIssue3712_AChangeKeepsWhatWasThereAndADeleteComesBack(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Moving in")
	it := w.item(t, map[string]any{"title": "Hire a van"})
	id := asString(it["id"])
	made := add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "1h", "kind": "build"}, map[string]any{"note": "Two trips"}))
	entry := asString(at3712(made, "entries", 0, "id"))
	path := "/log-entries/" + entry
	ask3711(t, w.peer, http.StatusOK, http.MethodPatch, path, map[string]any{"values": map[string]any{"hours": "2h", "kind": nil}, "base_version": 1})
	late := ask3711(t, w.lead, http.StatusConflict, http.MethodPatch, path, map[string]any{"values": map[string]any{"hours": "3h"}, "base_version": 1})
	if late["changed_by"] != emailPeer2892 || !strings.HasSuffix(asString(late["type"]), "changed-since") {
		t.Errorf("a change of an older version is answered %v", late)
	}
	history := portal3712(t, w.lead, path+"/history")
	was, now := asJSON(at3712(history, "changes", 0, "was")), asJSON(at3712(history, "changes", 0, "now"))
	if !strings.Contains(was, `"1h"`) || !strings.Contains(was, `"Build"`) || !strings.Contains(now, `"2h"`) {
		t.Errorf("the history says it was %s and is %s", was, now)
	}
	item := asMap(portal3712(t, w.lead, "/projects/"+w.id+"/work/"+asString(it["reference"]))["work_item"])
	if at := slices.IndexFunc(asList(item["history"]), func(h map[string]any) bool { return h["action"] == "log_entry_changed" && h["entry"] == entry }); at < 0 {
		t.Errorf("the item's history has no change of the entry: %v", item["history"])
	}
	gone := ask3711(t, w.peer, http.StatusOK, http.MethodDelete, path, nil)
	if got, count := totals3712(t, w.peer, "work_item", id, log); count != 0 {
		t.Errorf("deleted, it still counts: %v", got)
	}
	undo3349(t, w.peer, gone)
	if got, count := totals3712(t, w.peer, "work_item", id, log); count != 1 || got["hours"] != "2h" {
		t.Errorf("put back, the total is %v of %v entries", got, count)
	}
	if got := portal3712(t, w.peer, path+"/history"); len(asList(got["changes"])) != 1 {
		t.Errorf("put back, its history is %v", got)
	}

	// A closed item takes entries and an archived one only shows them.
	ref := it["reference"]
	w.do(t, "work_update", map[string]any{"ref": ref, "state": "closed", "outcome": "done"})
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "30m"}))
	w.do(t, "work_archive", map[string]any{"ref": ref})
	add3712(t, w.peer, http.StatusBadRequest, on3712("work_item", id, log, map[string]any{"hours": "45m"}))
	if got, _ := totals3712(t, w.peer, "work_item", id, log); got["hours"] != "2h 30m" {
		t.Errorf("archived, its total is %v", got)
	}
}

// TestIssue3712_ALogThatIsOffShowsNowhere covers criterion 8: a project where no
// log is on is as it was, and turning one on is a Lead's.
func TestIssue3712_ALogThatIsOffShowsNowhere(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, map[string]any{"every_project": false})
	w := newWork3711(t, "Quiet")
	it := w.item(t, map[string]any{"title": "Water the plants"})
	id := asString(it["id"])
	on := func() []string {
		t.Helper()
		out := []string{}
		for name, v := range map[string]any{
			"the logs": portal3712(t, w.peer, "/logs"), "the item": portal3712(t, w.peer, "/logged?kind=work_item&id="+id),
			"the list": portal3712(t, w.peer, "/projects/"+w.id+"/work/list"), "the board": portal3712(t, w.peer, "/projects/"+w.id+"/work"),
			"the tool": tool3712(w.peer, "logs", map[string]any{"ref": it["reference"], "project": w.id}),
		} {
			if strings.Contains(asJSON(v), `"`+log+`"`) {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := on(); len(got) != 0 {
		t.Errorf("a logbook that is on nowhere shows in %v", got)
	}
	add3712(t, w.peer, http.StatusBadRequest, on3712("work_item", id, log, map[string]any{"hours": "1h"}))
	at := "/projects/" + w.id + "/logs/" + log
	ask3711(t, w.peer, http.StatusForbidden, http.MethodPut, at, map[string]any{"on": true})
	ask3711(t, w.lead, http.StatusOK, http.MethodPut, at, map[string]any{"on": true})
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "1h"}))
	if got := on(); len(got) != 5 {
		t.Errorf("turned on, the logbook shows in %v", got)
	}
	ask3711(t, w.lead, http.StatusOK, http.MethodPut, at, map[string]any{"on": false})
	add3712(t, w.peer, http.StatusBadRequest, on3712("work_item", id, log, map[string]any{"hours": "2h"}))
	if got, _ := totals3712(t, w.peer, "work_item", id, log); got["hours"] != "1h" {
		t.Errorf("turned off, what was recorded is %v", got)
	}
}

// TestIssue3712_ACredentialInANoteIsRefused: a note that holds one is kept
// nowhere, and the refusal does not repeat it.
func TestIssue3712_ACredentialInANoteIsRefused(t *testing.T) {
	admin := connect(t)
	log := time3712(t, admin, nil)
	w := newWork3711(t, "Keys")
	entry := on3712("project", w.id, log, map[string]any{"hours": "1h"}, map[string]any{"note": credential2892})
	if got := asJSON(add3712(t, w.peer, http.StatusBadRequest, entry)); strings.Contains(got, "2892acceptance") {
		t.Errorf("the refusal repeats the note: %s", got)
	}
	if text := w.refusal(t, w.peer, "log_add", map[string]any{"log": log, "values": map[string]any{"hours": "1h"}, "note": credential2892}); strings.Contains(text, "2892acceptance") {
		t.Errorf("the tool's refusal repeats the note: %s", text)
	}
	if _, count := totals3712(t, w.peer, "project", w.id, log); count != 0 {
		t.Errorf("%v entries were kept", count)
	}
}

// TestIssue3712_ValuesAndNotesStayOutOfTheAuditLog: what an entry holds is in no
// audit row, whichever way it was recorded; the row names the field.
func TestIssue3712_ValuesAndNotesStayOutOfTheAuditLog(t *testing.T) {
	admin := connect(t)
	log := asString(log3712(t, admin, spec3712{label: "Deliveries", fields: []any{field3712("Carrier", "text")}})["key"])
	w := newWork3711(t, "Depot")
	mark := "kestrel" + strings.ToLower(unique1579())
	values := map[string]any{"carrier": mark}
	add3712(t, w.peer, http.StatusCreated, on3712("project", w.id, log, values, map[string]any{"note": mark}))
	tool3712(w.peer, "log_add", map[string]any{"project": w.id, "log": log, "values": values, "note": mark, "again": true})
	tool3712(w.peer, "log_add", map[string]any{"entries": []any{map[string]any{"project": w.id, "log": log, "values": values, "note": mark}}, "again": true})
	tool3712(w.peer, "log_add", map[string]any{"project": w.id, "log": log, "values": asJSON(values), "again": true})
	db, err := sql.Open("postgres", issue1694DevDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close() //nolint:errcheck // test
	count := func(q, arg string) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(t.Context(), q, arg).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	eventually(t, "the four calls are in the audit log with the field they filled in", func() bool {
		return count(`SELECT COUNT(*) FROM audit_logs WHERE parameters::text LIKE '%' || $1 || '%' AND parameters::text LIKE '%carrier%' AND (tool_name = 'manage_project' OR parameters::jsonb ->> 'action' = 'log_add')`, log) >= 4
	})
	if n := count(`SELECT COUNT(*) FROM audit_logs a WHERE a::text ILIKE '%' || $1 || '%'`, mark); n != 0 {
		t.Errorf("%d audit rows hold what an entry does", n)
	}
}
