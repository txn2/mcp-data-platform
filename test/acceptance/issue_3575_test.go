//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3575: work items have four states, and a Lead archives the
// Closed and Backlog ones. A person reads and changes the archive on the Work
// tab's Archive view, a card's menu and the Closed column's "Archive closed
// before", which call the routes these criteria call; an agent through
// manage_project and search. The keyboard, 390 px and what a Member sees are
// ui/src/pages/projects/work's tests, over the same routes.
//
// Wire forms: manage_project work_archive and work_restore take project and ref
// as JSON strings, and work_items as a JSON array of objects and as that array
// in a string of JSON; work_list takes archived as a JSON boolean, limit and
// offset as JSON integers, epic, assignee and query as JSON strings, and states
// as a JSON array and as one word in a string; search takes archived as a JSON
// boolean, true, false and left out, with sources as a JSON array of strings.
// POST .../work-archive and .../work-restore take a JSON object whose refs is a
// JSON array of strings; POST .../work-archive/closed-before one whose date is a
// JSON string and count a JSON integer; the GETs take their filters in the query.

// titled3575 creates items in a state and answers their references by title.
func titled3575(t *testing.T, w *work3259, epic, state string, titles ...string) map[string]string {
	t.Helper()
	list := make([]any, len(titles))
	for i, title := range titles {
		one := map[string]any{"title": title, "state": state}
		if epic != "" {
			one["epic"] = epic
		}
		switch state {
		case "blocked":
			one["blocked_reason"] = "Waiting on the client"
		case "closed":
			one["outcome"] = "done"
		}
		list[i] = one
	}
	out := map[string]string{}
	for _, r := range rows3187(t, w.do(t, "work_create", map[string]any{"work_items": list}), "results") {
		it, _ := r["work_item"].(map[string]any)
		if asString(it["reference"]) == "" {
			t.Fatalf("work_create refused one: %v", r)
		}
		out[asString(it["title"])] = asString(it["reference"])
	}
	return out
}

// archive3575 is one page of the Archive view as c reads it.
func archive3575(t *testing.T, w *work3259, c *client, query string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, w.path("/work-archive"+query), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("GET work-archive%s: %d %v", query, status, out)
	}
	return out
}

// refs3575 is the references of a list's items, in its order.
func refs3575(t *testing.T, out map[string]any, key string) []string {
	t.Helper()
	list := []string{}
	for _, it := range rows3187(t, out, key) {
		list = append(list, asString(it["reference"]))
	}
	return list
}

func board3575(t *testing.T, w *work3259, query string) map[string]any {
	t.Helper()
	status, out := w.lead.rest(http.MethodGet, w.path("/work"+query), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("the board: %d %v", status, out)
	}
	return out
}

func toArchive3575(t *testing.T, w *work3259, refs ...string) map[string]any {
	t.Helper()
	status, out := w.lead.rest(http.MethodPost, w.path("/work-archive"), jsonBody(t, map[string]any{"refs": refs}))
	if status != http.StatusOK || len(asList(out["items"])) != len(refs) {
		t.Fatalf("archiving %v: %d %v", refs, status, out)
	}
	return out
}

