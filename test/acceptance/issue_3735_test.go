//go:build integration

package acceptance

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3735: a project's Timeline has the comments and replies of its
// work items, epics and pages and the work of its sub-projects, a line of an
// entry says what the entry holds, and the versions that one automation or one
// person's assistant saved of a thing in one day are one line. What is shown,
// counted, drawn, offered in a filter and found by a search is what the reader
// may read.
//
// The page asks for the sub-projects unless its address turns them off; that,
// "No changes yet" and the list a line of versions opens to are held by
// ui/src/pages/projects/timeline/timeline.test.tsx.
//
// Wire forms: GET .../timeline/lines, /table and /offered take their filters in
// the query, kind, what and who repeated, include_sub_projects as true, limit and
// columns as integers and tz as a name; manage_project timeline takes actions as
// an array, as a string of JSON and as one word, include_sub_projects as a
// boolean and limit as an integer; a comment is a JSON object with body and
// attachments, and log_add's values an object.

const lines3735 = "/timeline/lines?limit=500"

// below3735 is a project with a sub-project, and both teams the lead and the peer.
func below3735(t *testing.T) (above, below *work3259) {
	t.Helper()
	above = newWork3711(t, "Client account")
	below = &work3259{id: project2892(t, above.lead, "Client website", above.id), admin: above.admin, lead: above.lead, peer: above.peer, outside: above.outside}
	below.key = fmt.Sprintf("B%07d", time.Now().UnixNano()%10_000_000)
	below.do(t, "set_key", map[string]any{"key": below.key})
	return above, below
}

// spoken3735 is what a line says after the name.
func spoken3735(line map[string]any) string {
	said := ""
	for _, part := range asList(line["said"]) {
		said += asString(part["text"]) + asString(part["name"]) + asString(part["person"])
	}
	return said
}

// opens3735 is every address a line links to.
func opens3735(line map[string]any) []string {
	out := []string{}
	for _, part := range asList(line["said"]) {
		if path := asString(part["path"]); path != "" {
			out = append(out, path)
		}
	}
	return out
}

// saying3735 is the lines that say all of words, in the sentence or under it.
func saying3735(lines []map[string]any, words ...string) []map[string]any {
	return slices.DeleteFunc(slices.Clone(lines), func(l map[string]any) bool {
		all := spoken3735(l) + "\n" + asString(l["note"])
		return slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) })
	})
}

// changes3735 is how many changes the list and the table count, which have to be
// the same number.
func changes3735(t *testing.T, w *work3259, c *client, filter string) int {
	t.Helper()
	list, table := c.got(w.path(lines3735+filter)), c.got(w.path("/timeline/table?columns=12"+filter))
	n, drawn := number2588(asMap(list["sum"])["changes"]), 0
	for _, row := range rows(t, table, "rows") {
		for _, cell := range rows(t, row, "cells") {
			drawn += number2588(cell["changes"])
		}
	}
	if n != drawn || n != number2588(list["total"]) {
		t.Errorf("%s: the list has %v lines and counts %d changes, the table %d", filter, list["total"], n, drawn)
	}
	return n
}

// everything3735 is every answer about the project's Timeline that c can ask for.
func everything3735(t *testing.T, w *work3259, c *client, word string) string {
	t.Helper()
	out := []string{}
	for _, rest := range []string{lines3735, "/timeline/table?columns=12", "/timeline/offered?columns=12", "/timeline?limit=200", "/timeline/marks?columns=12", "/timeline/filters?columns=12", lines3735 + "&q=" + url.QueryEscape(word)} {
		out = append(out, text2892(c.got(w.path(rest+"&include_sub_projects=true"))))
	}
	return strings.Join(append(out, text2892(tool3712(c, "timeline", map[string]any{"project": w.id, "limit": 200, "include_sub_projects": true}))), "\n")
}

// reply3735 answers a comment and gives the reply's id.
func reply3735(t *testing.T, c *client, thread, said string) string {
	t.Helper()
	status, out := c.rest(http.MethodPost, threads3596+"/"+thread+"/events", jsonBody(t, map[string]any{"body": said, "format": "markdown"}))
	if !succeeded(status) {
		t.Fatalf("replying %q: %d %v", said, status, out)
	}
	all := events3596(t, c, thread)
	return asString(all[len(all)-1]["id"])
}

