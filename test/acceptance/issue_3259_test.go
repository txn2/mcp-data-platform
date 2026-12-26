//go:build integration

package acceptance

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3259: a project's epics and work items. A person reads and
// changes them on the project's Work tab and a work item's page, which call the
// portal routes these criteria call; an agent through manage_project.
//
// The project is the owner's, with the peer as a Member or a Viewer as each
// criterion needs; the outsider is on no team.
//
// Wire forms: manage_project's work commands take project, ref, epic, title,
// text, state, assignee, due, blocked_reason, blocked_by, outcome, owner,
// epic_status, sub_project, key, before and after as JSON strings, late, open
// and ongoing as JSON booleans, base_version as a JSON integer and rank as a
// JSON number (whole and fractional), on the call and in a work_items entry;
// work_items is sent as a JSON array of objects and as that array in
// a string of JSON, and states as a JSON array of strings, as that array in a
// string of JSON and as one word in a string, which are the forms their schema
// admits. The portal's routes take JSON objects (POST and PATCH work, POST
// epics, PUT work-key), whose base_version is a JSON integer, rank a JSON
// number and ongoing a JSON boolean, and their filters, closed=all among
// them, in the query; the admin attribute
// routes take their JSON objects, and the knowledge page PUT its JSON object.

// work3259 is a project led by the owner, with its own key.
type work3259 struct {
	id, key       string
	admin, lead   *client
	peer, outside *client
}

func newWork3259(t *testing.T, name string) *work3259 {
	t.Helper()
	w := &work3259{admin: connect(t), lead: connectAs(t, keyOwner2892), peer: connectAs(t, keyPeer2892), outside: connectAs(t, keyOutsider2892)}
	w.id = project2892(t, w.lead, name, "")
	// A key of its own, so a reference names this project's item and no other
	// project the owner leads in the suite.
	w.key = fmt.Sprintf("A%07d", time.Now().UnixNano()%10_000_000)
	if got := w.do(t, "set_key", map[string]any{"key": w.key}); got["key"] != w.key {
		t.Fatalf("set_key answered %v", got)
	}
	return w
}

func (w *work3259) path(rest string) string { return "/api/v1/portal/projects/" + w.id + rest }

// do is a manage_project command on the project, as the Lead's agent.
func (w *work3259) do(t *testing.T, command string, args map[string]any) map[string]any {
	t.Helper()
	send := map[string]any{"command": command, "project": w.id}
	maps.Copy(send, args)
	return w.lead.call("manage_project", send)
}

// refusal is c's manage_project command refused, and its text.
func (w *work3259) refusal(t *testing.T, c *client, command string, args map[string]any) string {
	t.Helper()
	send := map[string]any{"command": command, "project": w.id}
	maps.Copy(send, args)
	return refused2892(t, c, send)
}

func (w *work3259) member(t *testing.T, email, role string) {
	t.Helper()
	w.do(t, "set_member", map[string]any{"email": email, "role": role})
}

// item creates one work item as the Lead's agent and gives it.
func (w *work3259) item(t *testing.T, args map[string]any) map[string]any {
	t.Helper()
	answer := w.do(t, "work_create", args)
	out, _ := answer["work_item"].(map[string]any)
	if asString(out["reference"]) == "" {
		t.Fatalf("work_create answered no reference: %v", answer)
	}
	return out
}

func (w *work3259) get(t *testing.T, c *client, ref string) map[string]any {
	t.Helper()
	out := c.call("manage_project", map[string]any{"command": "work_get", "project": w.id, "ref": ref})
	it, _ := out["work_item"].(map[string]any)
	if it == nil {
		it, _ = out["epic"].(map[string]any)
	}
	if it == nil {
		t.Fatalf("work_get %s answered %v", ref, out)
	}
	return it
}

// TestIssue3259_ANewProjectStartsWithOngoingWork: a new project has one epic,
// "Ongoing work", perpetual and active, on the tool and the Work tab; after the
// upgrade every project an administrator reads has one too.
func TestIssue3259_ANewProjectStartsWithOngoingWork(t *testing.T) {
	w := newWork3259(t, "Website")
	epics := rows3187(t, w.do(t, "epics", nil), "epics")
	if len(epics) != 1 || epics[0]["title"] != "Ongoing work" || epics[0]["perpetual"] != true || epics[0]["status"] != "active" {
		t.Fatalf("a new project's epics = %v, want one active ongoing epic", epics)
	}
	status, board := w.lead.rest(http.MethodGet, w.path("/work"), http.NoBody)
	if status != http.StatusOK || len(rows3187(t, board, "epics")) != 1 || board["poll_seconds"] != float64(15) {
		t.Fatalf("the Work tab: %d %v", status, board)
	}
	for _, p := range rows3187(t, w.admin.call("manage_project", map[string]any{"command": "list"}), "projects") {
		id := asString(p["id"])
		active := 0
		for _, e := range rows3187(t, w.admin.call("manage_project", map[string]any{"command": "epics", "project": id}), "epics") {
			if e["perpetual"] == true && e["status"] == "active" {
				active++
			}
		}
		if active == 0 {
			t.Errorf("project %s has no active ongoing epic after the upgrade", id)
		}
	}
}