// TestIssue3575_TheUpgradeMovesDoingIntoToDo: three items in Doing and two in
// To Do become five in To Do, the three first and in their old order; the
// history written before still says Doing, none is added, and a Doing an older
// replica writes afterwards reads as To Do. The migration is run again over
// items put back as v1.196 kept them.
func TestIssue3575_TheUpgradeMovesDoingIntoToDo(t *testing.T) {
	w := newWork3259(t, "Upgrade")
	db := devDB(t)
	todo := titled3575(t, w, "", "todo", "t1", "t2")
	was := titled3575(t, w, "", "todo", "d1", "d2", "d3")
	asDoing := func(ref string) {
		_, number, _ := strings.Cut(ref, "-")
		if _, err := db.ExecContext(t.Context(), `UPDATE item_attribute_values v SET text_value = 'ato_work_doing', match_text = 'ato_work_doing'
			  FROM project_work w WHERE w.page_id = v.item_id AND v.attribute_id = 'atr_work_state' AND w.project_id = $1 AND w.number = $2::int`, w.id, number); err != nil {
			t.Fatal(err)
		}
	}
	for _, ref := range was {
		asDoing(ref)
	}
	id := asString(w.get(t, w.lead, was["d1"])["id"])
	if _, err := db.ExecContext(t.Context(), `INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value)
		SELECT project_id, 'work_state', $2, FALSE, 'work_item', page_id, 'todo', 'doing' FROM project_work WHERE page_id = $1`, id, devOwnerEmail); err != nil {
		t.Fatal(err)
	}
	history := func() []map[string]any { return rows3187(t, w.get(t, w.lead, was["d1"]), "history") }
	before := len(history())
	up, err := os.ReadFile(filepath.Join("..", "..", "pkg", "database", "migrate", "migrations", "000341_work_archive.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), string(up)); err != nil {
		t.Fatalf("running the migration again: %v", err)
	}
	want := []string{was["d1"], was["d2"], was["d3"], todo["t1"], todo["t2"]}
	if got := column3259(t, board3575(t, w, ""), "todo"); !slices.Equal(got, want) {
		t.Errorf("To Do after the upgrade = %v, want %v", got, want)
	}
	after := history()
	if len(after) != before || !slices.ContainsFunc(after, func(h map[string]any) bool { return h["to"] == "doing" }) {
		t.Errorf("the history after the upgrade: %v, want the %d entries it had, Doing among them", after, before)
	}
	if entries := text2892(w.do(t, "timeline", map[string]any{"limit": 200})); !strings.Contains(entries, "moved from To Do to Doing") {
		t.Errorf("the Timeline does not keep the word Doing: %s", firstRunes(entries, 600))
	}
	asDoing(todo["t1"])
	if got := w.get(t, w.lead, todo["t1"]); got["state"] != "todo" {
		t.Errorf("a Doing written by an older replica reads as %v", got["state"])
	}
	if got := column3259(t, board3575(t, w, "?state=todo"), "todo"); len(got) != 5 {
		t.Errorf("the To Do filter leaves an older replica's Doing out: %v", got)
	}
}

// TestIssue3575_DoingIsRefusedAndOfferedNowhere: state=doing is refused by the
// tool and the route, naming the four states, on a change, a list and a create;
// no tool's description or schema offers it.
func TestIssue3575_DoingIsRefusedAndOfferedNowhere(t *testing.T) {
	w := newWork3259(t, "Four states")
	ref := titled3575(t, w, "", "todo", "Pick the stores")["Pick the stores"]
	refused := map[string]string{
		"work_update":            w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "state": "doing"}),
		"work_create":            w.refusal(t, w.lead, "work_create", map[string]any{"title": "x", "state": "doing"}),
		"work_list, a list":      w.refusal(t, w.lead, "work_list", map[string]any{"states": []any{"doing"}}),
		"work_list, one word":    w.refusal(t, w.lead, "work_list", map[string]any{"states": "doing"}),
		"a string of work_items": text2892(w.do(t, "work_update", map[string]any{"work_items": asJSON([]any{map[string]any{"ref": ref, "state": "doing"}})})),
	}
	status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "doing"}))
	refused["PATCH"] = asString(out["detail"])
	if status != http.StatusBadRequest {
		t.Errorf("PATCH state=doing answered %d", status)
	}
	for where, text := range refused {
		for _, state := range []string{"backlog", "todo", "blocked", "closed"} {
			if !strings.Contains(text, state) {
				t.Errorf("%s: the refusal does not name %s: %q", where, state, text)
			}
		}
	}
	tools, err := w.lead.session.ListTools(t.Context(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "manage_project" && tool.Name != "search" {
			continue
		}
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		if text := string(raw); strings.Contains(text, `"doing"`) || strings.Contains(text, "Doing") || strings.Contains(text, "todo, doing") {
			t.Errorf("%s still offers Doing", tool.Name)
		}
	}
	counts, _ := w.do(t, "standing", nil)["totals"].(map[string]any)
	if _, has := counts["doing"]; has || strings.Contains(text2892(w.do(t, "standing", nil)), "in progress") {
		t.Errorf("standing still counts Doing: %v", counts)
	}
	page := w.lead.call("fetch", map[string]any{"reference": "mcp:knowledge_page:platform-projects-and-attributes", "purpose": "Acceptance #3575: the built-in page."})
	if text := text2892(page); page["found"] == false || strings.Contains(text, "doing`") || !strings.Contains(text, "work_archive") {
		t.Errorf("the built-in page on projects offers Doing or leaves the archive out: %s", firstRunes(text, 400))
	}
}

