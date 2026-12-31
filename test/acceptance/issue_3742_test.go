//go:build integration

package acceptance

import (
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3742: an assistant does with manage_project what a person does
// with a project in the portal. Each command here is called through the MCP
// client, and what it did is read back through the routes the portal reads.
//
// Which command stands for which route, and that none is without one, is
// test/structure's TestEveryProjectRouteHasACommand; the length of the tool's
// text is TestToolText of internal/project/projecttool.
//
// Wire forms: manage_project takes ref, page, comment, reply_to, body, group,
// log, entry, about and closed_before as strings; attachments as an array of
// strings and as a string holding that array; open and with_below as booleans;
// limit, offset, version and base_version as numbers; parent as a string, empty
// for the top.

// say3742 writes a comment with manage_project and gives it as answered.
func say3742(c *client, args map[string]any) map[string]any {
	c.t.Helper()
	args["command"] = "comment_add"
	said, _ := c.call("manage_project", args)["comment"].(map[string]any)
	if asString(said["id"]) == "" {
		c.t.Fatalf("comment_add answered no comment for %v", args)
	}
	return said
}

func comments3742(c *client, args map[string]any) map[string]any {
	c.t.Helper()
	args["command"] = "comments"
	return c.call("manage_project", args)
}

// picture3742 is a picture in the project's Resources, by its reference.
func (w *work3259) picture3742(t *testing.T) string {
	t.Helper()
	made := w.lead.call("manage_resource", map[string]any{
		"action": "create", "scope": "project", "scope_id": w.id, "filename": "till-" + unique1568() + ".png", "content_type": "image/png",
		"display_name": "The till", "description": "What the screen shows", "content_base64": onePixelPNG,
	})
	if asString(made["reference"]) == "" {
		t.Fatalf("manage_resource answered no reference: %v", made)
	}
	return asString(made["reference"])
}

// TestIssue3742_AnAssistantWorksWithComments: a Member's assistant reads, adds
// with a picture and a mention, answers, changes, resolves, opens again and
// deletes its own; the portal shows each as that person's, and the person named
// is told once.
func TestIssue3742_AnAssistantWorksWithComments(t *testing.T) {
	w := newWork3259(t, "Assisted")
	w.member(t, emailPeer2892, "member")
	picture := w.picture3742(t)
	for what, thing := range w.things3596(t, nonce("Order the tills ")) {
		t.Run(what, func(t *testing.T) {
			page, ref := asString(thing["id"]), asString(thing["reference"])
			first := say3742(w.peer, map[string]any{"ref": ref, "body": mentionOf(devOwnerEmail) + " the **till** shows this:\n\n![The till](" + picture + ")"})
			if first["by"] != emailPeer2892 || first["status"] != "open" {
				t.Errorf("the comment as answered: %v", first)
			}
			threads := rows(t, w.lead.got(ofPage3596("", page)), "items")
			if len(threads) != 1 {
				t.Fatalf("the portal shows %d comments, want 1", len(threads))
			}
			shown := asList(threads[0]["events"])[0]
			if shown["author_email"] != emailPeer2892 || shown["format"] != "markdown" || !strings.Contains(asString(shown["body"]), picture) {
				t.Errorf("the comment in the portal: %v", shown)
			}
			if told := inbox3596(t, w.lead, asString(thing["title"])); len(told) != 1 {
				t.Errorf("the person named was told %d times, want once: %v", len(told), told)
			}

			answered := say3742(w.lead, map[string]any{"reply_to": first["id"], "body": "Turn it off and on.", "attachments": []any{picture}})
			replies := asList(answered["replies"])
			if len(replies) != 1 || replies[0]["by"] != devOwnerEmail || len(asList(replies[0]["attachments"])) != 1 {
				t.Errorf("the answer: %v", answered)
			}
			say3742(w.lead, map[string]any{"reply_to": first["id"], "body": "Or call them.", "attachments": asJSON([]any{picture})})

			changed := w.peer.call("manage_project", map[string]any{"command": "comment_update", "comment": first["id"], "body": "The till is dark."})
			if now := asMap(changed["comment"]); now["text"] != "The till is dark." || now["edited_at"] == nil {
				t.Errorf("the changed comment: %v", now)
			}
			listed := comments3742(w.lead, map[string]any{"ref": ref})
			one := asList(listed["comments"])
			if len(one) != 1 || one[0]["text"] != "The till is dark." || len(asList(one[0]["replies"])) != 2 || listed["total"] != 1.0 || listed["open"] != 1.0 {
				t.Errorf("comments answers %v", listed)
			}
			if note := asString(listed["note"]); !strings.Contains(note, "not from the platform") {
				t.Errorf("comments are answered without saying that people wrote them: %q", note)
			}

			for _, step := range []struct{ command, status string }{{"comment_resolve", "resolved"}, {"comment_reopen", "open"}, {"comment_resolve", "resolved"}} {
				if got := asMap(w.lead.call("manage_project", map[string]any{"command": step.command, "comment": first["id"]})["comment"]); got["status"] != step.status {
					t.Errorf("%s left it %v", step.command, got["status"])
				}
			}
			if open := comments3742(w.peer, map[string]any{"ref": ref, "open": true}); len(asList(open["comments"])) != 0 {
				t.Errorf("open=true lists a resolved comment: %v", open)
			}
			w.peer.call("manage_project", map[string]any{"command": "comment_remove", "comment": first["id"]})
			if left := asJSON(w.lead.got(ofPage3596("", page))); strings.Contains(left, "The till is dark.") {
				t.Errorf("a deleted comment is still read: %s", left)
			}
			for _, step := range []struct {
				command string
				want    bool
			}{{"unfollow", false}, {"follow", true}} {
				w.peer.call("manage_project", map[string]any{"command": step.command, "ref": ref})
				if got := w.peer.got(ofPage3596("/following", page))["following"]; got != step.want {
					t.Errorf("after %s the portal says following is %v", step.command, got)
				}
			}
		})
	}
}

// TestIssue3742_WorkGetSaysWhatIsOpen: one call, work_get, says that an item has
// open comments and what the latest says.
func TestIssue3742_WorkGetSaysWhatIsOpen(t *testing.T) {
	w := newWork3259(t, "Told")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	settled := say3742(w.peer, map[string]any{"ref": ref, "body": "How many?"})
	w.lead.call("manage_project", map[string]any{"command": "comment_resolve", "comment": settled["id"]})
	say3742(w.peer, map[string]any{"ref": ref, "body": "Which color?"})
	last := say3742(w.peer, map[string]any{"ref": ref, "body": "And from whom?"})
	said := asMap(w.lead.call("manage_project", map[string]any{"command": "work_get", "ref": ref})["comments"])
	latest := asList(said["latest"])
	if said["total"] != 3.0 || said["open"] != 2.0 || len(latest) != 3 || latest[0]["id"] != last["id"] || latest[0]["text"] != "And from whom?" || latest[0]["by"] != emailPeer2892 {
		t.Errorf("work_get says of the comments: %v", said)
	}
}

// TestIssue3742_MyWorkAnswersAMention: a comment that names a person is in their
// my_work until they answer it.
func TestIssue3742_MyWorkAnswersAMention(t *testing.T) {
	w := newWork3259(t, "Waiting")
	w.member(t, emailPeer2892, "member")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	asked := say3742(w.lead, map[string]any{"ref": ref, "body": mentionOf(emailPeer2892) + " which color?"})
	named := func() map[string]any {
		waits := asMap(w.peer.call("manage_project", map[string]any{"command": "my_work"})["mentions"])
		all := asList(waits["comments"])
		if at := slices.IndexFunc(all, func(m map[string]any) bool { return m["comment"] == asked["id"] }); at >= 0 {
			return all[at]
		}
		return nil
	}
	got := named()
	if got["ref"] != ref || got["by"] != devOwnerEmail || !strings.Contains(asString(got["text"]), "which color?") {
		t.Fatalf("my_work's mention: %v", got)
	}
	say3742(w.peer, map[string]any{"reply_to": got["comment"], "body": "Red."})
	if still := named(); still != nil {
		t.Errorf("an answered comment is still in my_work: %v", still)
	}
}

// roles3742 is a command as a Viewer, a Member and a Lead may use it, and the
// request the portal sends for it.
type roles3742 struct {
	command string
	args    func(w *work3259, c *client) map[string]any
	// from is the least role that may.
	from string
	// asked is what the portal sends in its place where it is refused.
	asked func(w *work3259, args map[string]any) (method, path string, body map[string]any)
}

func (w *work3259) of(rest string) string { return "/api/v1/portal/projects/" + w.id + rest }

// commands3742 is every command #3742 adds that writes, with one that reads.
func commands3742(t *testing.T, ref, log, group string) []roles3742 {
	page := func(w *work3259, _ *client) map[string]any {
		return map[string]any{"page": w.page3595(t, nonce("Plan "))["id"]}
	}
	onItem := func(more map[string]any) func(*work3259, *client) map[string]any {
		return func(*work3259, *client) map[string]any {
			out := map[string]any{"ref": ref}
			for k, v := range more {
				out[k] = v
			}
			return out
		}
	}
	comment := func(own bool) func(*work3259, *client) map[string]any {
		return func(w *work3259, c *client) map[string]any {
			if !own {
				c = w.admin
			}
			return map[string]any{"comment": say3742(c, map[string]any{"ref": ref, "body": "Something to say"})["id"], "body": "Changed"}
		}
	}
	thread := func(w *work3259, args map[string]any) string {
		all := rows(t, w.lead.got(threads3596+"/of-page?per_page=200&knowledge_page_id="+asString(w.get(t, w.lead, ref)["id"])), "items")
		for _, one := range all {
			for _, e := range asList(one["events"]) {
				if e["id"] == args["comment"] {
					return threads3596 + "/" + asString(one["id"]) + "/events/" + asString(e["id"])
				}
			}
		}
		t.Fatalf("no comment %v on %s", args["comment"], ref)
		return ""
	}
	set := func(on bool) func(w *work3259, args map[string]any) (string, string, map[string]any) {
		return func(w *work3259, args map[string]any) (string, string, map[string]any) {
			if args["log"] != nil {
				return http.MethodPut, w.of("/logs/" + log), map[string]any{"on": on}
			}
			return http.MethodPut, w.of("/attribute-groups/" + group), map[string]any{"on": on, "kind": "work_item"}
		}
	}
	always := func(args map[string]any) func(*work3259, *client) map[string]any {
		return func(*work3259, *client) map[string]any { return args }
	}
	const viewer, member, lead = "viewer", "member", "lead"
	return []roles3742{
		{"comments", onItem(nil), viewer, nil},
		{"comment_add", onItem(map[string]any{"body": "Six tills"}), viewer, nil},
		{"comment_update", comment(true), viewer, nil},
		{"comment_resolve", comment(false), viewer, nil},
		{"comment_reopen", comment(false), viewer, nil},
		{"follow", onItem(nil), viewer, nil},
		{"unfollow", onItem(nil), viewer, nil},
		{"comment_remove", comment(false), lead, func(w *work3259, a map[string]any) (string, string, map[string]any) {
			return http.MethodDelete, thread(w, a), nil
		}},
		{"page_versions", page, viewer, nil},
		{"page_move", func(w *work3259, c *client) map[string]any {
			out := page(w, c)
			out["parent"] = ""
			return out
		}, member, func(w *work3259, a map[string]any) (string, string, map[string]any) {
			return http.MethodPost, w.of("/pages/" + asString(a["page"]) + "/move"), map[string]any{"under": "", "before": ""}
		}},
		{"page_remove", page, member, func(w *work3259, a map[string]any) (string, string, map[string]any) {
			return http.MethodDelete, w.of("/pages/" + asString(a["page"])), nil
		}},
		{"log_on", always(map[string]any{"log": log}), lead, set(true)},
		{"log_off", always(map[string]any{"log": log}), lead, set(false)},
		{"group_on", always(map[string]any{"group": group, "kind": "work_item"}), lead, set(true)},
		{"group_off", always(map[string]any{"group": group, "kind": "work_item"}), lead, set(false)},
	}
}

// TestIssue3742_EachCommandByEachRole: a Viewer, a Member and a Lead call each
// new command through the MCP client, and one who may not is refused in the
// words the portal says. Somebody on no team gets nothing of any.
func TestIssue3742_EachCommandByEachRole(t *testing.T) {
	w := newWork3259(t, "Roles")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	log := asString(log3712(t, w.admin, spec3712{label: "Time", fields: []any{field3712("Hours", "duration")}, extra: map[string]any{"every_project": false}})["key"])
	group := group3711(t, w.admin, "Planning", kinds3711{kinds: []string{"work_item"}}, map[string]any{"label": "Estimate", "type": "duration"})
	rank := []string{"viewer", "member", "lead"}
	for at, role := range rank {
		w.member(t, emailPeer2892, role)
		for _, one := range commands3742(t, ref, log, group) {
			t.Run(role+" "+one.command, func(t *testing.T) {
				args := one.args(w, w.peer)
				args["command"], args["project"] = one.command, w.id
				if strings.HasPrefix(one.command, "comment") && one.command != "comment_add" && one.command != "comment_update" {
					delete(args, "body")
				}
				if at >= slices.Index(rank, one.from) {
					w.peer.call("manage_project", args)
					return
				}
				said := refused2892(t, w.peer, args)
				method, path, body := one.asked(w, args)
				status, out := w.peer.rest(method, path, jsonBody(t, body))
				if succeeded(status) {
					t.Fatalf("the portal lets a %s do what %s refuses", role, one.command)
				}
				if words := asString(out["detail"]); words == "" || !strings.Contains(said, words) {
					t.Errorf("the tool says %q and the portal %q", said, words)
				}
			})
		}
	}
	for _, one := range commands3742(t, ref, log, group) {
		args := one.args(w, w.lead)
		args["command"], args["project"] = one.command, w.id
		if one.command != "comment_add" && one.command != "comment_update" {
			delete(args, "body")
		}
		if said := refused2892(t, w.outside, args); strings.Contains(said, "Order the tills") || strings.Contains(said, "Roles") {
			t.Errorf("%s tells somebody on no team: %s", one.command, said)
		}
	}
}

// TestIssue3742_WhatTheProjectCommandsChange: pages are moved, listed by version
// and deleted, a logbook and an attribute group are turned on and off, an entry's
// changes are read and a deleted one is put back, and what was closed before a
// day is archived, each as the portal then shows it.
func TestIssue3742_WhatTheProjectCommandsChange(t *testing.T) {
	log := asString(log3712(t, connect(t), spec3712{label: "Time", fields: []any{field3712("Hours", "duration")}, extra: map[string]any{"every_project": false}})["key"])
	w := newWork3259(t, "Settings")
	do := func(command string, args map[string]any) map[string]any { t.Helper(); return w.do(t, command, args) }

	plan, survey := asString(w.page3595(t, nonce("Plan "))["id"]), asString(w.page3595(t, nonce("Survey "))["id"])
	do("page_move", map[string]any{"page": survey, "parent": plan})
	under := func(id string) any {
		for _, p := range rows(t, w.lead.got(w.path("/pages/list")), "own") {
			if p["id"] == id {
				return p["parent_page_id"]
			}
		}
		return "gone"
	}
	if got := under(survey); got != plan {
		t.Errorf("page_move put it under %v, want %s", got, plan)
	}
	do("update_page", map[string]any{"page": survey, "body": "Two"})
	if got := asJSON(do("page_versions", map[string]any{"page": survey})); !strings.Contains(got, `"version":2`) {
		t.Errorf("page_versions: %s", got)
	}
	if got := asJSON(do("page_versions", map[string]any{"page": survey, "version": 1})); !strings.Contains(got, `"x"`) {
		t.Errorf("the first version: %s", got)
	}
	do("page_remove", map[string]any{"page": plan})
	if under(plan) != "gone" || under(survey) == "gone" {
		t.Errorf("page_remove without with_below left the page or took the one under it: %v, %v", under(plan), under(survey))
	}

	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	entry := map[string]any{"ref": ref, "log": log, "values": map[string]any{"hours": "1h"}}
	do("log_on", map[string]any{"log": log})
	made := asList(do("log_add", entry)["entries"])
	if len(made) != 1 {
		t.Fatalf("log_add after log_on: %v", made)
	}
	id := made[0]["id"]
	do("log_update", map[string]any{"entry": id, "values": map[string]any{"hours": "2h"}})
	if got := asJSON(do("log_history", map[string]any{"entry": id})); !strings.Contains(got, "1h") || !strings.Contains(got, "2h") {
		t.Errorf("log_history does not say what it was and is: %s", got)
	}
	do("log_remove", map[string]any{"entry": id})
	do("log_restore", map[string]any{"entry": id})
	if got := do("log_list", map[string]any{"ref": ref, "log": log}); len(asList(got["entries"])) != 1 {
		t.Errorf("log_restore put back %v", got)
	}
	do("log_off", map[string]any{"log": log})
	if said := w.refusal(t, w.lead, "log_add", entry); !strings.Contains(strings.ToLower(said), "off") && !strings.Contains(said, "turn") {
		t.Errorf("a logbook that is off takes an entry, or says something else: %s", said)
	}

	group := group3711(t, w.admin, "Planning", kinds3711{kinds: []string{"work_item"}}, map[string]any{"label": "Estimate", "type": "duration"})
	set := map[string]any{"ref": ref, "attributes": map[string]any{group: map[string]any{"estimate": "3h"}}}
	do("group_on", map[string]any{"group": group, "kind": "work_item"})
	do("work_update", set)
	do("group_off", map[string]any{"group": group, "kind": "work_item"})
	if got := asJSON(w.get(t, w.lead, ref)["attributes"]); strings.Contains(got, "3h") {
		t.Errorf("a group that is off still shows: %s", got)
	}
	do("group_on", map[string]any{"group": group, "kind": "work_item"})
	if got := asJSON(w.get(t, w.lead, ref)["attributes"]); !strings.Contains(got, "3h") {
		t.Errorf("group_off did not keep the value: %s", got)
	}

	closed := asString(w.item(t, map[string]any{"title": "Closed", "state": "closed", "outcome": "done"})["reference"])
	do("work_archive", map[string]any{"closed_before": time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)})
	if got := w.get(t, w.lead, closed); got["archived_at"] != nil {
		t.Errorf("an item closed today was archived: %v", got)
	}
	do("work_archive", map[string]any{"closed_before": time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)})
	if got := w.get(t, w.lead, closed); got["archived_at"] == nil {
		t.Errorf("an item closed before the day was not archived: %v", got)
	}
}

