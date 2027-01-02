//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3768: the channels of a person are General, which everyone is in, and
// one for each project whose team they are on, also where nobody has written yet. A new
// session of their assistant says who wrote to them. What the page shows and how its
// rows are ordered, the portal's own suite and its approved pictures hold (ui/src/pages/chat,
// ui/e2e/approved). That v1.203.0 and its data upgrade is held by test/upgrade.
//
// Wire forms: list is sent with new as true, as false and left out. A message and a file
// are sent as #3602 sends them, to general as to a project.

const general3768 = "general"

// chats3768 is the chats of c by id, as the page Chat reads them.
func chats3768(t *testing.T, c *client) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, one := range asList(chat3602(t, c, http.StatusOK, http.MethodGet, "", nil)["chats"]) {
		out[asString(one["id"])] = one
	}
	return out
}

// told3768 is the chats of c by id, as manage_chat lists them.
func told3768(c *client, args map[string]any) map[string]map[string]any {
	c.t.Helper()
	all := map[string]any{"command": "list"}
	for k, v := range args {
		all[k] = v
	}
	out := map[string]map[string]any{}
	for _, one := range asList(c.call(tool3605, all)["chats"]) {
		out[asString(one["id"])] = one
	}
	return out
}

// direct3768 is the chats between people of those manage_chat lists.
func direct3768(p person3603, args map[string]any) []map[string]any {
	p.c.t.Helper()
	var out []map[string]any
	for _, one := range asList(ask3605(p, "list", args)["chats"]) {
		if one["kind"] == "direct" {
			out = append(out, one)
		}
	}
	return out
}

// wrote3768 is who wrote to p, as a new session of their assistant is told.
func wrote3768(t *testing.T, p person3603) (senders []map[string]any, info string) {
	t.Helper()
	got := connectAs(t, p.key).info
	return asList(got["wrote_to_you"]), text2892(got)
}

// team3768 puts p on the team of w, and makes them a collaborator of nothing else.
func team3768(t *testing.T, w *work3259, p person3603) {
	t.Helper()
	w.member(t, p.email, "member")
}

// TestIssue3768_EveryProjectIsAChannel is criteria 1, 2 and 4: somebody new, who has no
// chat, has General and nothing else; put on a team they have its channel and those of
// its sub-projects, in which nobody has written; what they say there is there for the
// others. The channel leaves the list with the project's archiving.
func TestIssue3768_EveryProjectIsAChannel(t *testing.T) {
	w := newWork3259(t, "Opening")
	dana := newPerson3603(t, w.admin, "Dana", "Ruiz")
	for who, got := range map[string]map[string]map[string]any{"the page": chats3768(t, dana.c), "manage_chat": told3768(dana.c, nil)} {
		if len(got) != 1 || got[general3768]["kind"] != "general" || got[general3768]["name"] != "General" {
			t.Errorf("%s lists for somebody on no project %v", who, got)
		}
	}
	if got := chats3768(t, dana.c)[general3768]; got["unread"] != nil && got["unread"] != float64(0) {
		t.Errorf("what was said in General before their account counts as new: %v", got)
	}

	below := project2892(t, w.lead, "Signs", w.id)
	team3768(t, w, dana)
	for who, got := range map[string]map[string]map[string]any{"the page": chats3768(t, dana.c), "manage_chat": told3768(dana.c, map[string]any{"new": false})} {
		if len(got) != 3 || got[w.id] == nil || got[below] == nil || got[w.id]["last"] != nil {
			t.Errorf("%s lists for somebody on the team %v", who, got)
		}
	}

	say3602(t, dana.c, w.id, "The shelves come on Monday", nil)
	if got := chats3768(t, w.lead)[w.id]; got["unread"] != float64(1) || asMap(got["last"])["text"] != "The shelves come on Monday" {
		t.Errorf("the channel of another member reads %v", got)
	}
	if said := read3602(t, w.lead, w.id, ""); len(said) != 1 || said[0]["text"] != "The shelves come on Monday" {
		t.Errorf("another member reads %v", said)
	}
	if got := told3768(w.lead, map[string]any{"new": true})[w.id]; got["new"] != float64(1) {
		t.Errorf("the assistant of another member is told %v", got)
	}

	w.do(t, "update", map[string]any{"status": "archived"})
	if got := chats3768(t, dana.c); got[w.id] != nil {
		t.Errorf("the channel of an archived project is listed: %v", got[w.id])
	}
	if said := read3602(t, dana.c, w.id, ""); len(said) != 1 {
		t.Errorf("the chat of an archived project reads %v", said)
	}
}