// TestIssue3259_AnAgentCreatesAnEpicAndItsWorkInOneCall: an agent creates an
// epic and three work items in one call, in each form work_items admits, moves
// one to Blocked, assigns it and reads it back with its reference, state,
// assignee and due date.
func TestIssue3259_AnAgentCreatesAnEpicAndItsWorkInOneCall(t *testing.T) {
	w := newWork3259(t, "Survey")
	w.member(t, emailPeer2892, "member")
	epic := w.do(t, "epic_create", map[string]any{"title": "Spring survey", "due": "2027-03-01"})
	ref := asString(epic["reference"])
	if !strings.HasPrefix(ref, w.key+"-") || epic["status"] != "open" || epic["owner"] != devOwnerEmail {
		t.Fatalf("epic_create answered %v", epic)
	}
	three := []any{
		map[string]any{"title": "Write the questions", "epic": ref},
		map[string]any{"title": "Pick the panel", "epic": ref, "state": "todo"},
		map[string]any{"title": "Send the survey", "epic": ref, "due": "2027-02-15"},
	}
	for form, items := range map[string]any{"an array": three, "a string of JSON": asJSON(three)} {
		out := w.do(t, "work_create", map[string]any{"work_items": items})
		results := rows3187(t, out, "results")
		if len(results) != 3 {
			t.Fatalf("work_items as %s: %v", form, out)
		}
		for _, r := range results {
			if r["error"] != nil {
				t.Errorf("work_items as %s refused one: %v", form, r)
			}
		}
	}
	send := w.item(t, map[string]any{"title": "Book the room", "epic": ref, "due": "2027-02-20"})
	sref := asString(send["reference"])
	w.do(t, "work_update", map[string]any{"ref": sref, "state": "blocked", "blocked_reason": "Waiting for the room list", "assignee": emailPeer2892})
	got := w.get(t, w.lead, sref)
	if got["reference"] != sref || got["state"] != "blocked" || got["assignee"] != emailPeer2892 || got["due"] != "2027-02-20" || got["epic"] != epic["id"] {
		t.Errorf("work_get %s = %v", sref, got)
	}
	status, view := w.peer.rest(http.MethodGet, "/api/v1/portal/work/"+sref, http.NoBody)
	if item, _ := view["work_item"].(map[string]any); status != http.StatusOK || item["state"] != "blocked" {
		t.Errorf("the address bar's reference: %d %v", status, view)
	}
	for form, states := range map[string]any{"an array": []any{"blocked"}, "a string of JSON": `["blocked"]`, "one word": "blocked"} {
		list := rows3187(t, w.do(t, "work_list", map[string]any{"states": states, "epic": ref}), "work_items")
		if len(list) != 1 || list[0]["reference"] != sref {
			t.Errorf("work_list states as %s = %v", form, list)
		}
	}
	mine := rows3187(t, w.peer.call("manage_project", map[string]any{"command": "work_list", "assignee": "me", "project": w.id}), "work_items")
	if len(mine) != 1 || mine[0]["reference"] != sref {
		t.Errorf("work_list assignee=me for the peer = %v", mine)
	}
}

// TestIssue3259_BlockedAndClosedNameWhatIsMissing: Blocked with no reason and
// Closed with no outcome are refused, each naming what is missing, on the tool
// and in the portal.
func TestIssue3259_BlockedAndClosedNameWhatIsMissing(t *testing.T) {
	w := newWork3259(t, "Launch")
	ref := asString(w.item(t, map[string]any{"title": "Order the signs"})["reference"])
	for state, missing := range map[string]string{"blocked": "Blocked needs a reason", "closed": "Closed needs an outcome"} {
		if got := w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "state": state}); !strings.Contains(got, missing) {
			t.Errorf("work_update to %s: %q, want it to say %q", state, got, missing)
		}
		status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": state}))
		if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), missing) {
			t.Errorf("PATCH to %s: %d %v", state, status, out)
		}
	}
	w.do(t, "work_update", map[string]any{"ref": ref, "state": "blocked", "blocked_reason": "The printer is closed"})
	w.do(t, "work_update", map[string]any{"ref": ref, "state": "closed", "outcome": "done"})
	if got := w.get(t, w.lead, ref); got["state"] != "closed" || got["outcome"] != "done" {
		t.Errorf("after closing: %v", got)
	}
}

