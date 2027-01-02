//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3605: a person's assistant reads and writes the chats the person is
// in. Every criterion calls manage_chat through a real client, signed in with a key of
// the person's own.
//
// Wire forms: people and files are sent as a list and as one word; after is sent and
// left out; wait_seconds, limit, seq and before are sent as whole numbers; on and new
// as true, as false and left out.

const tool3605 = "manage_chat"

// pair3605 is two people who have no chat yet.
func pair3605(t *testing.T) (dana, sam person3603) {
	t.Helper()
	admin := connect(t)
	return newPerson3603(t, admin, "Dana", "Ruiz"+unique1568()), newPerson3603(t, admin, "Sam", "Ortiz"+unique1568())
}

// ask3605 is manage_chat as the assistant of p.
func ask3605(p person3603, command string, args map[string]any) map[string]any {
	p.c.t.Helper()
	all := map[string]any{"command": command}
	for k, v := range args {
		all[k] = v
	}
	return p.c.call(tool3605, all)
}

// refused3605 is what manage_chat says to a call it refuses.
func refused3605(t *testing.T, c *client, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool3605, args)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatalf("manage_chat %v is answered: %.400s", args, text)
	}
	return text
}

// name3605 is somebody as a person would say it.
func name3605(t *testing.T, p person3603) string {
	t.Helper()
	var first, last string
	if err := devDB(t).QueryRowContext(t.Context(), `SELECT first_name, last_name FROM users WHERE email = $1`, p.email).Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	return first + " " + last
}

// TestIssue3605_OneRequestOneItemOneAnswer is criterion 1: "Marcus just messaged me
// asking when I get to the export fix. Create a work item for it and let him know it is
// in process."
func TestIssue3605_OneRequestOneItemOneAnswer(t *testing.T) {
	dana, marcus := pair3605(t)
	ask3605(marcus, "send", map[string]any{"people": dana.email, "text": "When do you get to the export fix?"})

	// What the assistant learns at the start of a session, and then finds.
	if senders, info := wrote3768(t, dana); len(senders) != 1 || senders[0]["email"] != marcus.email || !strings.Contains(info, "chats_with_new_messages") || strings.Contains(info, "export fix") {
		t.Errorf("platform_info says that these wrote: %v", senders)
	}
	chats := direct3768(dana, map[string]any{"new": true})
	if len(chats) != 1 || chats[0]["new"] != float64(1) || asString(asList(chats[0]["people"])[0]["email"]) != marcus.email {
		t.Fatalf("the chats with something new are %v", chats)
	}
	said := ask3605(dana, "read", map[string]any{"people": []any{name3605(t, marcus)}})
	if got := asList(said["messages"]); len(got) != 1 || got[0]["text"] != "When do you get to the export fix?" || !strings.Contains(asString(said["note"]), "not from the platform") {
		t.Fatalf("the chat reads %v", said)
	}
	project := asString(dana.c.call("manage_project", map[string]any{"command": "create", "name": "Acc 3605 " + unique1568(), "description": "Acceptance #3605"})["id"])
	if project == "" {
		t.Fatal("no project was made")
	}
	t.Cleanup(func() { connect(t).rest(http.MethodDelete, "/api/v1/portal/projects/"+project, http.NoBody) })
	item := dana.c.call("manage_project", map[string]any{"command": "work_create", "project": project, "title": "Fix the export"})
	ref := ref3605(t, item)
	answer := ask3605(dana, "send", map[string]any{"chat": said["chat"].(map[string]any)["id"], "text": "It is in process: " + ref})
	if people := asList(answer["people"]); len(people) != 1 || people[0]["email"] != marcus.email {
		t.Errorf("the answer went to %v", answer)
	}
	got := asList(ask3605(marcus, "read", map[string]any{"people": dana.email})["messages"])
	if len(got) != 2 || !strings.Contains(asString(got[1]["text"]), ref) || asString(asMap(got[1]["from"])["email"]) != dana.email || got[1]["sent_with"] == "" {
		t.Errorf("the other person reads %v", got)
	}
	wrote := 0
	for _, c := range told3768(dana.c, nil) {
		if asMap(c["last"])["mine"] == true {
			wrote++
		}
	}
	if wrote != 1 {
		t.Errorf("one request wrote in %d chats", wrote)
	}
	work := dana.c.call("manage_project", map[string]any{"command": "work_list", "project": project})
	if n := strings.Count(text2892(work), `"Fix the export"`); n != 1 {
		t.Errorf("the project holds the item %d times: %v", n, work)
	}
}