// TestIssue3735_FourKindsOfWorkAreOnTheTimeline: criteria 1 and 2. A comment on a
// work item, a reply on an epic, an item that moves and an entry are each a line
// of the project with who, what and a link that opens the place, and of the
// project above with the project's name.
func TestIssue3735_FourKindsOfWorkAreOnTheTimeline(t *testing.T) {
	log := time3712(t, connect(t), nil)
	above, w := below3735(t)
	things := w.things3596(t, "Booking form")
	item, epic := things["a work item"], things["an epic"]
	ref, id := asString(item["reference"]), asString(item["id"])

	first := asString(events3596(t, w.peer, say3596(t, w.peer, id, "The desk wants **January** first.", nil))[0]["id"])
	answer := reply3735(t, w.peer, say3596(t, w.lead, asString(epic["id"]), "Does it open with the new photos?", nil), "It *does*.")
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "blocked", "blocked_reason": "Waits on the photos"})); status != http.StatusOK {
		t.Fatalf("moving the item: %d %v", status, out)
	}
	add3712(t, w.peer, http.StatusCreated, on3712("work_item", id, log, map[string]any{"hours": "1h 30m", "kind": "build"}, map[string]any{"note": "With the desk"}))

	at := "/portal" + strings.TrimPrefix(w.path("/work/"), "/api/v1/portal")
	want := map[string]struct {
		says  []string
		opens string
	}{
		"the comment":       {[]string{"commented on ", ref + " Booking form", "The desk wants January first."}, at + ref + "#comment-" + first},
		"the reply":         {[]string{"replied to a comment on the epic Booking form epic", "It does."}, at + asString(epic["reference"]) + "#comment-" + answer},
		"the item moving":   {[]string{"moved ", ref + " Booking form", " to Blocked", "Waits on the photos"}, at + id},
		"what was recorded": {[]string{"recorded Time ", " on " + ref + " Booking form: Hours 1h 30m, Kind Build", "With the desk"}, at + ref},
	}
	for where, list := range map[string][]map[string]any{
		"its own Timeline":                  rows(t, w.lead.got(w.path(lines3735)), "lines"),
		"the Timeline of the project above": rows(t, w.lead.got(above.path(lines3735+"&include_sub_projects=true")), "lines"),
	} {
		for what, line := range want {
			got := saying3735(list, line.says...)
			if len(got) != 1 {
				t.Errorf("%s has %d lines of %s: %v", where, len(got), what, list)
				continue
			}
			if got[0]["actor"] != emailPeer2892 || got[0]["project"] != w.id || !strings.HasPrefix(asString(got[0]["project_name"]), "Client website ") {
				t.Errorf("%s: %s is by %v of %v (%v)", where, what, got[0]["actor"], got[0]["project_name"], got[0]["project"])
			}
			if !slices.Contains(opens3735(got[0]), line.opens) {
				t.Errorf("%s: %s opens %v, want %s", where, what, opens3735(got[0]), line.opens)
			}
		}
	}
	for _, named := range []string{ref, id} {
		if got := asMap(w.lead.got(w.path("/work/" + named))["work_item"]); got["id"] != id {
			t.Errorf("the address with %s opens %v", named, got["title"])
		}
	}
	changes3735(t, w, w.lead, "")
	changes3735(t, above, w.lead, "&include_sub_projects=true")

	// An agent is answered the same, a comment apart from the tool's own words.
	for form, actions := range map[string]any{"an array": []any{"commented"}, "a string of JSON": `["commented"]`, "one word": "commented"} {
		got := asList(tool3712(w.lead, "timeline", map[string]any{"project": above.id, "include_sub_projects": true, "actions": actions})["entries"])
		if len(got) != 3 {
			t.Fatalf("actions as %s: %d comments, want 3: %v", form, len(got), got)
		}
		said := asMap(got[0]["comment"])
		if said["id"] != answer || said["text"] != "It does." || said["by"] != emailPeer2892 || said["reply"] != true || strings.Contains(asString(got[0]["summary"]), "It does") {
			t.Errorf("actions as %s: the reply is %v", form, got[0])
		}
	}
	entries := asList(tool3712(w.lead, "timeline", map[string]any{"project": w.id, "actions": []any{"log_entry_added"}})["entries"])
	if len(entries) != 1 || !strings.HasSuffix(asString(entries[0]["summary"]), " on "+ref+" Booking form: Hours 1h 30m, Kind Build") || entries[0]["note"] != "With the desk" {
		t.Errorf("an agent is answered of the entry: %v", entries)
	}
}