// TestIssue3259_MovingKeepsTheItemAndStaysInItsProject: moving a work item to
// another epic keeps its text, discussion, history and reference; moving it to
// an epic of another project is refused.
func TestIssue3259_MovingKeepsTheItemAndStaysInItsProject(t *testing.T) {
	w := newWork3259(t, "Move")
	other := newWork3259(t, "Elsewhere")
	it := w.item(t, map[string]any{"title": "Draft the plan", "text": "Steps:\n- one\n- two"})
	ref, id := asString(it["reference"]), asString(it["id"])
	w.do(t, "work_update", map[string]any{"ref": ref, "state": "todo"})
	status, thread := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": id, "body": "Kept when it moves.",
	}))
	if status != http.StatusCreated {
		t.Fatalf("a reply on the work item: %d %v", status, thread)
	}
	epic := asString(w.do(t, "epic_create", map[string]any{"title": "Phase two"})["reference"])
	w.do(t, "work_update", map[string]any{"ref": ref, "epic": epic})
	got := w.get(t, w.lead, ref)
	if got["reference"] != ref || got["id"] != id || !strings.Contains(asString(got["text"]), "- two") || got["epic_reference"] != epic {
		t.Errorf("after the move: %v", got)
	}
	actions := []string{}
	for _, h := range asList(got["history"]) {
		actions = append(actions, asString(h["action"]))
	}
	if !strings.Contains(strings.Join(actions, " "), "work_state") || !strings.Contains(strings.Join(actions, " "), "work_moved") {
		t.Errorf("the history after the move: %v", actions)
	}
	if status, out := w.lead.rest(http.MethodGet, "/api/v1/portal/threads/"+asString(thread["id"])+"/events", http.NoBody); status != http.StatusOK || !strings.Contains(text2892(out), "Kept when it moves.") {
		t.Errorf("the discussion after the move: %d %v", status, out)
	}
	// The Lead leads both projects, so the other epic is one they open.
	foreign := asString(rows3187(t, other.do(t, "epics", nil), "epics")[0]["id"])
	if got := w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "epic": foreign}); !strings.Contains(got, "only between epics of its own project") {
		t.Errorf("a move to another project's epic: %q", got)
	}
}

// TestIssue3259_AnAssigneeChangeShowsBeforeAndAfter: a change of assignee
// shows the person before and after on the item and on the Timeline, and says
// whether an agent made it.
func TestIssue3259_AnAssigneeChangeShowsBeforeAndAfter(t *testing.T) {
	w := newWork3259(t, "Assign")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Call the venue", "assignee": devOwnerEmail})["reference"])
	w.do(t, "work_update", map[string]any{"ref": ref, "assignee": emailPeer2892})
	status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"assignee": devOwnerEmail}))
	if status != http.StatusOK {
		t.Fatalf("reassigning in the portal: %d %v", status, out)
	}
	type change struct {
		from, to string
		agent    bool
	}
	got := []change{}
	for _, h := range asList(w.get(t, w.lead, ref)["history"]) {
		if h["action"] == "work_assigned" {
			got = append(got, change{asString(h["from"]), asString(h["to"]), h["agent"] == true})
		}
	}
	want := []change{{"", devOwnerEmail, true}, {devOwnerEmail, emailPeer2892, true}, {emailPeer2892, devOwnerEmail, false}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the item's assignee history = %v, want %v", got, want)
	}
	entries := rows3187(t, w.do(t, "timeline", map[string]any{"limit": 200}), "entries")
	seen := 0
	for _, e := range entries {
		if e["action"] != "work_assigned" {
			continue
		}
		seen++
		summary := asString(e["summary"])
		if strings.Contains(summary, "instead of") && !strings.Contains(summary, emailPeer2892) {
			t.Errorf("a Timeline entry leaves out a person: %q", summary)
		}
		if e["actor"] == emailPeer2892 && e["agent"] != false {
			t.Errorf("the portal change is marked as an agent's: %v", e)
		}
		if !strings.Contains(asString(e["path"]), "/work/") {
			t.Errorf("the entry does not open the item: %v", e)
		}
	}
	if seen != 3 {
		t.Errorf("the Timeline holds %d assignee changes, want 3: %v", seen, entries)
	}
}

