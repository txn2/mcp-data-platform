//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3756: somebody who is given a work item finds "Assigned to you"
// in their Inbox, and by email as they choose under Settings > Emails. One change
// of many items is one notice, nobody is told what they gave themselves, and
// nothing is sent of an item that is no longer theirs or that they cannot open.
//
// Wire forms: assignee is a string of an address, on work_create, on work_update
// and in the entries of work_items, which is sent as an array of objects and as
// that array in a string of JSON. The portal's routes take JSON objects: PATCH
// work with assignee and base_version, POST work, and POST work/bulk with items an
// array of objects. notification-prefs takes categories as an object of strings.

// notices3756 is what a person's Inbox says of work given to them with some text in
// it, the oldest first.
func notices3756(t *testing.T, c *client, with string) []map[string]any {
	t.Helper()
	out := asList(portal3712(t, c, "/notifications/list?f.category=assigned&per_page=200&q="+url.QueryEscape(with))["items"])
	slices.Reverse(out)
	return out
}

// awaitNotice3756 waits until a person's Inbox has n notices about something and
// gives them.
func awaitNotice3756(t *testing.T, c *client, with string, n int) []map[string]any {
	t.Helper()
	var got []map[string]any
	waitFor(t, fmt.Sprintf("%d notices about %s", n, with), func() (bool, string) {
		got = notices3756(t, c, with)
		return len(got) == n, asJSON(got)
	})
	return got
}

// quiet3756 has the peer told as somebody who was given no work for an hour: more
// than thirty notices an hour from one person are not emailed, and every other
// criterion gives work to the same person.
func quiet3756(t *testing.T) {
	t.Helper()
	if _, err := devDB(t).ExecContext(t.Context(), `UPDATE notifications SET created_at = created_at - INTERVAL '2 hours' WHERE category = 'assigned' AND recipient = $1 AND created_at > now() - INTERVAL '1 hour'`, emailPeer2892); err != nil {
		t.Fatal(err)
	}
}

// choose3756 sets how the peer is emailed about work given to them until the test
// ends.
func choose3756(t *testing.T, c *client, mode string) {
	t.Helper()
	was := asMap(portal3712(t, c, "/notification-prefs")["categories"])["assigned"]
	if was == nil {
		t.Fatal("there is no choice for work that is assigned")
	}
	put := func(mode any) {
		ask3711(t, c, http.StatusOK, http.MethodPut, "/notification-prefs", map[string]any{"categories": map[string]any{"assigned": mode}})
	}
	put(mode)
	t.Cleanup(func() { put(was) })
}

// settled3756 is the state of the peer's one notice about each of some work items,
// once it is due and no longer waits to be sent. They are due together: what is due
// is looked for every so often, and one after the other they outlast a connection.
func settled3756(t *testing.T, refs ...string) map[string]string {
	t.Helper()
	db := devDB(t)
	const mine = ` WHERE recipient = $1 AND category = 'assigned' AND payload->'assigned'->>'reference' = $2`
	for _, ref := range refs {
		if res, err := db.ExecContext(t.Context(), `UPDATE notifications SET scheduled_for = now()`+mine, emailPeer2892, ref); err != nil {
			t.Fatal(err)
		} else if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("%d notices about %s are stored, want 1", n, ref)
		}
	}
	out := map[string]string{}
	for _, ref := range refs {
		waitFor(t, "the notice about "+ref+" is decided", func() (bool, string) {
			status := ""
			err := db.QueryRowContext(t.Context(), `SELECT status FROM notifications`+mine, emailPeer2892, ref).Scan(&status)
			out[ref] = status
			return err == nil && status != "pending" && status != "sending", status
		})
	}
	return out
}