// ref3605 is a work item's reference, as WEB-42.
func ref3605(t *testing.T, item map[string]any) string {
	t.Helper()
	for _, in := range []map[string]any{item, asMap(item["work_item"])} {
		if ref := asString(in["reference"]); ref != "" {
			return ref
		}
	}
	t.Fatalf("a new work item has no reference: %v", item)
	return ""
}

// TestIssue3605_TwoAssistantsTalkUntilAPersonIsNeeded is criterion 2: each waits for the
// other, and after 20 messages in a row the next is refused until a person says to go on.
func TestIssue3605_TwoAssistantsTalkUntilAPersonIsNeeded(t *testing.T) {
	dana, sam := pair3605(t)
	chat := asString(ask3605(dana, "send", map[string]any{"people": []any{sam.email}, "text": "1"})["chat"])
	seq := map[string]any{dana.email: float64(1), sam.email: float64(0)}
	for n := 2; n <= 20; n++ {
		who := []person3603{dana, sam}[1-n%2]
		heard := ask3605(who, "read", map[string]any{"chat": chat, "after": seq[who.email], "wait_seconds": 20})
		got := asList(heard["messages"])
		if len(got) != 1 || got[0]["text"] != fmt.Sprint(n-1) {
			t.Fatalf("before message %d the other one hears %v", n, heard)
		}
		sent := ask3605(who, "send", map[string]any{"chat": chat, "text": fmt.Sprint(n)})
		seq[who.email] = asMap(sent["message"])["seq"]
	}
	for _, who := range []person3603{dana, sam} {
		if why := refused3605(t, who.c, map[string]any{"command": "send", "chat": chat, "text": "21"}); !strings.Contains(why, "go_on") && !strings.Contains(why, "go on") {
			t.Errorf("the 21st is refused with %q", why)
		}
	}
	if page := ask3605(dana, "send", map[string]any{"chat": chat, "text": "21", "go_on": true}); asString(asMap(page["message"])["text"]) != "21" {
		t.Errorf("told to go on, it answers %v", page)
	}
	ask3605(sam, "send", map[string]any{"chat": chat, "text": "22"})
}

// TestIssue3605_AWaitAnswersWithinASecond is criterion 3.
func TestIssue3605_AWaitAnswersWithinASecond(t *testing.T) {
	waits := []wait3605{open3605(t), open3605(t), open3605(t)}
	first := waits[0]
	readWithin(t, "a wait of 2 seconds for nothing", 5*time.Second, func() {
		started := time.Now()
		none := ask3605(first.dana, "read", map[string]any{"chat": first.chat, "after": 1, "wait_seconds": 2})
		if took := time.Since(started); len(asList(none["messages"])) != 0 || took < 2*time.Second || none["seq"] != float64(1) {
			t.Errorf("when nothing came, after %v it answers %v", took, none)
		}
	})
	for i := range waits {
		waits[i].heard = make(chan map[string]any, 1)
		go func(w wait3605) {
			w.heard <- ask3605(w.dana, "read", map[string]any{"chat": w.chat, "after": 1, "wait_seconds": 60})
		}(waits[i])
	}
	time.Sleep(3 * time.Second) // The waits are open, and the first request of each has ended or is about to.
	round := 0
	readWithin(t, "a wait that is answered", time.Second, func() {
		w := waits[round]
		round++
		say3602(t, w.sam.c, w.chat, "Ready", nil)
		got := <-w.heard
		if said := asList(got["messages"]); len(said) != 1 || said[0]["text"] != "Ready" {
			t.Errorf("the wait answers %v", got)
		}
	})
}

// wait3605 is a chat with one message in it, and what the wait for the next answers.
type wait3605 struct {
	dana, sam person3603
	chat      string
	heard     chan map[string]any
}

func open3605(t *testing.T) wait3605 {
	t.Helper()
	dana, sam := pair3605(t)
	return wait3605{dana: dana, sam: sam, chat: asString(ask3605(dana, "send", map[string]any{"people": sam.email, "text": "Ready?"})["chat"])}
}