// TestIssue3259_AnOngoingEpicIsNeverClosedOrDated: a perpetual epic cannot be
// closed or given a due date, and the project's last active one cannot be
// archived.
func TestIssue3259_AnOngoingEpicIsNeverClosedOrDated(t *testing.T) {
	w := newWork3259(t, "Ongoing")
	ongoing := asString(rows3187(t, w.do(t, "epics", nil), "epics")[0]["reference"])
	for what, c := range map[string]struct {
		args map[string]any
		says string
	}{
		"closed":   {map[string]any{"epic_status": "closed"}, "never closed"},
		"dated":    {map[string]any{"due": "2027-01-01"}, "no due date"},
		"archived": {map[string]any{"epic_status": "archived"}, "the last"},
	} {
		send := map[string]any{"ref": ongoing}
		maps.Copy(send, c.args)
		if got := w.refusal(t, w.lead, "epic_update", send); !strings.Contains(got, c.says) {
			t.Errorf("the ongoing epic %s: %q, want it to say %q", what, got, c.says)
		}
	}
	status, out := w.lead.rest(http.MethodPatch, w.path("/work/"+ongoing), jsonBody(t, map[string]any{"status": "archived"}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "the last") {
		t.Errorf("archiving the last ongoing epic in the portal: %d %v", status, out)
	}
}

// TestIssue3259_AViewerReadsAndCannotChange: a Viewer reads the board and an
// item and joins its discussion, and a change of state is refused on the tool
// and the route; a Member's goes through.
func TestIssue3259_AViewerReadsAndCannotChange(t *testing.T) {
	w := newWork3259(t, "Viewer")
	w.member(t, emailPeer2892, "viewer")
	it := w.item(t, map[string]any{"title": "Print the flyers"})
	ref := asString(it["reference"])
	if status, board := w.peer.rest(http.MethodGet, w.path("/work"), http.NoBody); status != http.StatusOK || board["can_write"] != false {
		t.Errorf("a Viewer's board: %d %v", status, board)
	}
	if status, out := w.peer.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "comment", "target_type": "knowledge_page", "knowledge_page_id": asString(it["id"]), "body": "A Viewer's reply.",
	})); status != http.StatusCreated {
		t.Errorf("a Viewer joining the discussion: %d %v", status, out)
	}
	if got := w.refusal(t, w.peer, "work_update", map[string]any{"ref": ref, "state": "todo"}); !strings.Contains(got, "Member or Lead") {
		t.Errorf("a Viewer's work_update: %q", got)
	}
	if status, _ := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "todo"})); status != http.StatusForbidden {
		t.Errorf("a Viewer's PATCH answered %d, want 403", status)
	}
	w.member(t, emailPeer2892, "member")
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "todo"})); status != http.StatusOK {
		t.Errorf("a Member's PATCH: %d %v", status, out)
	}
}

// TestIssue3259_TheBuiltInGroupsAreLocked: an administrator's attempt to
// rename, delete or reorder a built-in group or its attributes is refused by
// the admin routes the portal's Attributes page calls.
func TestIssue3259_TheBuiltInGroupsAreLocked(t *testing.T) {
	admin := connect(t)
	const groups = "/api/v1/admin/attribute-groups"
	_, list := admin.rest(http.MethodGet, groups, http.NoBody)
	keys := []string{}
	builtin := 0
	for _, g := range asList(list["groups"]) {
		keys = append(keys, asString(g["key"]))
		if g["builtin"] == true {
			builtin++
		}
	}
	if builtin < 2 {
		t.Fatalf("the built-in groups are not marked: %v", list)
	}
	for _, key := range []string{"project-work-item", "project-epic"} {
		for what, req := range map[string]struct {
			method, path string
			body         any
		}{
			"rename":             {http.MethodPut, groups + "/" + key, map[string]any{"label": "Renamed", "kinds": []string{"knowledge_page"}}},
			"delete":             {http.MethodDelete, groups + "/" + key, nil},
			"reorder attributes": {http.MethodPut, groups + "/" + key + "/attribute-order", map[string]any{"keys": []string{"due", "state"}}},
			"add an attribute":   {http.MethodPost, groups + "/" + key + "/attributes", map[string]any{"label": "Extra", "type": "text"}},
		} {
			body := io.Reader(http.NoBody)
			if req.body != nil {
				body = jsonBody(t, req.body)
			}
			status, out := admin.rest(req.method, req.path, body)
			if succeeded(status) || !strings.Contains(text2892(out), "built in") {
				t.Errorf("%s %s: %d %v", what, key, status, out)
			}
		}
	}
	// The Attributes page sends every key: in place, a built-in group is no
	// change; moved, the order is refused.
	if status, out := admin.rest(http.MethodPut, groups+"-order", jsonBody(t, map[string]any{"keys": keys})); !succeeded(status) {
		t.Errorf("an order leaving the built-in groups in place: %d %v", status, out)
	}
	at := slices.Index(keys, "project-work-item")
	moved := slices.Insert(slices.Delete(slices.Clone(keys), at, at+1), (at+1)%len(keys), "project-work-item")
	if status, out := admin.rest(http.MethodPut, groups+"-order", jsonBody(t, map[string]any{"keys": moved})); succeeded(status) || !strings.Contains(text2892(out), "built in") {
		t.Errorf("an order moving a built-in group: %d %v", status, out)
	}
}

// TestIssue3259_WorkIsNotKnowledge: epics and work items are not in the
// Knowledge lists or in ordinary knowledge results.
func TestIssue3259_WorkIsNotKnowledge(t *testing.T) {
	w := newWork3259(t, "Knowledge")
	p := page3042("Quillmere" + unique1579())
	it := w.item(t, map[string]any{"title": p.store + " refunds", "text": p.body})
	status, created := w.lead.rest(http.MethodPost, w.path("/knowledge"), jsonBody(t, map[string]any{"title": p.store + " refunds", "body": p.body}))
	if status != http.StatusCreated {
		t.Fatalf("the ordinary project page: %d %v", status, created)
	}
	for _, route := range []string{"/api/v1/portal/knowledge-pages?limit=200&search=" + p.store, w.path("/knowledge")} {
		_, out := w.lead.rest(http.MethodGet, route, http.NoBody)
		if strings.Contains(text2892(out), asString(it["id"])) {
			t.Errorf("%s lists the work item: %v", route, out)
		}
	}
	found := w.lead.call("search", map[string]any{"intent": p.store + " refunds", "sources": []any{"knowledge_pages"}, "limit": 50, "purpose": "Checking that a work item is never answered as a knowledge page."})
	if strings.Contains(text2892(found), asString(it["id"])) {
		t.Errorf("knowledge search answers the work item: %v", found)
	}
}