// TestIssue3575_ArchivedItemsLeaveTheBoardAndAreFoundInTheArchive: a closed and
// a Backlog item archived leave the board, the list, My work and the counts, and
// are in the Archive view and in work_list when it asks for archived items; a
// list that names a To Do and a Blocked one refuses each by name with why.
func TestIssue3575_ArchivedItemsLeaveTheBoardAndAreFoundInTheArchive(t *testing.T) {
	w := newWork3259(t, "Archive")
	closed := titled3575(t, w, "", "closed", "Order the signs", "Print the flyers")
	backlog := titled3575(t, w, "", "backlog", "Paint the gate")["Paint the gate"]
	w.do(t, "work_update", map[string]any{"ref": backlog, "assignee": devOwnerEmail})
	todo := titled3575(t, w, "", "todo", "Book the room")["Book the room"]
	blocked := titled3575(t, w, "", "blocked", "Hire the van")["Hire the van"]
	first := closed["Order the signs"]
	open := number(t, w.do(t, "my_work", nil), "count")

	one, _ := w.do(t, "work_archive", map[string]any{"ref": first})["work_item"].(map[string]any)
	if one["archived_by"] != devOwnerEmail || asString(one["archived_at"]) == "" || one["state"] != "closed" || one["outcome"] != "done" {
		t.Fatalf("work_archive of one answered %v", one)
	}
	several := []any{map[string]any{"ref": todo}, map[string]any{"ref": backlog}, map[string]any{"ref": blocked}}
	for form, items := range map[string]any{"a string of JSON": asJSON(several[:1]), "an array": several} {
		results := rows3187(t, w.do(t, "work_archive", map[string]any{"work_items": items}), "results")
		if got := asString(results[0]["error"]); !strings.Contains(got, todo+" is in To Do") {
			t.Errorf("work_items as %s: the To Do item: %v", form, results[0])
		}
		if form == "an array" {
			if len(results) != 3 || results[1]["error"] != nil || !strings.Contains(asString(results[2]["error"]), blocked+" is Blocked") {
				t.Errorf("work_items as %s: %v", form, results)
			}
		}
	}
	status, out := w.lead.rest(http.MethodPost, w.path("/work-archive"), jsonBody(t, map[string]any{"refs": []string{closed["Print the flyers"], todo, blocked}}))
	turned := rows3187(t, out, "refused")
	if status != http.StatusOK || len(asList(out["items"])) != 1 || len(turned) != 2 || turned[0]["ref"] != todo || turned[1]["ref"] != blocked {
		t.Errorf("POST work-archive of several: %d %v", status, out)
	}

	gone := []string{first, closed["Print the flyers"], backlog}
	board := text2892(rows3187(t, board3575(t, w, "?closed=all"), "items"))
	list := text2892(w.do(t, "work_list", nil))
	mine := w.do(t, "my_work", nil)
	for _, ref := range gone {
		quoted := `"reference":"` + ref + `"`
		if strings.Contains(board, quoted) || strings.Contains(list, quoted) || strings.Contains(text2892(mine), quoted) {
			t.Errorf("%s is still on the board, the list or My work", ref)
		}
	}
	if got := number(t, mine, "count"); got != open-1 {
		t.Errorf("My work counts %v, want %v without the archived one", got, open-1)
	}
	totals, _ := w.do(t, "standing", nil)["totals"].(map[string]any)
	if number(t, totals, "open") != 2 || number(t, totals, "closed_lately") != 0 {
		t.Errorf("standing counts archived items: %v", totals)
	}
	for where, page := range map[string]map[string]any{
		"the Archive view": {"work_items": archive3575(t, w, w.lead, "")["items"], "total": archive3575(t, w, w.lead, "")["total"]},
		"work_list":        w.do(t, "work_list", map[string]any{"archived": true}),
	} {
		refs := refs3575(t, page, "work_items")
		slices.Sort(refs)
		want := slices.Sorted(slices.Values(gone))
		if !slices.Equal(refs, want) || number(t, page, "total") != 3 {
			t.Errorf("%s = %v of %v, want %v", where, refs, page["total"], want)
		}
	}
	paged := w.do(t, "work_list", map[string]any{"archived": true, "limit": 1, "offset": 2})
	if len(refs3575(t, paged, "work_items")) != 1 || number(t, paged, "total") != 3 {
		t.Errorf("the third page of one: %v", paged)
	}
	if listed := refs3575(t, w.do(t, "work_list", map[string]any{"archived": false}), "work_items"); len(listed) != 2 {
		t.Errorf("work_list archived=false: %v", listed)
	}
}