// TestIssue3756_WorkGivenToSomebodyIsInTheirInbox covers criterion 1: work given
// to a person at creation and later, in the portal and through manage_project, is
// in their Inbox with who gave it, the item and its project; it opens the item, and
// is emailed.
func TestIssue3756_WorkGivenToSomebodyIsInTheirInbox(t *testing.T) {
	quiet3756(t)
	w := newWork3711(t, "Harbor Street")
	choose3756(t, w.peer, "immediate")
	name := asString(at3712(w.do(t, "get", nil), "name"))
	made := w.item(t, map[string]any{"title": "Order the tills", "assignee": emailPeer2892})
	later := w.item(t, map[string]any{"title": "Count the float"})
	w.do(t, "work_update", map[string]any{"ref": later["reference"], "assignee": emailPeer2892})
	inPortal := w.item(t, map[string]any{"title": "Paint the door"})
	ask3711(t, w.lead, http.StatusOK, http.MethodPatch, "/projects/"+w.id+"/work/"+asString(inPortal["reference"]), map[string]any{"assignee": emailPeer2892, "base_version": inPortal["version"]})
	fourth := ask3711(t, w.lead, http.StatusCreated, http.MethodPost, "/projects/"+w.id+"/work", map[string]any{"title": "Fit the shelves", "assignee": emailPeer2892})
	for title, ref := range map[string]string{
		"Order the tills": asString(made["reference"]), "Count the float": asString(later["reference"]),
		"Paint the door": asString(inPortal["reference"]), "Fit the shelves": asString(fourth["reference"]),
	} {
		n := awaitNotice3756(t, w.peer, ref, 1)[0]
		if says := asString(n["subject"]); !strings.Contains(says, " assigned ") || !strings.Contains(says, title) || !strings.HasSuffix(says, " to you") {
			t.Errorf("about %s it says %q", ref, says)
		}
		if n["excerpt"] != ref+" in "+name || n["unread"] != true {
			t.Errorf("about %s: %v", ref, n)
		}
		if link := asString(n["link"]); !strings.HasSuffix(link, "/projects/"+w.id+"/work/"+ref) {
			t.Errorf("the notice about %s opens %s", ref, link)
		}
	}
	waitFor(t, "the email about "+name, func() (bool, string) {
		mails := mailsWith2906(t, emailPeer2892, "Order the tills")
		return slices.ContainsFunc(mails, func(m mail2743) bool {
			return strings.Contains(m.text, name) && strings.Contains(m.text, asString(made["reference"]))
		}), asJSON(len(mails))
	})
}

// TestIssue3756_NobodyIsToldWhatTheyGaveThemselves covers criterion 2: a person who
// takes an item, in the portal or through their own agent, is told nothing, and so is
// whoever gives one away.
func TestIssue3756_NobodyIsToldWhatTheyGaveThemselves(t *testing.T) {
	w := newWork3711(t, "Own work")
	mine := w.item(t, map[string]any{"title": "Order the tills"})
	ref := asString(mine["reference"])
	ask3711(t, w.peer, http.StatusOK, http.MethodPatch, "/projects/"+w.id+"/work/"+ref, map[string]any{"assignee": emailPeer2892, "base_version": mine["version"]})
	agents := asString(asMap(w.peer.call("manage_project", map[string]any{"command": "work_create", "project": w.id, "title": "Count the float", "assignee": emailPeer2892})["work_item"])["reference"])
	// The last one is told, so whatever came of the others is there by then.
	last := asString(w.item(t, map[string]any{"title": "Paint the door", "assignee": emailPeer2892})["reference"])
	awaitNotice3756(t, w.peer, last, 1)
	for _, ref := range []string{ref, agents} {
		if got := notices3756(t, w.peer, ref); len(got) != 0 {
			t.Errorf("they are told of %s, which they gave themselves: %v", ref, got)
		}
	}
	if got := notices3756(t, w.lead, last); len(got) != 0 {
		t.Errorf("who gave it away is told: %v", got)
	}
}

// TestIssue3756_OneChangeOfTwentyIsOneNotice covers criterion 3: twenty items given
// at once are one notice and one email with their number, in each way there is to
// give them at once.
func TestIssue3756_OneChangeOfTwentyIsOneNotice(t *testing.T) {
	quiet3756(t)
	const many = 20
	entries := func(mark string) []any {
		out := make([]any, many)
		for i := range out {
			out[i] = map[string]any{"title": fmt.Sprintf("%s %d", mark, i), "assignee": emailPeer2892}
		}
		return out
	}
	for form, give := range map[string]func(*testing.T, *work3259){
		"an array": func(t *testing.T, w *work3259) { w.do(t, "work_create", map[string]any{"work_items": entries("Item")}) },
		"a string of JSON": func(t *testing.T, w *work3259) {
			w.do(t, "work_create", map[string]any{"work_items": asJSON(entries("Item"))})
		},
		"the board": func(t *testing.T, w *work3259) {
			items := make([]any, many)
			for i := range items {
				it := w.item(t, map[string]any{"title": fmt.Sprintf("Item %d", i)})
				items[i] = map[string]any{"ref": it["id"], "base_version": it["version"], "assignee": emailPeer2892}
			}
			if out := ask3711(t, w.lead, http.StatusOK, http.MethodPost, "/work/bulk", map[string]any{"items": items}); len(asList(out["items"])) != many {
				t.Fatalf("giving twenty on the board: %v", out)
			}
		},
	} {
		t.Run(form, func(t *testing.T) {
			w := newWork3711(t, "At once")
			choose3756(t, w.peer, "immediate")
			name := asString(at3712(w.do(t, "get", nil), "name"))
			give(t, w)
			n := awaitNotice3756(t, w.peer, name, 1)[0]
			if says := asString(n["subject"]); !strings.HasSuffix(says, " assigned 20 work items to you") || n["excerpt"] != "In "+name {
				t.Errorf("it says %q, %q", says, n["excerpt"])
			}
			waitFor(t, "the email", func() (bool, string) {
				status := ""
				err := devDB(t).QueryRowContext(t.Context(), `SELECT string_agg(status, ' ') FROM notifications WHERE recipient = $1 AND category = 'assigned' AND payload->'assigned'->>'project' = $2`, emailPeer2892, name).Scan(&status)
				return err == nil && status == "sent", status
			})
		})
	}
}