// TestIssue3259_AWorkItemChangesOnlyThroughItsWork: the knowledge page routes
// refuse to edit or delete an epic or a work item, even for an administrator,
// so a credential never reaches one past the work checks and no change skips
// its version or its history; the item is unchanged and still served.
func TestIssue3259_AWorkItemChangesOnlyThroughItsWork(t *testing.T) {
	w := newWork3259(t, "Pages")
	it := w.item(t, map[string]any{"title": "Fix the login form"})
	ref, id := asString(it["reference"]), asString(it["id"])
	route := "/api/v1/portal/knowledge-pages/" + id
	status, out := w.admin.rest(http.MethodPut, route, jsonBody(t, map[string]any{"title": "Overwritten", "body": credential2892}))
	if status != http.StatusForbidden || !strings.Contains(text2892(out), "Work tab") {
		t.Errorf("a knowledge edit of a work item answered %d %v", status, out)
	}
	if strings.Contains(text2892(out), "MIIEvQ") {
		t.Errorf("the refusal repeats the credential: %v", out)
	}
	if status, out := w.admin.rest(http.MethodDelete, route, http.NoBody); status != http.StatusForbidden {
		t.Errorf("a knowledge delete of a work item answered %d %v", status, out)
	}
	got := w.get(t, w.lead, ref)
	if got["title"] != "Fix the login form" || strings.Contains(text2892(got), "MIIEvQ") {
		t.Errorf("the work item changed: %v", got)
	}
}

// TestIssue3259_AnInsightIsNeverOfferedAWorkItem: among the pages offered for
// an insight, an ordinary project page with the same words is, and a work item
// is not. It reads real embeddings, so it runs in the embeddings environment.
func TestIssue3259_AnInsightIsNeverOfferedAWorkItem(t *testing.T) {
	w := newWork3259(t, "Insight")
	p := page3042("Quillmere" + unique1579())
	it := w.item(t, map[string]any{"title": p.store + " refunds", "text": p.body})
	status, created := w.lead.rest(http.MethodPost, w.path("/knowledge"), jsonBody(t, map[string]any{"title": p.store + " refunds", "body": p.body}))
	if status != http.StatusCreated {
		t.Fatalf("the ordinary project page: %d %v", status, created)
	}
	insight := corrects3042(t, w.admin, p.store, "30 days")
	awaitReview3042(t, w.admin, insight, asString(created["id"]))
	if _, out := w.admin.rest(http.MethodGet, fmt.Sprintf(reviewRoute3042, insight), http.NoBody); strings.Contains(text2892(out), asString(it["id"])) {
		t.Errorf("the insight is offered the work item: %v", out)
	}
}

// TestIssue3259_ASecretAndMarkupAreHandled: a text holding a credential is
// refused without repeating it, and markup in a title is kept as text.
func TestIssue3259_ASecretAndMarkupAreHandled(t *testing.T) {
	w := newWork3259(t, "Secrets")
	got := w.refusal(t, w.lead, "work_create", map[string]any{"title": "Rotate keys", "text": credential2892})
	if !strings.Contains(got, "store credentials in the project's secrets") || strings.Contains(got, "MIIEvQ") {
		t.Errorf("a credential in the text: %q", got)
	}
	if status, out := w.lead.rest(http.MethodPost, w.path("/work"), jsonBody(t, map[string]any{"title": "Rotate keys", "text": credential2892})); status != http.StatusBadRequest || strings.Contains(text2892(out), "MIIEvQ") {
		t.Errorf("a credential through the portal: %d %v", status, out)
	}
	title := `<img src=x onerror=alert(3259)> Fix the form`
	ref := asString(w.item(t, map[string]any{"title": title})["reference"])
	if got := w.get(t, w.lead, ref); got["title"] != title {
		t.Errorf("the title came back as %v", got["title"])
	}
}