// TestIssue3768_NobodyElseFindsAChannel is criterion 3, for channels in which nobody has
// written and in which somebody has: a person on no team of theirs, one who was taken
// off it, and one of an external persona.
func TestIssue3768_NobodyElseFindsAChannel(t *testing.T) {
	name := "zq" + unique1568()
	w := newWork3259(t, name)
	dana, sam := newPerson3603(t, w.admin, "Dana", "Ruiz"), newPerson3603(t, w.admin, "Sam", "Ortiz")
	_, outside, external := issue2257ExternalAccount(t, w.admin, "3768", map[string]any{"portal": map[string]any{"feedback": true}})
	routes := []string{chats3602, chats3602 + "/unread", chats3602 + "/senders", chats3602 + "/search?q=" + name, chats3602 + "/" + w.id, chats3602 + "/" + w.id + "/about", "/api/v1/portal/search/results?q=" + name, "/api/v1/portal/notifications/list?q=" + name}
	// Their own words come back to them, so only the project's id says that it was found.
	finds := func(t *testing.T, who string, c *client) {
		t.Helper()
		for _, path := range routes {
			if _, _, body := c.restGet(path, nil); strings.Contains(body, w.id) {
				t.Errorf("somebody %s finds the channel at %s: %.300s", who, path, body)
			}
		}
		for _, call := range []map[string]any{{"command": "list"}, {"command": "list", "new": true}, {"command": "search", "query": name}} {
			if got := text2892(c.call(tool3605, call)); strings.Contains(got, w.id) {
				t.Errorf("the assistant of somebody %s finds it by %v: %.300s", who, call, got)
			}
		}
		if info := text2892(connectAs(t, c.apiKey).info); strings.Contains(info, w.id) {
			t.Errorf("a new session of somebody %s names it", who)
		}
		if why := refused3605(t, c, map[string]any{"command": "read", "chat": w.id}); strings.Contains(why, name) {
			t.Errorf("somebody %s is told %q", who, why)
		}
	}
	finds(t, "never on the team, before anybody wrote", sam.c)

	team3768(t, w, dana)
	say3602(t, w.lead, w.id, name+" "+mentionOf(dana.email)+" "+mentionOf(sam.email), nil)
	if _, _, body := dana.c.restGet(chats3602+"/senders", nil); !strings.Contains(body, w.id) {
		t.Errorf("a member who was named is not told: %s", body)
	}
	finds(t, "never on the team", sam.c)
	w.do(t, "remove_member", map[string]any{"email": dana.email})
	finds(t, "taken off the team", dana.c)

	for _, path := range append(routes, chats3602+"/"+general3768, chats3602+"/"+general3768+"/messages") {
		if status, out := external.do(t, http.MethodGet, path, nil); strings.Contains(path, chats3602) && status != http.StatusForbidden || strings.Contains(text2892(out), w.id) {
			t.Errorf("somebody of an external persona (%s) is answered %d at %s: %v", outside, status, path, out)
		}
	}
}