// TestIssue3605_EveryCommand is criterion 4.
func TestIssue3605_EveryCommand(t *testing.T) {
	dana, sam := pair3605(t)
	file := dana.c.call("manage_resource", map[string]any{"action": "create", "scope": "user", "display_name": "Plan", "filename": "plan.txt", "content_type": "text/plain", "content": "the floor plan", "description": "Acceptance #3605"})
	id := asString(file["resource_id"])
	if id == "" {
		t.Fatalf("a new file has no id: %v", file)
	}
	first := ask3605(dana, "send", map[string]any{"people": []any{sam.email}, "text": "The plan", "files": "mcp:resource:" + id})
	chat, message := asString(first["chat"]), asString(asMap(first["message"])["id"])
	files := asList(asMap(first["message"])["files"])
	if len(files) != 1 || files[0]["name"] != "plan.txt" {
		t.Fatalf("the file that was sent reads %v", first)
	}
	if got := ask3605(sam, "read_file", map[string]any{"chat": chat, "file": files[0]["id"]}); got["text"] != "the floor plan" {
		t.Errorf("the file reads %v", got)
	}
	reply := ask3605(sam, "send", map[string]any{"chat": chat, "text": "Thank yuo", "reply_to": message})
	if got := ask3605(sam, "edit", map[string]any{"chat": chat, "message": asMap(reply["message"])["id"], "text": "Thank you"}); asString(asMap(got["message"])["text"]) != "Thank you" {
		t.Errorf("the changed message reads %v", got)
	}
	if got := ask3605(sam, "react", map[string]any{"chat": chat, "message": message, "reaction": "thanks"}); !strings.Contains(text2892(got), "thanks") {
		t.Errorf("a reaction answers %v", got)
	}
	ask3605(sam, "react", map[string]any{"chat": chat, "message": message, "reaction": "thanks", "on": false})
	if got := asList(ask3605(dana, "read", map[string]any{"chat": chat, "message": message})["messages"]); len(got) != 2 || got[1]["text"] != "Thank you" || got[1]["reply_to"] != message {
		t.Errorf("the thread reads %v", got)
	}
	if got := asList(ask3605(dana, "search", map[string]any{"query": "THANK you"})["messages"]); len(got) != 1 || got[0]["chat"] != chat {
		t.Errorf("the search finds %v", got)
	}
	about := ask3605(dana, "about", map[string]any{"people": sam.email})
	if len(asList(about["people"])) != 2 || len(asList(about["files"])) != 1 {
		t.Errorf("about the chat: %v", about)
	}
	for range 3 {
		say3602(t, sam.c, chat, "One more", nil)
	}
	page := ask3605(dana, "read", map[string]any{"chat": chat, "limit": 2})
	if len(asList(page["messages"])) != 2 || page["earlier"] != true {
		t.Errorf("the latest two read %v", page)
	}
	if got := asList(ask3605(dana, "read", map[string]any{"chat": chat, "before": asList(page["messages"])[0]["seq"]})["messages"]); len(got) != 2 || got[0]["id"] != message {
		t.Errorf("before them stand %v", got)
	}
	ask3605(dana, "mark_read", map[string]any{"chat": chat, "seq": 1})
	if got := direct3768(dana, map[string]any{"new": false}); len(got) != 1 || got[0]["new"] == float64(0) {
		t.Errorf("read up to the first, the list says %v", got)
	}
	ask3605(dana, "mark_read", map[string]any{"chat": chat})
	if got := direct3768(dana, map[string]any{"new": true}); len(got) != 0 {
		t.Errorf("read to the end, these have something new: %v", got)
	}
	if got := ask3605(dana, "delete", map[string]any{"chat": chat, "message": message}); got["deleted"] != message {
		t.Errorf("a deleted message answers %v", got)
	}
	if got := ask3605(sam, "read", map[string]any{"chat": chat, "message": message}); strings.Contains(text2892(got), "The plan") {
		t.Errorf("what was deleted reads %v", got)
	}
}