// TestIssue3259_NobodyOffTheTeamLearnsOfTheWork: a person off the team, and a
// Member since removed, get the same answer for a real reference as for one
// that does not exist, and a planted title reaches none of the board, the
// standing, My work, its count, search with and without the source, mentions,
// the activity feed or the Timeline.
func TestIssue3259_NobodyOffTheTeamLearnsOfTheWork(t *testing.T) {
	w := newWork3259(t, "Hidden")
	planted := "acc3259planted" + unique1579()
	w.member(t, emailPeer2892, "member")
	it := w.item(t, map[string]any{"title": planted + " <b>plan</b>", "assignee": emailPeer2892, "due": "2026-01-01"})
	ref, id := asString(it["reference"]), asString(it["id"])
	if status, out := w.lead.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, map[string]any{
		"kind": "question", "target_type": "knowledge_page", "knowledge_page_id": id,
		"body": planted + " " + mentionOf(emailPeer2892) + " " + mentionOf("ingest@example.com"),
	})); status != http.StatusCreated {
		t.Fatalf("a thread on the item: %d %v", status, out)
	}
	if !strings.Contains(text2892(w.peer.call("manage_project", map[string]any{"command": "my_work"})), planted) {
		t.Fatalf("the Member's My work does not hold the item before they leave")
	}
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	missing := w.key + "-99999"
	for who, c := range map[string]*client{"a person off the team": w.outside, "a Member since removed": w.peer} {
		// The reference, real and made up, answers the same.
		real, made := refused2892(t, c, map[string]any{"command": "work_get", "ref": ref}), refused2892(t, c, map[string]any{"command": "work_get", "ref": missing})
		// The feedback hint is added to the session's first refusal whatever
		// it says, so it is set aside.
		real, made = withoutHint3259(real), withoutHint3259(made)
		if strings.ReplaceAll(real, ref, "X") != strings.ReplaceAll(made, missing, "X") {
			t.Errorf("%s tells a real reference from a missing one: %q vs %q", who, real, made)
		}
		rs, rb := c.rest(http.MethodGet, "/api/v1/portal/work/"+ref, http.NoBody)
		ms, mb := c.rest(http.MethodGet, "/api/v1/portal/work/"+missing, http.NoBody)
		if rs != http.StatusNotFound || rs != ms || text2892(rb) != text2892(mb) {
			t.Errorf("%s: GET work/%s %d %v, made up %d %v", who, ref, rs, rb, ms, mb)
		}
		for _, rest := range []string{"/work", "/work/" + ref, "/standing", "/epics", "/timeline?limit=200"} {
			status, out := c.rest(http.MethodGet, w.path(rest), http.NoBody)
			if status != http.StatusNotFound || strings.Contains(text2892(out), planted) {
				t.Errorf("%s: GET %s answered %d %v", who, rest, status, out)
			}
		}
		seen := []string{}
		for _, route := range []string{"/api/v1/portal/my-work", "/api/v1/portal/my-work/count", "/api/v1/portal/worklist/mentions?limit=200", "/api/v1/portal/feedback/activity?limit=200"} {
			_, out := c.rest(http.MethodGet, route, http.NoBody)
			seen = append(seen, text2892(out))
		}
		for _, args := range []map[string]any{
			{"command": "my_work"},
			{"command": "work_list", "assignee": "me"},
			{"command": "standing", "project": w.id},
			{"command": "timeline", "project": w.id},
		} {
			_, text, _ := c.callRaw("manage_project", args)
			seen = append(seen, text)
		}
		for _, sources := range []any{nil, []any{"work"}, []any{"work", "knowledge_pages"}} {
			args := map[string]any{"intent": planted, "limit": 50}
			if sources != nil {
				args["sources"] = sources
			}
			_, text, _ := c.callRaw("search", args)
			seen = append(seen, text)
		}
		for _, s := range seen {
			if strings.Contains(s, planted) || strings.Contains(s, id) {
				t.Errorf("%s is shown the planted work: %s", who, s)
			}
		}
	}
	_, count := w.peer.rest(http.MethodGet, "/api/v1/portal/my-work/count", http.NoBody)
	_, mine := w.peer.rest(http.MethodGet, "/api/v1/portal/my-work", http.NoBody)
	if count["open"] != mine["count"] || count["late"] != mine["late"] {
		t.Errorf("the removed Member's count %v disagrees with My work %v", count, mine)
	}
}

// TestIssue3259_DeletingTheProjectDeletesItsWork: deleting a project deletes
// its epics and work items with it.
func TestIssue3259_DeletingTheProjectDeletesItsWork(t *testing.T) {
	w := newWork3259(t, "Delete")
	it := w.item(t, map[string]any{"title": "Gone with it"})
	w.do(t, "delete", nil)
	var rows, live int
	if err := devDB(t).QueryRow(`SELECT (SELECT COUNT(*) FROM project_work WHERE project_id = $1),
		(SELECT COUNT(*) FROM portal_knowledge_pages WHERE project_id = $1 AND deleted_at IS NULL)`, w.id).Scan(&rows, &live); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || live != 0 {
		t.Errorf("after the delete %d work rows and %d live pages remain", rows, live)
	}
	if status, _ := w.admin.rest(http.MethodGet, "/api/v1/portal/work/"+asString(it["reference"]), http.NoBody); status != http.StatusNotFound {
		t.Errorf("an administrator still reads the deleted project's item: %d", status)
	}
}