// TestIssue3735_WorkInASubProjectAlone: criterion 3. A project with nothing but
// its own creation shows the work of the project below it, and says how many
// changes there are with it.
func TestIssue3735_WorkInASubProjectAlone(t *testing.T) {
	w := newWork3259(t, "Client account")
	sub := project2892(t, w.lead, "Client website", w.id)
	tool3712(w.lead, "work_create", map[string]any{"project": sub, "title": "Order the tills"})
	list := saying3735(rows(t, w.lead.got(w.path(lines3735+"&include_sub_projects=true")), "lines"), "created ", "Order the tills")
	if len(list) != 1 || list[0]["project"] != sub || !strings.HasPrefix(asString(list[0]["project_name"]), "Client website ") {
		t.Errorf("the sub-project's work item is %v", list)
	}
	own, all := number2588(w.lead.got(w.path("/timeline/offered"))["all"]), number2588(w.lead.got(w.path("/timeline/offered?include_sub_projects=true"))["all"])
	if all <= own {
		t.Errorf("with its sub-projects there are %d changes, without %d", all, own)
	}
}

// TestIssue3735_ACommentWithAPictureIsOneLine: criterion 4, on a work item and on
// a page. The picture is the line's, by its id, and its upload no line.
func TestIssue3735_ACommentWithAPictureIsOneLine(t *testing.T) {
	w := newWork3711(t, "Pictures")
	for what, page := range map[string]string{
		"a work item": asString(w.item(t, map[string]any{"title": "Booking form"})["id"]), "a page": asString(w.page3595(t, nonce("opening day "))["id"]),
	} {
		before := changes3735(t, w, w.lead, "")
		word := nonce("phone")
		picture := attached3595(t, w.peer, page, "booking.png", pngBytes(t))
		if n := changes3735(t, w, w.lead, ""); n != before {
			t.Errorf("%s: a file that waits for its comment is %d lines", what, n-before)
		}
		thread := say3596(t, w.peer, page, "It cuts off on a "+word, map[string]any{"attachments": []string{picture}})
		if n := changes3735(t, w, w.lead, ""); n != before+1 {
			t.Errorf("%s: a comment with a picture is %d lines", what, n-before)
		}
		line := saying3735(rows(t, w.lead.got(w.path(lines3735)), "lines"), word)
		if len(line) != 1 || len(asList(line[0]["pictures"])) != 1 || at3712(line[0]["pictures"], 0, "resource_id") != picture {
			t.Fatalf("%s: the comment's line: %v", what, line)
		}
		if what == "a page" && !slices.ContainsFunc(opens3735(line[0]), func(p string) bool { return strings.HasSuffix(p, "#thread-"+thread) }) {
			t.Errorf("the comment on a page opens %v", opens3735(line[0]))
		}
	}
}