// TestIssue3768_EveryoneIsInGeneral: people on no common team talk there, each deletes
// their own messages and an administrator any, and a file is kept where everyone finds it.
func TestIssue3768_EveryoneIsInGeneral(t *testing.T) {
	admin := connect(t)
	dana, sam := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz")
	planted := "zq" + unique1568()
	up := file3602(t, dana.c, http.StatusCreated, general3768, planted+".txt", "the plan of the office")
	sent := say3602(t, dana.c, general3768, planted+" is closed on Monday", map[string]any{"files": []any{up["id"]}})
	id := asString(sent["id"])
	t.Cleanup(func() {
		admin.rest(http.MethodDelete, chats3602+"/"+general3768+"/messages/"+id, http.NoBody)
	})

	if got := chats3768(t, sam.c)[general3768]; got["unread"] == nil || got["unread"] == float64(0) {
		t.Errorf("for the other one General reads %v", got)
	}
	found := asList(ask3605(sam, "search", map[string]any{"query": planted})["messages"])
	if len(found) != 1 || found[0]["chat"] != general3768 {
		t.Errorf("the other one finds %v", found)
	}
	files := asList(sent["files"])
	if len(files) != 1 {
		t.Fatalf("the message holds the files %v", files)
	}
	if status, body := content3602(t, sam.c, asString(files[0]["href"])); status != http.StatusOK || body != "the plan of the office" {
		t.Errorf("the other one opens the file and has %d %q", status, body)
	}
	kept := sam.c.call("manage_resource", map[string]any{"action": "list", "scope": "global", "path": "chat"})
	if !strings.Contains(text2892(kept), planted+".txt") {
		t.Errorf("the Global library holds in chat %v", kept)
	}

	chat3602(t, sam.c, http.StatusForbidden, http.MethodDelete, "/"+general3768+"/messages/"+id, nil)
	chat3602(t, dana.c, http.StatusNoContent, http.MethodDelete, "/"+general3768+"/messages/"+id, nil)
	again := say3602(t, sam.c, general3768, planted+" again", nil)
	chat3602(t, admin, http.StatusNoContent, http.MethodDelete, "/"+general3768+"/messages/"+asString(again["id"]), nil)
	if got := asList(ask3605(sam, "search", map[string]any{"query": planted})["messages"]); len(got) != 0 {
		t.Errorf("after both were deleted the search finds %v", got)
	}
}

// TestIssue3768_TwoProjectsOfOneName is criterion 5: what tells them apart, in the list,
// in a search and for an assistant that names one of them.
func TestIssue3768_TwoProjectsOfOneName(t *testing.T) {
	w := newWork3259(t, "Customers")
	dana := newPerson3603(t, w.admin, "Dana", "Ruiz")
	name := "Website " + unique1568()
	made := map[string]string{} // when each was created, by its id
	for range 2 {
		id := asString(w.lead.call("manage_project", map[string]any{"command": "create", "name": name, "description": "Acceptance #3768"})["id"])
		if id == "" {
			t.Fatal("no project was made")
		}
		t.Cleanup(func() {
			_, _, _ = w.lead.callRaw("manage_project", map[string]any{"command": "delete", "project": id})
		})
		w.lead.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": dana.email, "role": "member"})
		made[id] = ""
	}
	word := "zq" + unique1568()
	listed, told := chats3768(t, dana.c), told3768(dana.c, nil)
	for id := range made {
		project := asMap(listed[id]["project"])
		created := asString(project["created_at"])
		if project["key"] == "" || told[id]["project_key"] != project["key"] || created == "" || told[id]["project_created_at"] != created {
			t.Errorf("one of them is on the page %v and for an assistant %v", project, told[id])
		}
		made[id] = created
		say3602(t, w.lead, id, word, nil)
	}
	// Their keys are the same, since each is made from the name.
	if times := slices.Sorted(maps.Values(made)); len(slices.Compact(times)) != 2 {
		t.Errorf("nothing tells them apart: %v", made)
	}
	why := refused3605(t, dana.c, map[string]any{"command": "send", "project": name, "text": "Hello"})
	for id := range made {
		if !strings.Contains(why, id) {
			t.Errorf("an assistant that names both is not told of %s: %q", id, why)
		}
	}
	hits := asList(ask3605(dana, "search", map[string]any{"query": word})["messages"])
	in := map[string]bool{}
	for _, hit := range hits {
		in[asString(hit["chat"])] = true
	}
	if len(hits) != 2 || len(in) != 2 {
		t.Errorf("the search finds %v", hits)
	}
}