// TestIssue3259_AStaleChangeIsRefusedNamingWhoMadeIt: every change raises an
// item's version; a move sent against the version the board opened with,
// after someone else moved it, is refused with 409 saying who moved it and
// to what, on the route and on work_update; a change sent with no
// base_version is not checked.
func TestIssue3259_AStaleChangeIsRefusedNamingWhoMadeIt(t *testing.T) {
	w := newWork3259(t, "Stale")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Book the room", "state": "todo"})["reference"])
	opened := asInt(w.get(t, w.lead, ref)["version"])

	last := opened
	for what, change := range map[string]map[string]any{
		"state":    {"state": "backlog"},
		"assignee": {"assignee": emailPeer2892},
		"due":      {"due": "2027-02-01"},
		"title":    {"title": "Book the big room"},
		"text":     {"text": "Two days."},
		"rank":     {"rank": 0.5},
	} {
		status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, change))
		got, _ := out["work_item"].(map[string]any)
		if status != http.StatusOK || got == nil || asInt(got["version"]) <= last {
			t.Fatalf("a change of %s: %d %v, version not above %d", what, status, out, last)
		}
		last = asInt(got["version"])
	}
	status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "blocked", "blocked_reason": "No room free"}))
	if status != http.StatusOK {
		t.Fatalf("the peer's move to Blocked: %d %v", status, out)
	}
	want := "The item has changed since you opened the board: " + emailPeer2892 + " moved it to Blocked."
	status, out = w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "closed", "outcome": "done", "base_version": opened}))
	if status != http.StatusConflict || asString(out["detail"]) != want {
		t.Errorf("a move against the version the board opened with: %d %v, want 409 %q", status, out, want)
	}
	if got := w.get(t, w.lead, ref); got["state"] != "blocked" {
		t.Errorf("the refused move changed the item: %v", got["state"])
	}
	if got := w.refusal(t, w.lead, "work_update", map[string]any{"ref": ref, "state": "todo", "base_version": opened}); !strings.Contains(got, want) {
		t.Errorf("work_update against an old version: %q, want %q", got, want)
	}
	batch := w.do(t, "work_update", map[string]any{"work_items": []any{map[string]any{"ref": ref, "state": "todo", "base_version": opened}}})
	if results := asList(batch["results"]); len(results) != 1 || asString(results[0]["error"]) != want {
		t.Errorf("a work_items entry against an old version: %v, want %q", batch, want)
	}
	current := asInt(w.get(t, w.lead, ref)["version"])
	status, out = w.lead.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"state": "todo", "base_version": current}))
	if status != http.StatusOK {
		t.Errorf("a move against the current version: %d %v", status, out)
	}
	if got, _ := w.do(t, "work_update", map[string]any{"ref": ref, "state": "backlog"})["work_item"].(map[string]any); got["state"] != "backlog" {
		t.Errorf("an agent's change with no base_version: %v", got)
	}
}

// TestIssue3259_AnOngoingEpicCanBeAdded: a Member adds an ongoing epic on the
// Work tab and an agent another, each active with no due date; a project
// holds more than one; one is never dated or closed, and one given a due
// date when added is refused.
func TestIssue3259_AnOngoingEpicCanBeAdded(t *testing.T) {
	w := newWork3259(t, "MoreOngoing")
	w.member(t, emailPeer2892, "member")
	status, epic := w.peer.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "Support", "ongoing": true}))
	if status != http.StatusCreated || epic["perpetual"] != true || epic["status"] != "active" || asString(epic["due"]) != "" {
		t.Fatalf("an ongoing epic added on the Work tab: %d %v", status, epic)
	}
	byAgent := w.do(t, "epic_create", map[string]any{"title": "Upkeep", "ongoing": true})
	if byAgent["perpetual"] != true || byAgent["status"] != "active" {
		t.Fatalf("an ongoing epic added by an agent: %v", byAgent)
	}
	active := 0
	for _, e := range rows3187(t, w.do(t, "epics", nil), "epics") {
		if e["perpetual"] == true && e["status"] == "active" {
			active++
		}
	}
	if active != 3 {
		t.Errorf("the project holds %d active ongoing epics, want 3", active)
	}
	status, out := w.peer.rest(http.MethodPost, w.path("/epics"), jsonBody(t, map[string]any{"title": "Dated", "ongoing": true, "due": "2027-01-01"}))
	if status != http.StatusBadRequest || !strings.Contains(asString(out["detail"]), "no due date") {
		t.Errorf("an ongoing epic with a due date: %d %v", status, out)
	}
	if got := w.refusal(t, w.lead, "epic_create", map[string]any{"title": "Dated", "ongoing": true, "due": "2027-01-01"}); !strings.Contains(got, "no due date") {
		t.Errorf("epic_create of an ongoing epic with a due date: %q", got)
	}
	ref := asString(epic["reference"])
	for what, change := range map[string]map[string]any{"closed": {"status": "closed"}, "dated": {"due": "2027-01-01"}} {
		if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, change)); status != http.StatusBadRequest {
			t.Errorf("the added ongoing epic %s: %d %v", what, status, out)
		}
	}
	status, out = w.peer.rest(http.MethodPatch, w.path("/work/"+ref), jsonBody(t, map[string]any{"status": "archived"}))
	if archived, _ := out["epic"].(map[string]any); status != http.StatusOK || archived["status"] != "archived" {
		t.Errorf("archiving one ongoing epic while others stay active: %d %v", status, out)
	}
}