// TestIssue3735_ADeletedCommentIsGone: criterion 5. An edited comment reads as it
// is now, and a deleted one is in no list, drawing, count or filter.
func TestIssue3735_ADeletedCommentIsGone(t *testing.T) {
	w := newWork3711(t, "Deleted comment")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	before, silent := changes3735(t, w, w.lead, ""), text2892(w.lead.got(w.path("/timeline/offered"))["what"])
	old, now := nonce("sixtills"), nonce("seventills")
	thread := say3596(t, w.peer, page, "**"+old+"**", nil)
	message := threads3596 + "/" + thread + "/events/" + asString(events3596(t, w.peer, thread)[0]["id"])
	if n := changes3735(t, w, w.lead, ""); n != before+1 {
		t.Fatalf("a comment is %d lines", n-before)
	}
	if status, out := w.peer.rest(http.MethodPatch, message, jsonBody(t, map[string]any{"body": "**" + now + "**"})); status != http.StatusOK {
		t.Fatalf("editing: %d %v", status, out)
	}
	if text := everything3735(t, w, w.lead, now); !strings.Contains(text, now) || strings.Contains(text, old) {
		t.Errorf("an edited comment is not shown as it reads now: %s", firstRunes(text, 900))
	}
	if status, out := w.peer.rest(http.MethodDelete, message, http.NoBody); !succeeded(status) {
		t.Fatalf("deleting: %d %v", status, out)
	}
	if n := changes3735(t, w, w.lead, ""); n != before {
		t.Errorf("a deleted comment leaves %d lines", n-before)
	}
	if text := everything3735(t, w, w.lead, now); strings.Contains(text, now) || strings.Contains(text, `"commented"`) {
		t.Errorf("a deleted comment is still answered: %s", firstRunes(text, 900))
	}
	if got := text2892(w.lead.got(w.path("/timeline/offered"))["what"]); got != silent {
		t.Errorf("the filter offers %s, before the comment %s", got, silent)
	}
}

// saves3735 writes one report over and over.
const saves3735 = `
def main():
    """Saves the stock report."""
    platform.export(name = run.params["output"], rows = [{"region": "north", "units": run.params["units"]}], format = "csv")
`

// TestIssue3735_VersionsOfADayAreOneLine: criterion 6. An automation that saved a
// report 24 times in a day adds one line, and so does an assistant that saved one
// eight times; what a person saves themselves is a line each. The day is that of
// the reader's zone, here one in which it is about noon, so that no run of this
// test is over midnight.
func TestIssue3735_VersionsOfADayAreOneLine(t *testing.T) {
	const runs, saves = 24, 8
	noon := "&tz=" + url.QueryEscape(fmt.Sprintf("Etc/GMT%+d", time.Now().UTC().Hour()-12))
	w := newWork3259(t, "Versions")
	stamp := unique1579()
	name, output := "acceptance-3735-stock-"+stamp, "acceptance-3735-report-"+stamp
	createScript1579(t, w.lead, name, saves3735, append(outputParam1579(), map[string]any{"name": "units", "type": "int", "default": 0}))
	save := func(n int) { mustSucceed1579(t, w.lead, name, map[string]any{"output": output, "units": n}) }
	save(0)
	report := assetIDOf1579(t, w.lead, output)
	t.Cleanup(func() {
		_, _, _ = w.lead.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": report})
	})
	link := func(kind, item string) { w.do(t, "link", map[string]any{"kind": kind, "item": item}) }
	link("asset", report)
	before := changes3735(t, w, w.lead, noon)
	for n := 1; n < runs; n++ {
		save(n)
	}
	if n := changes3735(t, w, w.lead, noon); n != before {
		t.Errorf("%d more versions of the automation's are %d more lines", runs-1, n-before)
	}
	list := []map[string]any{}
	for what, filter := range map[string]string{"created": "asset:made", "new version": "asset:ver"} {
		list = saying3735(rows(t, w.lead.got(w.path(lines3735+noon+"&what="+url.QueryEscape(filter))), "lines"), output)
		if len(list) != 1 || spoken3735(list[0]) != fmt.Sprintf("created %s and saved %d more versions", output, runs-1) {
			t.Fatalf("filtered by %q, the automation's line: %v", what, list)
		}
	}
	by, versions := asMap(list[0]["automation"]), asList(list[0]["versions"])
	title := cmp.Or(asString(w.lead.call("manage_script", map[string]any{"command": "get", "name": name})["display_name"]), name)
	if by["name"] != title || !strings.HasPrefix(asString(by["path"]), "/portal/automations/") || asString(list[0]["actor"]) != "" {
		t.Errorf("it is by %v (%v)", by, list[0]["actor"])
	}
	if len(versions) != runs || versions[0]["name"] != fmt.Sprintf("Version %d", runs) || !strings.HasSuffix(asString(versions[0]["path"]), fmt.Sprintf("%s?version=%d", report, runs)) {
		t.Errorf("it opens to %v", versions)
	}
	if text := text2892(w.lead.got(w.path(lines3735 + noon))); strings.Contains(text, "script:") || strings.Contains(text, ", run ") {
		t.Errorf("the page is told of a run or of an automation's principal: %s", firstRunes(text, 900))
	}

	plan := saveAsset1787(t, w.lead, "text/markdown", "# Opening day")
	link("asset", plan)
	before = changes3735(t, w, w.lead, noon)
	for n := 1; n < saves; n++ {
		w.lead.call("manage_asset", map[string]any{"action": "update", "asset_id": plan, "content": fmt.Sprintf("# Opening day %d", n)})
	}
	if n := changes3735(t, w, w.lead, noon); n != before {
		t.Errorf("%d more versions of an assistant's are %d more lines", saves-1, n-before)
	}
	own := func() []map[string]any {
		return slices.DeleteFunc(rows(t, w.lead.got(w.path(lines3735+noon+"&kind=asset&who="+url.QueryEscape(devOwnerEmail))), "lines"), func(l map[string]any) bool {
			return !strings.Contains(asJSON(l["said"]), plan) || !strings.Contains(spoken3735(l), "version")
		})
	}
	if got := own(); len(got) != 1 || got[0]["agent"] != true || len(asList(got[0]["versions"])) != saves {
		t.Errorf("the assistant's line: %v", got)
	}
	for n := range 2 {
		if status, out := w.lead.rest(http.MethodPut, "/api/v1/portal/assets/"+plan+"/content", strings.NewReader(fmt.Sprintf("# By hand %d", n))); status != http.StatusOK {
			t.Fatalf("saving by hand: %d %v", status, out)
		}
	}
	if n := changes3735(t, w, w.lead, noon); n != before+2 {
		t.Errorf("two versions saved by hand are %d lines", n-before)
	}
}