// TestIssue3768_ASessionSaysWhoWrote is criterion 6: of a direct message, a message that
// names the person and a reply in their thread, a new session says who, where and when
// and none of the words. It says so again until each is read, and of the rest a count.
func TestIssue3768_ASessionSaysWhoWrote(t *testing.T) {
	w := newWork3711(t, "Export")
	dana, marcus := newPerson3603(t, w.admin, "Dana", "Ruiz"), newPerson3603(t, w.admin, "Marcus", "Cole")
	for _, p := range []person3603{dana, marcus} {
		team3768(t, w, p)
	}
	word := "zq" + unique1568()
	if senders, _ := wrote3768(t, dana); len(senders) != 0 {
		t.Fatalf("somebody to whom nobody wrote is told of %v", senders)
	}
	say3602(t, marcus.c, w.id, word+" for everyone", nil)
	if senders, info := wrote3768(t, dana); len(senders) != 0 || !strings.Contains(info, "chats_with_new_messages") {
		t.Errorf("of a message to everyone a session says %v", senders)
	}

	mine := say3602(t, dana.c, w.id, "Who has the numbers?", nil)
	say3602(t, marcus.c, w.id, word+" in your thread", map[string]any{"reply_to": mine["id"]})
	named := say3602(t, marcus.c, general3768, word+" "+mentionOf(dana.email), nil)
	t.Cleanup(func() {
		marcus.c.rest(http.MethodDelete, chats3602+"/"+general3768+"/messages/"+asString(named["id"]), http.NoBody)
	})
	direct := asString(ask3605(marcus, "send", map[string]any{"people": dana.email, "text": word + " by itself"})["chat"])

	for range 2 { // a session tells it, and the next one again
		senders, info := wrote3768(t, dana)
		where := map[string]string{}
		for _, s := range senders {
			where[asString(s["chat"])] = asString(s["chat_kind"])
			if s["email"] != marcus.email || s["from"] != "Marcus Cole" || asString(s["at"]) == "" || s["messages"] != float64(1) {
				t.Errorf("a session says %v", s)
			}
		}
		if want := map[string]string{w.id: "project", general3768: "general", direct: "direct"}; fmt.Sprint(where) != fmt.Sprint(want) {
			t.Errorf("a session names the chats %v, want %v", where, want)
		}
		if strings.Contains(info, word) {
			t.Errorf("platform_info holds what was written")
		}
	}

	ask3605(dana, "mark_read", map[string]any{"chat": direct})
	ask3605(dana, "mark_read", map[string]any{"chat": general3768})
	if senders, _ := wrote3768(t, dana); len(senders) != 1 || senders[0]["chat"] != w.id {
		t.Errorf("after two of them were read a session says %v", senders)
	}
	// A reply counts as read once its thread was opened.
	chat3602(t, dana.c, http.StatusOK, http.MethodGet, "/"+w.id+"/messages/"+asString(mine["id"])+"/thread", nil)
	ask3605(dana, "mark_read", map[string]any{"chat": w.id})
	if senders, _ := wrote3768(t, dana); len(senders) != 0 {
		t.Errorf("after all of them were read a session says %v", senders)
	}
}

// TestIssue3768_TheStreamTellsEveryoneInGeneral: a page that watches General hears of a
// message on the other replica, and the stream holds none of it.
func TestIssue3768_TheStreamTellsEveryoneInGeneral(t *testing.T) {
	found := replicas(t)
	admin := connect(t)
	dana, sam := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz")
	heard := open3601(t, found[1].base, withKey3601(sam.key), url.Values{"watch": {"chat:" + general3768}})
	word := "zq" + unique1568()
	sent := say3602(t, connectAt(t, found[0].base, dana.key), general3768, word, nil)
	t.Cleanup(func() {
		dana.c.rest(http.MethodDelete, chats3602+"/"+general3768+"/messages/"+asString(sent["id"]), http.NoBody)
	})
	heard.await(t, "a message in General", event3601{Kind: "chat", ID: general3768})
	if said := heard.said(); strings.Contains(said, word) || strings.Contains(said, dana.email) {
		t.Errorf("the stream says %s", said)
	}
}