// TestIssue3575_TheArchiveIsSearchedFilteredAndSorted: the Archive view finds an
// item by its title, text, discussion and reference, keeps the ones an epic,
// assignee, outcome or date names, and puts them in the order asked.
func TestIssue3575_TheArchiveIsSearchedFilteredAndSorted(t *testing.T) {
	w := newWork3259(t, "Find archived")
	phrase := "acc3575heron" + unique1579()
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Launch", "due": "2027-03-01"})["reference"])
	done := w.item(t, map[string]any{"title": "Alpha signs", "text": "Blue " + phrase + "text", "epic": epic, "state": "closed", "outcome": "done", "assignee": devOwnerEmail})
	dropped := w.item(t, map[string]any{"title": "Bravo flyers", "state": "closed", "outcome": "dropped"})
	waiting := w.item(t, map[string]any{"title": "Charlie gate", "state": "backlog"})
	if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": asString(dropped["id"]), "body": "The " + phrase + "talk was settled.",
	})); status != http.StatusCreated {
		t.Fatalf("a comment before archiving: %d %v", status, out)
	}
	a, b, c := asString(done["reference"]), asString(dropped["reference"]), asString(waiting["reference"])
	toArchive3575(t, w, a, b, c)
	today, tomorrow := time.Now().UTC().Format(time.DateOnly), time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	for query, want := range map[string][]string{
		"?q=alpha":                            {a},
		"?q=" + phrase + "text":               {a},
		"?q=" + phrase + "talk":               {b},
		"?q=" + c:                             {c},
		"?epic=" + epic:                       {a},
		"?assignee=me":                        {a},
		"?assignee=none&sort=title&order=asc": {b, c},
		"?outcome=done":                       {a},
		"?outcome=dropped":                    {b},
		"?outcome=backlog":                    {c},
		"?closed_from=" + yesterday + "&closed_to=" + tomorrow + "&sort=title&order=asc": {a, b},
		"?closed_to=2020-01-01": {},
		"?archived_from=" + yesterday + "&archived_to=" + tomorrow + "&sort=title": {c, b, a},
		"?archived_to=2020-01-01":                {},
		"?sort=reference&order=asc":              {a, b, c},
		"?sort=title&order=asc&limit=1&offset=1": {b},
	} {
		if got := refs3575(t, archive3575(t, w, w.lead, query), "items"); !slices.Equal(got, want) {
			t.Errorf("work-archive%s = %v, want %v (today is %s)", query, got, want, today)
		}
	}
	for _, bad := range []string{"?sort=rank", "?outcome=won", "?closed_to=lately"} {
		if status, out := w.lead.rest(http.MethodGet, w.path("/work-archive"+bad), http.NoBody); status != http.StatusBadRequest {
			t.Errorf("work-archive%s: %d %v", bad, status, out)
		}
	}
	if got := refs3575(t, w.do(t, "work_list", map[string]any{"archived": true, "epic": epic, "query": "alpha"}), "work_items"); !slices.Equal(got, []string{a}) {
		t.Errorf("work_list of the archive by epic and query = %v", got)
	}
}

// TestIssue3575_OnlyALeadArchives: a Member and a Viewer read and search the
// archive and are told they do not change it; their routes and their agent are
// refused, and nothing is archived.
func TestIssue3575_OnlyALeadArchives(t *testing.T) {
	w := newWork3259(t, "Lead only")
	refs := titled3575(t, w, "", "closed", "Kept", "Filed")
	toArchive3575(t, w, refs["Filed"])
	for _, role := range []string{"member", "viewer"} {
		w.member(t, emailPeer2892, role)
		page := archive3575(t, w, w.peer, "?q=filed")
		if page["can_archive"] != false || !slices.Equal(refs3575(t, page, "items"), []string{refs["Filed"]}) {
			t.Errorf("a %s's archive: %v", role, page)
		}
		_, board := w.peer.rest(http.MethodGet, w.path("/work"), http.NoBody)
		if board["can_archive"] != false {
			t.Errorf("a %s's board offers to archive: %v", role, board["can_archive"])
		}
		for command, ref := range map[string]string{"work_archive": refs["Kept"], "work_restore": refs["Filed"]} {
			if got := w.refusal(t, w.peer, command, map[string]any{"ref": ref}); !strings.Contains(got, "needs Lead") {
				t.Errorf("a %s's agent, %s: %q", role, command, got)
			}
		}
		for path, body := range map[string]map[string]any{
			"/work-archive":               {"refs": []string{refs["Kept"]}},
			"/work-restore":               {"refs": []string{refs["Filed"]}},
			"/work-archive/closed-before": {"date": "2099-01-01", "count": 1},
		} {
			if status, out := w.peer.rest(http.MethodPost, w.path(path), jsonBody(t, body)); status != http.StatusForbidden {
				t.Errorf("a %s's POST %s: %d %v", role, path, status, out)
			}
		}
		if status, _ := w.peer.rest(http.MethodGet, w.path("/work-archive/closed-before?date=2099-01-01"), http.NoBody); status != http.StatusForbidden {
			t.Errorf("a %s's count: %d", role, status)
		}
	}
	if board := board3575(t, w, ""); board["can_archive"] != true {
		t.Errorf("a Lead's board does not offer to archive")
	}
	if got := column3259(t, board3575(t, w, ""), "closed"); !slices.Equal(got, []string{refs["Kept"]}) {
		t.Errorf("the refused calls changed the board: %v", got)
	}
}