// TestIssue3742_AReferenceTwoProjectsHave is answered with both, and changes
// neither.
func TestIssue3742_AReferenceTwoProjectsHave(t *testing.T) {
	one := newWork3259(t, "North shop")
	two := &work3259{id: project2892(t, one.lead, "South shop", ""), key: one.key, admin: one.admin, lead: one.lead, peer: one.peer, outside: one.outside}
	two.do(t, "set_key", map[string]any{"key": one.key})
	ref := asString(one.item(t, map[string]any{"title": "Paint the north door"})["reference"])
	if got := asString(two.item(t, map[string]any{"title": "Paint the south door"})["reference"]); got != ref {
		t.Fatalf("the two items are %s and %s, want one reference", ref, got)
	}
	for _, args := range []map[string]any{
		{"command": "comment_add", "body": "Red"}, {"command": "comments"}, {"command": "work_update", "state": "todo"}, {"command": "work_get"}, {"command": "unfollow"},
	} {
		args["ref"] = ref
		_, said, _ := one.lead.callRaw("manage_project", args)
		if !strings.Contains(said, "the north door in North shop") || !strings.Contains(said, "the south door in South shop") {
			t.Errorf("%v names not both projects: %s", args["command"], said)
		}
	}
	for _, w := range []*work3259{one, two} {
		now := asMap(w.lead.call("manage_project", map[string]any{"command": "work_get", "ref": ref, "project": w.id}))
		if asMap(now["comments"])["total"] != 0.0 || strings.Contains(asJSON(now["work_item"]), `"state":"todo"`) {
			t.Errorf("one of them was changed: %v", now)
		}
	}
}