// TestIssue3735_ACommentIsFound: criterion 7, by "commented", by who wrote it and
// by a word of it that the line does not show.
func TestIssue3735_ACommentIsFound(t *testing.T) {
	w := newWork3711(t, "Find a comment")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	word := nonce("carpenter")
	say3596(t, w.peer, page, "Seven tills.\n\nThe "+word+" asks for the drawings.", nil)
	say3596(t, w.lead, page, "Six tills.", nil)
	offered := w.lead.got(w.path("/timeline/offered"))
	if !strings.Contains(text2892(offered["what"]), `"work:comment"`) || !strings.Contains(text2892(offered["people"]), emailPeer2892) {
		t.Errorf("what can be chosen: %v", offered)
	}
	comments, peers := "&what="+url.QueryEscape("work:comment"), "&who="+url.QueryEscape(emailPeer2892)
	for filter, want := range map[string]int{comments: 2, comments + peers: 1, peers: 1, "&q=" + word: 1, "&q=" + word + comments + peers: 1, "&q=" + nonce("absent"): 0} {
		list := rows(t, w.lead.got(w.path(lines3735+filter)), "lines")
		if len(list) != want || (want == 1 && list[0]["note"] != "Seven tills.") {
			t.Errorf("%s finds %d lines, want %d: %v", filter, len(list), want, list)
		}
		if n := changes3735(t, w, w.lead, filter); n != want {
			t.Errorf("%s counts %d, want %d", filter, n, want)
		}
	}
}