// TestIssue3756_TurnedOff covers criterion 4: with the type off nothing is emailed
// and it is still in the Inbox. What its desktop alert does is #3752's criterion.
func TestIssue3756_TurnedOff(t *testing.T) {
	w := newWork3711(t, "Quiet")
	choose3756(t, w.peer, "off")
	title := "Order the tills " + unique1579()
	ref := asString(w.item(t, map[string]any{"title": title, "assignee": emailPeer2892})["reference"])
	awaitNotice3756(t, w.peer, ref, 1)
	status := ""
	if err := devDB(t).QueryRowContext(t.Context(), `SELECT status FROM notifications WHERE recipient = $1 AND payload->'assigned'->>'reference' = $2`, emailPeer2892, ref).Scan(&status); err != nil || status != "inbox" {
		t.Errorf("with the type off it is stored as %q (%v), want nothing to send", status, err)
	}
	if n := len(mailsWith2906(t, emailPeer2892, title)); n != 0 {
		t.Errorf("%d emails to somebody who turned them off", n)
	}
}

// TestIssue3756_NothingIsSentOfWorkThatIsNotTheirs covers criterion 5: a notice that
// waits for the daily email is not sent once the person is off the team, or once the
// item was given to somebody else or to nobody, and the first of them is not in their
// Inbox either.
func TestIssue3756_NothingIsSentOfWorkThatIsNotTheirs(t *testing.T) {
	quiet3756(t)
	left, kept := newWork3711(t, "Left"), newWork3711(t, "Still theirs")
	choose3756(t, left.peer, "daily")
	give := func(w *work3259, what string) (title, ref string) {
		title = what + " " + unique1579()
		ref = asString(w.item(t, map[string]any{"title": title, "assignee": emailPeer2892})["reference"])
		awaitNotice3756(t, w.peer, ref, 1)
		return title, ref
	}
	theirs, theirsRef := give(kept, "Still theirs")
	gone, goneRef := give(left, "Off the team")
	taken, takenRef := give(kept, "Taken back")
	handed, handedRef := give(kept, "Handed on")
	left.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	kept.do(t, "work_update", map[string]any{"ref": takenRef, "assignee": ""})
	kept.do(t, "work_update", map[string]any{"ref": handedRef, "assignee": "asset.owner@example.com"})

	settled := settled3756(t, goneRef, takenRef, handedRef, theirsRef)
	for title, ref := range map[string]string{gone: goneRef, taken: takenRef, handed: handedRef} {
		if status := settled[ref]; status != "inbox" {
			t.Errorf("the notice about %q is %q, want it not sent", title, status)
		}
		if n := len(mailsWith2906(t, emailPeer2892, title)); n != 0 {
			t.Errorf("%d emails name %q", n, title)
		}
	}
	if status := settled[theirsRef]; status != "sent" {
		t.Errorf("the notice about work that is still theirs is %q", status)
	}
	if n := len(mailsWith2906(t, emailPeer2892, theirs)); n != 1 {
		t.Errorf("%d emails about work that is still theirs, want 1", n)
	}
	if got := notices3756(t, left.peer, goneRef); len(got) != 0 {
		t.Errorf("off the team, their Inbox says %v", got)
	}
}

// TestIssue3756_AnAutomationTellsToo: work that an automation gives to a person is
// told to them, and says that the automation's author gave it.
func TestIssue3756_AnAutomationTellsToo(t *testing.T) {
	quiet3756(t)
	s := newStarts3740(t, "By itself")
	source := fmt.Sprintf("    platform.call(\"manage_project\", {\"command\": \"work_create\", \"project\": %q, \"work_items\": [{\"title\": \"Item %%d\" %% n, \"assignee\": %q} for n in range(3)]})\n", s.id, emailPeer2892)
	if run := run1579(t, s.lead, s.script(s.lead, source), map[string]any{}); run["status"] != "succeeded" {
		t.Fatalf("the run: %v", run)
	}
	n := awaitNotice3756(t, s.peer, asString(at3712(s.do(t, "get", nil), "name")), 1)[0]
	if says := asString(n["subject"]); !strings.HasSuffix(says, " assigned 3 work items to you") {
		t.Errorf("it says %q", says)
	}
}