// TestIssue3575_ARestoredItemIsWhole: a restored item has the reference, text,
// discussion, state, outcome and epic it had and is last in its column; both
// changes are in its history and on the Timeline.
func TestIssue3575_ARestoredItemIsWhole(t *testing.T) {
	w := newWork3259(t, "Restore")
	epic := w.do(t, "epic_create", map[string]any{"title": "Launch", "due": "2027-03-01"})
	made := w.item(t, map[string]any{"title": "Order the signs", "text": "Two, by the door.", "epic": asString(epic["reference"]), "state": "closed", "outcome": "dropped"})
	ref, id := asString(made["reference"]), asString(made["id"])
	if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "No longer needed.",
	})); status != http.StatusCreated {
		t.Fatalf("a comment: %d %v", status, out)
	}
	later := titled3575(t, w, "", "closed", "Later")["Later"]
	toArchive3575(t, w, ref)
	if got := w.get(t, w.lead, ref); got["archived_by"] != devOwnerEmail || asString(got["archived_at"]) == "" {
		t.Errorf("the reference of an archived item opens %v", got)
	}
	for form, args := range map[string]map[string]any{"ref": {"ref": ref}, "an array": {"work_items": []any{map[string]any{"ref": ref}}}, "a string of JSON": {"work_items": asJSON([]any{map[string]any{"ref": ref}})}} {
		w.do(t, "work_restore", args)
		got := w.get(t, w.lead, ref)
		if got["archived_at"] != nil || got["id"] != id || got["text"] != made["text"] || got["state"] != "closed" || got["outcome"] != "dropped" || got["epic"] != epic["id"] {
			t.Errorf("restored by %s: %v", form, got)
		}
		if order := column3259(t, board3575(t, w, ""), "closed"); !slices.Equal(order, []string{later, ref}) {
			t.Errorf("restored by %s: Closed = %v, want it last", form, order)
		}
		toArchive3575(t, w, ref)
	}
	if status, out := w.lead.rest(http.MethodPost, w.path("/work-restore"), jsonBody(t, map[string]any{"refs": []string{ref, later}})); status != http.StatusOK ||
		len(asList(out["items"])) != 1 || len(asList(out["refused"])) != 1 {
		t.Errorf("POST work-restore: %d %v", status, out)
	}
	if _, threads := w.lead.rest(http.MethodGet, "/api/v1/portal/threads?target_type=knowledge_page&knowledge_page_id="+id, http.NoBody); !strings.Contains(text2892(threads), "No longer needed.") {
		t.Errorf("the discussion after the restore: %v", threads)
	}
	history := text2892(w.get(t, w.lead, ref)["history"])
	timeline := text2892(w.do(t, "timeline", map[string]any{"limit": 200}))
	for _, action := range []string{"work_archived", "work_restored"} {
		if !strings.Contains(history, action) || !strings.Contains(timeline, action) {
			t.Errorf("%s is not in both the item's history and the Timeline", action)
		}
	}
}

// TestIssue3575_AnEpicKeepsItsProgress: a dated epic reads four of five closed
// before and after its closed items are archived; one whose only open item is an
// archived Backlog one closes, and that item is not restored into it until it is
// open again. An item blocked by an archived one still names it.
func TestIssue3575_AnEpicKeepsItsProgress(t *testing.T) {
	w := newWork3259(t, "Progress")
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Launch", "due": "2027-03-01"})["reference"])
	closed := titled3575(t, w, epic, "closed", "a", "b", "c", "d")
	open := titled3575(t, w, epic, "backlog", "e")["e"]
	progress := func(when string, wantClosed, wantTotal float64) {
		t.Helper()
		counts, _ := w.get(t, w.lead, epic)["counts"].(map[string]any)
		if number(t, counts, "closed") != wantClosed || number(t, counts, "total") != wantTotal {
			t.Errorf("%s the epic reads %v of %v, want %v of %v", when, counts["closed"], counts["total"], wantClosed, wantTotal)
		}
	}
	w.do(t, "work_update", map[string]any{"ref": open, "state": "blocked", "blocked_reason": "Needs a", "blocked_by": closed["a"]})
	progress("before", 4, 5)
	toArchive3575(t, w, closed["a"], closed["b"], closed["c"], closed["d"])
	progress("after", 4, 5)
	by, _ := w.get(t, w.lead, open)["blocked_by"].(map[string]any)
	if by["reference"] != closed["a"] || by["archived"] != true {
		t.Errorf("the item an archived one blocks names %v", by)
	}
	if got := w.refusal(t, w.lead, "epic_update", map[string]any{"ref": epic, "epic_status": "closed"}); !strings.Contains(got, "open work item") {
		t.Errorf("closing an epic with an open item: %q", got)
	}
	w.do(t, "work_update", map[string]any{"ref": open, "state": "backlog"})
	toArchive3575(t, w, open)
	progress("with the Backlog item archived", 4, 4)
	w.do(t, "epic_update", map[string]any{"ref": epic, "epic_status": "closed"})
	if got := w.refusal(t, w.lead, "work_restore", map[string]any{"ref": open}); !strings.Contains(got, "reopen the epic first") {
		t.Errorf("restoring an open item into a closed epic: %q", got)
	}
}