// TestIssue3735_WhoReadsNoDiscussionSeesNoComment: a person whose persona has no
// Feedback has the rest of the Timeline and of a comment no line, count, choice or
// search result. One from outside opens no project, the discussion shared or not.
func TestIssue3735_WhoReadsNoDiscussionSeesNoComment(t *testing.T) {
	w := newWork3711(t, "Without Feedback")
	silent := newKeyed2907(t, w.admin, newPersona2290(t, w.admin, "3735nof", map[string]any{"portal": map[string]any{"feedback": false}}), "3735nof")
	outside := newPerson2290(t, w.admin, newPersona2290(t, w.admin, "3735ext", map[string]any{"external": true}), "3735ext")
	w.member(t, silent.email, "member")
	item := w.item(t, map[string]any{"title": "Order the tills"})
	page := asString(item["id"])
	before, lead := changes3735(t, w, silent.c, ""), changes3735(t, w, w.lead, "")
	word := nonce("carpenter")
	file := attached3595(t, w.peer, page, "drawings-"+word+".pdf", []byte(pdf3032))
	thread := say3596(t, w.peer, page, "The "+word+" asks for these.", map[string]any{"attachments": []string{file}})
	if n := changes3735(t, w, w.lead, ""); n != lead+1 {
		t.Errorf("the Lead has %d more lines of the comment, want 1", n-lead)
	}
	if n := changes3735(t, w, silent.c, ""); n != before {
		t.Errorf("without Feedback %d more lines are counted", n-before)
	}
	text := everything3735(t, w, silent.c, word)
	for _, never := range []string{word, "work:comment", `"commented"`, thread, file} {
		if strings.Contains(text, never) {
			t.Errorf("without Feedback the Timeline holds %q", never)
		}
	}
	if !strings.Contains(text, asString(item["reference"])) {
		t.Error("without Feedback the item itself is missing")
	}
	if status, out := w.lead.rest(http.MethodPatch, threads3596+"/"+thread, jsonBody(t, map[string]any{"visibility": "shared"})); status != http.StatusOK {
		t.Fatalf("sharing the discussion: %d %v", status, out)
	}
	for _, rest := range []string{lines3735, "/timeline/table?columns=12", "/timeline/offered", "/timeline"} {
		if status, out := outside.do(t, http.MethodGet, w.path(rest), nil); status < http.StatusBadRequest || strings.Contains(text2892(out), word) {
			t.Errorf("a person from outside: %s %d %v", rest, status, out)
		}
	}
	stored := platformText2539(t, `SELECT coalesce(string_agg(row_to_json(e)::text, E'\n'), '') FROM project_events e WHERE e.project_id = $1`, w.id)
	noCanary(t, "the project's stored history", []byte(stored), map[string]string{"comment": word})
}

// TestIssue3735_AnEntrySaysWhatTheReaderMayRead: a field for Leads only is on a
// Lead's line and on nobody else's, nor found by a search, and the line of a
// deleted entry says no value.
func TestIssue3735_AnEntrySaysWhatTheReaderMayRead(t *testing.T) {
	log := time3712(t, connect(t), nil)
	above, w := below3735(t)
	item := w.item(t, map[string]any{"title": "Order the tills"})
	rate := rate3156()
	made := add3712(t, w.lead, http.StatusCreated, on3712("work_item", asString(item["id"]), log, map[string]any{"hours": "2h", "rate": map[string]any{"amount": json.Number(rate), "currency": "USD"}}))
	canary := map[string]string{"rate": rate}
	if text := everything3735(t, above, w.lead, "tills"); !strings.Contains(text, "Rate ") || !strings.Contains(text, "Hours 2h") {
		t.Errorf("a Lead is not told what the entry holds: %s", firstRunes(text, 900))
	}
	text := everything3735(t, above, w.peer, rate)
	noCanary(t, "a Member's Timeline", []byte(text), canary)
	if !strings.Contains(text, "Hours 2h") || strings.Contains(text, "Rate ") {
		t.Errorf("a Member is told: %s", firstRunes(text, 900))
	}
	if n := changes3735(t, above, w.peer, "&include_sub_projects=true&q="+url.QueryEscape(rate)); n != 0 {
		t.Errorf("a Member's search for the rate finds %d lines", n)
	}
	ask3711(t, w.lead, http.StatusOK, http.MethodDelete, "/log-entries/"+asString(at3712(made, "entries", 0, "id")), nil)
	text = everything3735(t, above, w.lead, "tills")
	noCanary(t, "the Timeline after the entry was deleted", []byte(text), canary)
	if strings.Contains(text, "Hours 2h") || len(saying3735(rows(t, w.lead.got(w.path(lines3735)), "lines"), "deleted an entry from Time ")) != 1 {
		t.Errorf("a deleted entry: %s", firstRunes(text, 900))
	}
}