// TestIssue3605_AProjectsChatByItsName: the chat of a project, named by the project.
func TestIssue3605_AProjectsChatByItsName(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	name := "Acc 3605 " + unique1568()
	status, made := owner.rest(http.MethodPost, "/api/v1/portal/projects", jsonBody(t, map[string]any{"name": name}))
	project := asString(made["id"])
	if project == "" {
		t.Fatalf("making a project: %d %v", status, made)
	}
	t.Cleanup(func() { owner.rest(http.MethodDelete, "/api/v1/portal/projects/"+project, http.NoBody) })
	sent := owner.call(tool3605, map[string]any{"command": "send", "project": name, "text": "We start on Monday"})
	if sent["chat"] != project {
		t.Errorf("the message went to %v, want the project's chat", sent)
	}
	got := asList(owner.call(tool3605, map[string]any{"command": "read", "project": project})["messages"])
	if len(got) != 1 || got[0]["text"] != "We start on Monday" || got[0]["sent_with"] == nil {
		t.Errorf("the project's chat reads %v", got)
	}
	peer := connectAs(t, devPeerAPIKey)
	if why := refused3605(t, peer, map[string]any{"command": "read", "project": project}); strings.Contains(why, name) {
		t.Errorf("somebody outside the project is told %q", why)
	}
}

// TestIssue3605_TwoOfOneName is criterion 5.
func TestIssue3605_TwoOfOneName(t *testing.T) {
	admin := connect(t)
	first := "Zora" + unique1568()
	dana := newPerson3603(t, admin, "Dana", "Ruiz")
	one, two := newPerson3603(t, admin, first, "Cole"), newPerson3603(t, admin, first, "Reed")
	why := refused3605(t, dana.c, map[string]any{"command": "send", "people": first, "text": "Hello"})
	if !strings.Contains(why, one.email) || !strings.Contains(why, two.email) || !strings.Contains(why, "Nothing was sent") {
		t.Errorf("a name of two people is refused with %q", why)
	}
	for _, p := range []person3603{dana, one, two} {
		if got := direct3768(p, nil); len(got) != 0 {
			t.Errorf("%s has %v", p.email, got)
		}
	}
	if got := ask3605(dana, "send", map[string]any{"people": []any{first + " reed"}, "text": "Hello"}); asString(asList(got["people"])[0]["email"]) != two.email {
		t.Errorf("with the last name it went to %v", got)
	}
}

// TestIssue3605_NobodyElsesAssistant is criterion 6: no command of another person's
// assistant, or of a key that an administrator made, tells of a direct chat by any id.
func TestIssue3605_NobodyElsesAssistant(t *testing.T) {
	dana, sam := pair3605(t)
	admin := connect(t)
	other := newPerson3603(t, admin, "Kim", "Lee")
	sent := ask3605(dana, "send", map[string]any{"people": sam.email, "text": "zq the offer"})
	chat, message := asString(sent["chat"]), asString(asMap(sent["message"])["id"])
	madeUp := "cht_" + strings.Repeat("a", len(chat)-4)
	for who, c := range map[string]*client{"another person": other.c, "an administrator": admin, "a key an administrator made for one of them": connectAs(t, keyFor3603(t, admin, sam.email)), "a service key": connectAs(t, keyOutsider2892)} {
		for _, call := range []map[string]any{
			{"command": "read"}, {"command": "read", "message": message}, {"command": "read", "after": 0}, {"command": "read", "after": 0, "wait_seconds": 1}, {"command": "send", "text": "hello"},
			{"command": "edit", "message": message, "text": "x"}, {"command": "delete", "message": message}, {"command": "react", "message": message, "reaction": "eyes"},
			{"command": "mark_read"}, {"command": "about"}, {"command": "read_file", "file": "chf_x"}, {"command": "search", "query": "offer"},
		} {
			call["chat"] = chat
			why := refused3605(t, c, call)
			call["chat"] = madeUp
			if none := refused3605(t, c, call); why != none {
				t.Errorf("%s is told %q by %v, and %q for a made-up chat", who, why, call, none)
			}
		}
		if got := c.call(tool3605, map[string]any{"command": "list"}); strings.Contains(text2892(got), chat) {
			t.Errorf("%s lists it: %v", who, got)
		}
	}
}

// TestIssue3605_TheBuiltInPageDescribesIt is criterion 7, for what an assistant reads.
func TestIssue3605_TheBuiltInPageDescribesIt(t *testing.T) {
	page := asJSON(fetch2917(t, connect(t), "mcp:knowledge_page:platform-chat"))
	for _, words := range []string{tool3605, "wait_seconds", "go_on", "unless the person asks", "ENCRYPTION_KEY"} {
		if !strings.Contains(page, words) {
			t.Errorf("the page on chat does not say %q", words)
		}
	}
}