// TestIssue3575_SearchLeavesArchivedWorkOutUntilAsked: search of work answers an
// archived item only with archived=true, and marks it.
func TestIssue3575_SearchLeavesArchivedWorkOutUntilAsked(t *testing.T) {
	w := newWork3259(t, "Search archived")
	word := "acc3575plover" + unique1579()
	refs := titled3575(t, w, "", "closed", "Live "+word, "Filed "+word)
	toArchive3575(t, w, refs["Filed "+word])
	for asked, args := range map[string]map[string]any{"left out": {}, "false": {"archived": false}, "true": {"archived": true}} {
		args["intent"], args["sources"], args["limit"], args["purpose"] = word, []any{"work"}, 50, "Checking where archived work items are answered in search."
		marked := map[string]bool{}
		for _, g := range rows3187(t, w.lead.call("search", args), "groups") {
			for _, h := range rows3187(t, g, "hits") {
				marked[asString(h["text"])] = h["archived"] == true
			}
		}
		want := 1
		if asked == "true" {
			want = 2
		}
		if len(marked) != want {
			t.Errorf("archived %s: %v", asked, marked)
		}
		for text, archived := range marked {
			if archived != strings.Contains(text, "Filed ") {
				t.Errorf("archived %s: %q is marked archived=%v", asked, text, archived)
			}
		}
	}
}

// TestIssue3575_AnArchivedItemIsOnlyRead: a change of its text, state or due
// date, a comment, a reply and an attribute are each refused, saying to restore
// it first, and none is saved.
func TestIssue3575_AnArchivedItemIsOnlyRead(t *testing.T) {
	w := newWork3259(t, "Read only")
	it := w.item(t, map[string]any{"title": "Order the signs", "text": "Two.", "state": "closed", "outcome": "done"})
	ref, id := asString(it["reference"]), asString(it["id"])
	status, thread := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "Agreed.",
	}))
	if status != http.StatusCreated {
		t.Fatalf("a comment: %d %v", status, thread)
	}
	tid := asString(thread["id"])
	toArchive3575(t, w, ref)
	for what, change := range map[string]map[string]any{
		"title": {"title": "Changed"}, "text": {"text": "Changed"}, "state": {"state": "todo"}, "due": {"due": "2027-01-01"}, "rank": {"rank": 1},
	} {
		if status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, change)); status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "restores it before") {
			t.Errorf("a change of the %s: %d %v", what, status, out)
		}
	}
	if got := w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "title": "Changed"}); !strings.Contains(got, "a Lead restores it before it can be changed") {
		t.Errorf("work_update of an archived item: %q", got)
	}
	for what, req := range map[string][3]any{
		"a new comment": {http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "Late."}},
		"a reply":       {http.MethodPost, "/api/v1/portal/threads/" + tid + "/events", map[string]any{"event_type": "comment", "body": "Late."}},
		"an edit":       {http.MethodPatch, "/api/v1/portal/threads/" + tid, map[string]any{"title": "Late."}},
		"a deletion":    {http.MethodDelete, "/api/v1/portal/threads/" + tid, map[string]any{}},
	} {
		if status, out := w.lead.rest(asString(req[0]), asString(req[1]), jsonBody(t, req[2])); status != http.StatusConflict || !strings.Contains(text2892(out), "restores it first") {
			t.Errorf("%s on an archived item: %d %v", what, status, out)
		}
	}
	got := w.get(t, w.lead, ref)
	if got["title"] != "Order the signs" || got["text"] != "Two." || got["state"] != "closed" {
		t.Errorf("a refused change was saved: %v", got)
	}
}