// TestIssue3742_HelpAnswersOneCommand and none of the others.
func TestIssue3742_HelpAnswersOneCommand(t *testing.T) {
	c := connectAs(t, keyPeer2892)
	got := c.call("manage_project", map[string]any{"command": "help", "about": "comment_add"})
	text := asJSON(got)
	for _, want := range []string{`"comment_add"`, "reply_to", "attachments", `"example"`, `"who"`} {
		if !strings.Contains(text, want) {
			t.Errorf("help about comment_add has no %s: %s", want, text)
		}
	}
	for _, other := range []string{"work_create", "log_add", "page_remove", "set_member"} {
		if strings.Contains(text, other) {
			t.Errorf("help about comment_add also answers %s", other)
		}
	}
	area := asJSON(c.call("manage_project", map[string]any{"command": "help", "about": "comments"}))
	if len(area) == 0 || !strings.Contains(area, "comments") {
		t.Errorf("help about comments: %s", area)
	}
	if all := asList(c.call("manage_project", map[string]any{"command": "help"})["areas"]); len(all) < 6 {
		t.Errorf("help lists %d areas", len(all))
	}
}

// TestIssue3742_AScriptDoesTheSame: a script reads what waits on an item and
// answers it.
func TestIssue3742_AScriptDoesTheSame(t *testing.T) {
	w := newWork3259(t, "Automated")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	asked := say3742(w.lead, map[string]any{"ref": ref, "body": "How many?"})
	draft := draftRun1664(t, w.lead, map[string]any{"name": nonce("acc-3742-"), "source": fmt.Sprintf(`def main():
    waits = platform.call("manage_project", {"command": "comments", "ref": %q, "open": True})
    for one in waits["comments"]:
        platform.call("manage_project", {"command": "comment_add", "reply_to": one["id"], "body": "Six."})
    platform.result(waits["open"])
`, ref), "allow_writes": true})
	if draft["status"] != "succeeded" {
		t.Fatalf("the script: %v", draft)
	}
	one := asList(comments3742(w.lead, map[string]any{"ref": ref})["comments"])
	if len(one) != 1 || one[0]["id"] != asked["id"] || len(asList(one[0]["replies"])) != 1 {
		t.Errorf("after the script the item has %v", one)
	}
}

// TestIssue3742_ACommentIsInNoAuditRow: its text is read where it stands.
func TestIssue3742_ACommentIsInNoAuditRow(t *testing.T) {
	w := newWork3259(t, "Quiet")
	ref := asString(w.item(t, map[string]any{"title": "Order the tills"})["reference"])
	mark := "wagtail" + strings.ToLower(unique1579())
	said := say3742(w.lead, map[string]any{"ref": ref, "body": mark})
	w.lead.call("manage_project", map[string]any{"command": "comment_update", "comment": said["id"], "body": mark + " again"})
	say3742(w.lead, map[string]any{"reply_to": said["id"], "body": mark})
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
	eventually(t, "the change and the answer are in the audit log, by the comment's id", func() bool {
		return count(`SELECT COUNT(*) FROM audit_logs WHERE tool_name = 'manage_project' AND parameters::text LIKE '%' || $1 || '%'`, asString(said["id"])) >= 2
	})
	if n := count(`SELECT COUNT(*) FROM audit_logs a WHERE a::text ILIKE '%' || $1 || '%'`, mark); n != 0 {
		t.Errorf("%d audit rows hold what a comment says", n)
	}
}