// column3259 is the references of a board's items in state, in its order.
func column3259(t *testing.T, board map[string]any, state string) []string {
	t.Helper()
	refs := []string{}
	for _, it := range rows3187(t, board, "items") {
		if it["state"] == state {
			refs = append(refs, asString(it["reference"]))
		}
	}
	return refs
}

// TestIssue3259_ACardKeepsItsPlaceInItsColumn: new items go to the end of
// their column; a card dropped before or after another, or given a rank,
// keeps that place on every read; a card moved to another column goes to its
// end.
func TestIssue3259_ACardKeepsItsPlaceInItsColumn(t *testing.T) {
	w := newWork3259(t, "Order")
	w.member(t, emailPeer2892, "member")
	refs := []string{}
	for _, title := range []string{"First", "Second", "Third"} {
		refs = append(refs, asString(w.item(t, map[string]any{"title": title, "state": "todo"})["reference"]))
	}
	a, b, c := refs[0], refs[1], refs[2]
	board := func() map[string]any {
		status, out := w.peer.rest(http.MethodGet, w.path("/work"), http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("the board: %d %v", status, out)
		}
		return out
	}
	expect := func(when string, want ...string) {
		t.Helper()
		if got := column3259(t, board(), "todo"); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: To do = %v, want %v", when, got, want)
		}
	}
	expect("as added", a, b, c)
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+c), jsonBody(t, map[string]any{"before": a})); status != http.StatusOK {
		t.Fatalf("dropping the third before the first: %d %v", status, out)
	}
	expect("the third before the first", c, a, b)
	if status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+b), jsonBody(t, map[string]any{"after": c})); status != http.StatusOK {
		t.Fatalf("dropping the second after the third: %d %v", status, out)
	}
	expect("the second after the third", c, b, a)
	w.do(t, "work_update", map[string]any{"ref": a, "rank": -100})
	expect("the first ranked to the top by an agent", a, c, b)
	status, out := w.peer.rest(http.MethodPatch, w.path("/work/"+c), jsonBody(t, map[string]any{"before": a, "after": b}))
	if status != http.StatusBadRequest {
		t.Errorf("a drop both before and after: %d %v", status, out)
	}
	waiting := asString(w.item(t, map[string]any{"title": "Not started", "state": "backlog"})["reference"])
	w.do(t, "work_update", map[string]any{"ref": a, "state": "backlog"})
	if got := column3259(t, board(), "backlog"); fmt.Sprint(got) != fmt.Sprint([]string{waiting, a}) {
		t.Errorf("a card moved to Backlog: %v, want it at the end", got)
	}
	expect("after the first left", c, b)
}

// TestIssue3259_TheBoardSaysWhatItLeavesOut: the board reports how many of
// its items the filters leave out, and how many closed items are older than
// its 14 days; closed=all shows them.
func TestIssue3259_TheBoardSaysWhatItLeavesOut(t *testing.T) {
	w := newWork3259(t, "Hidden")
	w.member(t, emailPeer2892, "member")
	w.item(t, map[string]any{"title": "Mine", "assignee": emailPeer2892})
	w.item(t, map[string]any{"title": "Theirs", "assignee": devOwnerEmail})
	recent := asString(w.item(t, map[string]any{"title": "Done lately", "state": "closed", "outcome": "done"})["reference"])
	old := w.item(t, map[string]any{"title": "Done long ago", "state": "closed", "outcome": "done"})
	// No surface backdates a close: the state's time is set to 20 days ago.
	if _, err := devDB(t).Exec(`UPDATE item_attribute_values SET set_at = now() - interval '20 days'
		WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id = 'atr_work_state'`, asString(old["id"])); err != nil {
		t.Fatal(err)
	}
	read := func(query string) map[string]any {
		status, out := w.peer.rest(http.MethodGet, w.path("/work"+query), http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("the board %s: %d %v", query, status, out)
		}
		return out
	}
	b := read("")
	if got := column3259(t, b, "closed"); fmt.Sprint(got) != fmt.Sprint([]string{recent}) || asInt(b["closed_hidden"]) != 1 || asInt(b["hidden"]) != 0 {
		t.Errorf("the board: closed %v, closed_hidden %v, hidden %v; want only %s, 1 and 0", got, b["closed_hidden"], b["hidden"], recent)
	}
	b = read("?closed=all")
	if got := column3259(t, b, "closed"); len(got) != 2 || asInt(b["closed_hidden"]) != 0 {
		t.Errorf("closed=all: closed %v, closed_hidden %v; want both and 0", got, b["closed_hidden"])
	}
	b = read("?assignee=me")
	if got := rows3187(t, b, "items"); len(got) != 1 || asInt(b["hidden"]) != 2 {
		t.Errorf("the peer's items: %d shown, hidden %v; want 1 and 2 (the owner's and the recent closed one)", len(got), b["hidden"])
	}
}

// withoutHint3259 is a refusal without the feedback hint a session's first
// refusal carries.
func withoutHint3259(text string) string {
	if i := strings.Index(text, " If the platform cannot do what you need"); i >= 0 {
		return text[:i]
	}
	return text
}