// TestIssue3575_AnArchivedItemIsHiddenAsOneThatDoesNotExist: someone off the
// team gets, for an archived item's reference, the answer a reference that does
// not exist gets, on every command and route, and no archive.
func TestIssue3575_AnArchivedItemIsHiddenAsOneThatDoesNotExist(t *testing.T) {
	w := newWork3259(t, "Hidden")
	word := "acc3575wren" + unique1579()
	ref := titled3575(t, w, "", "closed", word)[word]
	toArchive3575(t, w, ref)
	missing := w.key + "-9999"
	for _, command := range []string{"work_get", "work_archive", "work_restore", "work_update"} {
		answers := []string{}
		for _, r := range []string{ref, missing} {
			text := refused2892(t, w.outside, map[string]any{"command": command, "ref": r})
			answers = append(answers, strings.ReplaceAll(withoutHint3259(text), r, "<ref>"))
		}
		if answers[0] != answers[1] {
			t.Errorf("%s tells a hidden archived item from a missing one: %q", command, answers)
		}
	}
	for _, r := range []string{ref, missing} {
		if status, _ := w.outside.rest(http.MethodGet, "/api/v1/portal/work/"+r, http.NoBody); status != http.StatusNotFound {
			t.Errorf("GET work/%s from off the team: %d", r, status)
		}
	}
	for _, path := range []string{"/work-archive", "/work-archive?q=" + word, "/work-archive/closed-before?date=2099-01-01"} {
		if status, out := w.outside.rest(http.MethodGet, w.path(path), http.NoBody); status != http.StatusNotFound || strings.Contains(text2892(out), word) {
			t.Errorf("GET %s from off the team: %d %v", path, status, out)
		}
	}
	found := w.outside.call("search", map[string]any{"intent": word, "sources": []any{"work"}, "archived": true, "purpose": "Checking that hidden archived work is not answered."})
	if strings.Contains(text2892(found["groups"]), ref) {
		t.Errorf("search answers a hidden archived item: %v", found)
	}
	all := refs3575(t, w.outside.call("manage_project", map[string]any{"command": "work_list", "archived": true, "query": word}), "work_items")
	if len(all) != 0 {
		t.Errorf("work_list archived=true across projects answers a hidden item: %v", all)
	}
}

// seed3575 writes n closed work items straight into the project's Ongoing work,
// closed on a day, archived or not: more than a criterion can add one by one.
func seed3575(t *testing.T, w *work3259, n int, closedOn string, archived bool) {
	t.Helper()
	db := devDB(t)
	tag := unique1579()
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []struct {
		text string
		args []any
	}{
		{`INSERT INTO portal_knowledge_pages (id, title, summary, body, created_by, created_email, updated_by, current_version, project_id, work_kind)
		  SELECT 'kp_s' || $1 || '_' || i, 'Seeded ' || i, '', '', $2, $2, $2, 1, $3, 'work_item' FROM generate_series(1, $4::int) i`, []any{tag, devOwnerEmail, w.id, n}},
		{`INSERT INTO project_work (page_id, project_id, kind, number, epic_id, created_by, rank, archived_at, archived_by, archived_closed)
		  SELECT 'kp_s' || $1 || '_' || i, $2, 'work_item', p.work_next + i - 1,
		         (SELECT page_id FROM project_work WHERE project_id = $2 AND kind = 'epic' AND perpetual LIMIT 1), $3, 1000 + i,
		         CASE WHEN $5 THEN NOW() END, CASE WHEN $5 THEN $3 ELSE '' END, $5
		    FROM projects p, generate_series(1, $4::int) i WHERE p.id = $2`, []any{tag, w.id, devOwnerEmail, n, archived}},
		{`UPDATE projects SET work_next = work_next + $2 WHERE id = $1`, []any{w.id, n}},
		{`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text, set_by, set_at)
		  SELECT 'atv_s' || $1 || '_' || i, 'knowledge_page', 'kp_s' || $1 || '_' || i, 'atr_work_state', 0, 'ato_work_closed', 'ato_work_closed', $2, $3::timestamptz
		    FROM generate_series(1, $4::int) i`, []any{tag, devOwnerEmail, closedOn + "T12:00:00Z", n}},
	} {
		if _, err := tx.ExecContext(context.WithoutCancel(t.Context()), q.text, q.args...); err != nil {
			t.Fatalf("seeding %d items: %v", n, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// TestIssue3575_ArchiveClosedBeforeTakesExactlyTheNumberShown: the number is
// shown first; 2,000 items are archived in the one request, and the ones closed
// on the day or after stay. A number that is no longer right archives nothing
// and says the one it is.
func TestIssue3575_ArchiveClosedBeforeTakesExactlyTheNumberShown(t *testing.T) {
	w := newWork3259(t, "Clear closed")
	seed3575(t, w, 2000, "2026-10-31", false)
	seed3575(t, w, 3, "2026-11-01", false)
	backlog := titled3575(t, w, "", "backlog", "Not closed")["Not closed"]
	const path = "/work-archive/closed-before"
	status, shown := w.lead.rest(http.MethodGet, w.path(path+"?date=2026-11-01"), http.NoBody)
	if status != http.StatusOK || number(t, shown, "count") != 2000 || shown["archived"] != false {
		t.Fatalf("the number shown: %d %v", status, shown)
	}
	status, out := w.lead.rest(http.MethodPost, w.path(path), jsonBody(t, map[string]any{"date": "2026-11-01", "count": 1999}))
	if status != http.StatusConflict || !strings.Contains(asString(out["detail"]), "is now 2000, not 1999") {
		t.Errorf("a number that is no longer right: %d %v", status, out)
	}
	if got := number(t, archive3575(t, w, w.lead, ""), "total"); got != 0 {
		t.Errorf("the refused call archived %v", got)
	}
	start := time.Now()
	status, out = w.lead.rest(http.MethodPost, w.path(path), jsonBody(t, map[string]any{"date": "2026-11-01", "count": 2000}))
	if status != http.StatusOK || number(t, out, "count") != 2000 || out["archived"] != true {
		t.Fatalf("archiving them: %d %v", status, out)
	}
	t.Logf("2,000 items were archived in %s", time.Since(start))
	if got := number(t, archive3575(t, w, w.lead, ""), "total"); got != 2000 {
		t.Errorf("the archive holds %v", got)
	}
	board := board3575(t, w, "?closed=all")
	if got := column3259(t, board, "closed"); len(got) != 3 {
		t.Errorf("Closed holds %d after, want the 3 closed on the day", len(got))
	}
	if got := column3259(t, board, "backlog"); !slices.Equal(got, []string{backlog}) {
		t.Errorf("Backlog after: %v", got)
	}
	if status, out := w.lead.rest(http.MethodGet, w.path(path+"?date=soon"), http.NoBody); status != http.StatusBadRequest {
		t.Errorf("a date that is not one: %d %v", status, out)
	}
}

// timed3575 is a call that reads path in w as its Lead and says how long it took.
func timed3575(t *testing.T, w *work3259, path string) func() time.Duration {
	return func() time.Duration {
		start := time.Now()
		if status, out := w.lead.rest(http.MethodGet, w.path(path), http.NoBody); status != http.StatusOK {
			t.Fatalf("GET %s: %d %v", path, status, out)
		}
		return time.Since(start)
	}
}

// TestIssue3575_TheArchiveDoesNotSlowTheBoard: with 5,000 archived items the
// board opens as fast as one with none, and every way of reading the archive
// adds less than a second to what a board takes.
func TestIssue3575_TheArchiveDoesNotSlowTheBoard(t *testing.T) {
	empty, w := newWork3259(t, "None archived"), newWork3259(t, "Five thousand")
	for i := range 2 {
		titled3575(t, empty, "", "todo", fmt.Sprintf("Open %d", i))
		titled3575(t, w, "", "todo", fmt.Sprintf("Open %d", i))
	}
	seed3575(t, w, 5000, "2026-10-31", true)
	reader := connectLatency(t, w.admin, devOwnerEmail)
	empty.lead, w.lead = reader, reader
	board := timed3575(t, empty, "/work")
	compare := func(what, path string, rounds, block int, step time.Duration) {
		t.Helper()
		full, call := timed3575(t, w, path), board
		compareLatency(t, latencyCase{
			What: what, Rounds: rounds, Block: block, Allowed: 0.10, AllowedAbsolute: step,
			Set: func(treatment bool) {
				call = board
				if treatment {
					call = full
				}
			},
			Call: func() time.Duration { return call() },
		})
	}
	compare("the board with 5,000 archived items", "/work", 7, 15, 5*time.Millisecond)
	for _, query := range []string{"", "?q=seeded+4999", "?sort=title&order=asc&offset=4950", "?sort=closed", "?outcome=backlog"} {
		compare("work-archive"+query, "/work-archive"+query, 3, 3, time.Second)
	}
	if got := number(t, archive3575(t, w, w.lead, ""), "total"); got != 5000 {
		t.Errorf("the archive holds %v", got)
	}
}
