//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3752: a person chooses under Settings > Desktop alerts what
// Plexara Desktop alerts them to, the hours it stays quiet, and whether an alert
// says what was written, once for all of their computers. What an open app shows is
// what the stream of live updates names and GET desktop/alerts/{id} then gives.
//
// The hours at midnight and when the clocks change are TestQuietHours in
// internal/notification/desktopalerts, since no clock can be set here. That no alert
// shows while its item is in front, and what a click opens, are the vitest cases of
// ui/src/lib/live.
//
// Wire forms: PUT /api/v1/portal/desktop/alerts takes a JSON object of kinds an array
// of strings, an empty array and left out, quiet an object of a boolean and strings
// and left out, and show_message a boolean and left out; tz is a string in the query.
// POST .../alerts/test takes no body. GET /api/v1/portal/live takes app as "1".

const alerts3752 = "/desktop/alerts"

// kinds3752 is every type that can alert.
var kinds3752 = []string{"mention", "assigned", "comment", "approval", "message", "share", "script_run"}

func choose3752(t *testing.T, c *client, change map[string]any) map[string]any {
	t.Helper()
	return ask3711(t, c, http.StatusOK, http.MethodPut, alerts3752, change)
}

// restore3752 puts back at the end of a test what one of the standing people chose.
func restore3752(t *testing.T, c *client) {
	t.Helper()
	was := portal3712(t, c, alerts3752)
	t.Cleanup(func() { choose3752(t, c, was) })
}

// app3752 opens the stream of a computer that has the app open.
func app3752(t *testing.T, base, key, system string) *stream3601 {
	t.Helper()
	q := watch3601()
	q.Set("app", "1")
	return open3601(t, base, func(r *http.Request) (*http.Response, error) {
		r.Header.Set("User-Agent", "Mozilla/5.0 ("+system+") Plexara Desktop")
		return withKey3601(key)(r)
	}, q)
}

// anAlert waits for the next alert and gives which notification it is to.
func (s *stream3601) anAlert(t *testing.T, what string) string {
	t.Helper()
	late := time.After(channelWait)
	for {
		select {
		case e := <-s.events:
			if e.Kind == "alert" {
				return e.ID
			}
		case <-s.over:
			t.Fatalf("%s: the stream has ended", what)
		case <-late:
			t.Fatalf("%s: no alert; the stream said:\n%s", what, s.said())
		}
	}
}

// newest3752 is the newest notification of a type in a person's Inbox, or nil.
func newest3752(t *testing.T, c *client, category string) map[string]any {
	t.Helper()
	if found := asList(portal3712(t, c, "/notifications/list?per_page=1&f.category="+category)["items"]); len(found) > 0 {
		return found[0]
	}
	return nil
}

// silent3752 fails if the person is alerted to the next notification of a type,
// which cause has them told and their Inbox has to show.
func silent3752(t *testing.T, c *client, s *stream3601, category string, cause func()) {
	t.Helper()
	was := newest3752(t, c, category)["id"]
	mark := len(s.said())
	cause()
	var n map[string]any
	waitFor(t, "a new notification of type "+category+" in the Inbox", func() (bool, string) {
		n = newest3752(t, c, category)
		return n != nil && n["id"] != was, asJSON(n)
	})
	if status, out := c.rest(http.MethodGet, "/api/v1/portal"+alerts3752+"/"+asJSON(n["id"]), http.NoBody); status != http.StatusNotFound {
		t.Errorf("an alert of type %s that is not to be shown answers %d %v", category, status, out)
	}
	// What the stream says of the notification comes before the test alert.
	s.await(t, "the Inbox has something new", event3601{Kind: "inbox"})
	ask3711(t, c, http.StatusOK, http.MethodPost, alerts3752+"/test", nil)
	waitFor(t, "the test alert", func() (bool, string) { return strings.Contains(s.said()[mark:], `"test"`), s.said()[mark:] })
	if said := s.said()[mark:]; strings.Contains(said, `"alert"`) {
		t.Errorf("a notification of type %s alerts:\n%s", category, said)
	}
}

// TestIssue3752_EachTypeAlertsWhenItIsOn covers criterion 1: each type alerts when it
// is the only one that is on, and not when it is the only one that is off.
func TestIssue3752_EachTypeAlertsWhenItIsOn(t *testing.T) {
	for _, kind := range kinds3752 {
		t.Run(kind, func(t *testing.T) {
			root := connectFor(t, 5*time.Minute)
			who := newKeyed2907(t, root, admins3600, "3752"+strings.ReplaceAll(kind, "_", ""))
			cause := cause3752(t, root, who, kind)
			s := app3752(t, root.base, who.key, "Macintosh; Intel Mac OS X 10_15_7")

			if got := choose3752(t, who.c, map[string]any{"kinds": []any{kind}}); asJSON(got["kinds"]) != asJSON([]string{kind}) {
				t.Errorf("after choosing it alone: %v", got["kinds"])
			}
			cause()
			id := s.anAlert(t, "with "+kind+" on")
			a := portal3712(t, who.c, alerts3752+"/"+id)
			// Nothing was written with the share, so its title is all it says.
			if a["id"] != id || asString(a["title"]) == "" || (asString(a["body"]) == "") != (kind == "share") || !strings.HasPrefix(asString(a["path"]), "/portal/") {
				t.Errorf("the alert says %v", a)
			}
			if !slices.ContainsFunc(asList(portal3712(t, who.c, "/notifications/list?per_page=50&f.category="+kind)["items"]), func(n map[string]any) bool { return asJSON(n["id"]) == id }) {
				t.Errorf("the Inbox has no %s that is notification %s", kind, id)
			}

			others := slices.DeleteFunc(slices.Clone(kinds3752), func(k string) bool { return k == kind })
			choose3752(t, who.c, map[string]any{"kinds": others})
			silent3752(t, who.c, s, kind, cause)
		})
	}
}

// cause3752 has root do something that who is told of as kind, each time it is called.
func cause3752(t *testing.T, root *client, who keyed2907, kind string) func() {
	t.Helper()
	calls := 0
	said := func() string { calls++; return fmt.Sprintf("Acceptance 3752, %s %d, %s", kind, calls, unique1579()) }
	switch kind {
	case "mention", "assigned":
		w := newWork3711(t, "Alerts")
		w.member(t, who.email, "member")
		if kind == "assigned" {
			return func() { w.item(t, map[string]any{"title": said(), "assignee": who.email}) }
		}
		page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
		return func() { say3596(t, w.lead, page, said()+" "+mentionOf(who.email), nil) }
	case "comment":
		asset, _ := asset2907(t, who.c, "3752")
		share2908(t, who.c, asset, emailPeer2892, "viewer")
		peer := connectAtFor(t, root.base, keyPeer2892, 5*time.Minute)
		return func() { open2908(t, peer, map[string]any{"target_type": "asset", "asset_id": asset, "body": said()}) }
	case "message":
		sender := newTeam3044(t, nil).person("3752sends")
		return func() {
			sender.mcp.call("notify", map[string]any{"action": "send", "title": said(), "body": "Hello.", "people": []any{who.email}})
		}
	case "share":
		return func() {
			asset, _ := asset2907(t, root, "3752")
			share2908(t, root, asset, who.email, "viewer")
		}
	case "script_run":
		return func() {
			name := endpointName("acc-3752-fails")
			who.c.saveScript(map[string]any{"command": "create", "name": name, "source": "def main():\n    \"\"\"Fails.\"\"\"\n    fail(\"no rows for yesterday\", retryable = False)\n"}, nil)
			t.Cleanup(func() {
				who.c.schedulesOff(name)
				_, _, _ = who.c.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
			})
			who.c.scheduleSet(name, "* * * * *", "UTC", nil)
			fireNow1986(t, asString(who.c.call("manage_script", map[string]any{"command": "get", "name": name})["id"]))
		}
	case "approval":
		member := newKeyed2907(t, root, newPersona2290(t, root, "3752member", nil), "3752member")
		return func() {
			_, id := asksToRelease3600(t, member, member)
			change3710(t, root, http.MethodPost, holder3710("approval", id), map[string]any{"person": who.email, "note": said()}, http.StatusOK)
		}
	}
	t.Fatalf("nothing causes %s", kind)
	return nil
}

// hourIs3752 is a time zone in which it is hour now.
func hourIs3752(hour int) string {
	east := (hour - time.Now().UTC().Hour() + 24) % 24
	if east > 12 {
		return fmt.Sprintf("Etc/GMT+%d", 24-east)
	}
	return fmt.Sprintf("Etc/GMT-%d", east)
}

// TestIssue3752_NothingAlertsInQuietHours covers criterion 2: in quiet hours over
// midnight nothing alerts and it is in the Inbox; outside of them it alerts. They are
// in the time zone they were set in, wherever the reader is now.
func TestIssue3752_NothingAlertsInQuietHours(t *testing.T) {
	w := newWork3711(t, "Quiet hours")
	restore3752(t, w.peer)
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	mention := func() { say3596(t, w.lead, page, "Please look, "+mentionOf(emailPeer2892), nil) }
	s := app3752(t, w.peer.base, keyPeer2892, "Windows NT 10.0; Win64; x64")

	// It is between 23:00 and midnight there, with two hours of room on each side.
	quiet := map[string]any{"on": true, "from": "21:00", "to": "02:00", "zone": hourIs3752(23)}
	set := choose3752(t, w.peer, map[string]any{"kinds": kinds3752, "quiet": quiet, "show_message": true})
	if asJSON(set["quiet"]) != asJSON(quiet) {
		t.Errorf("the quiet hours read back as %v", set["quiet"])
	}
	if there := portal3712(t, w.peer, alerts3752+"?tz=Asia/Tokyo"); asJSON(there["quiet"]) != asJSON(quiet) {
		t.Errorf("read from another time zone they are %v", there["quiet"])
	}
	silent3752(t, w.peer, s, "mention", mention)

	quiet["from"], quiet["to"] = "02:00", "21:00"
	choose3752(t, w.peer, map[string]any{"quiet": quiet})
	mention()
	s.anAlert(t, "outside of the quiet hours")
}

// TestIssue3752_AHiddenMessageIsNotInTheAlert covers criterion 3: with the message
// hidden an alert says who wrote and nothing of what, and still opens the item.
func TestIssue3752_AHiddenMessageIsNotInTheAlert(t *testing.T) {
	w := newWork3711(t, "Private "+unique1579())
	restore3752(t, w.peer)
	choose3752(t, w.peer, map[string]any{"kinds": kinds3752, "quiet": map[string]any{"on": false, "from": "19:00", "to": "07:30", "zone": "UTC"}, "show_message": false})
	s := app3752(t, w.peer.base, keyPeer2892, "Macintosh; Intel Mac OS X 10_15_7")
	title, text := "tills"+unique1579(), "ledger"+unique1579()
	it := w.item(t, map[string]any{"title": "Order " + title})
	say3596(t, w.lead, asString(it["id"]), text+" "+mentionOf(emailPeer2892), nil)
	said := func() map[string]any { return portal3712(t, w.peer, alerts3752+"/"+s.anAlert(t, "a mention")) }
	hidden := said()
	at, err := url.Parse(asString(hidden["path"]))
	if hidden["body"] != "" || asString(hidden["title"]) == "" || err != nil || !strings.HasSuffix(at.Path, "/work/"+asString(it["reference"])) {
		t.Errorf("with the message hidden the alert is %v", hidden)
	}
	for _, never := range []string{title, text, "Private", "mentioned"} {
		if strings.Contains(asString(hidden["title"])+asString(hidden["body"]), never) {
			t.Errorf("with the message hidden the alert says %q: %v", never, hidden)
		}
	}
	choose3752(t, w.peer, map[string]any{"show_message": true})
	say3596(t, w.lead, asString(it["id"]), text+" "+mentionOf(emailPeer2892), nil)
	if shown := said(); !strings.Contains(asString(shown["title"])+asString(shown["body"]), text) {
		t.Errorf("with the message shown the alert is %v", shown)
	}
}

// TestIssue3752_ATestReachesEveryComputer covers criterion 4: a test alert goes to
// each computer that has the app open, whichever replica holds its stream, and not to
// a browser; with the app open nowhere it says so. The choices are the same wherever
// they are read.
func TestIssue3752_ATestReachesEveryComputer(t *testing.T) {
	found := replicas(t)
	root := connect(t)
	who := newKeyed2907(t, root, admins3600, "3752test")
	here, there := connectAt(t, found[0].base, who.key), connectAt(t, found[1].base, who.key)
	browser := open3601(t, found[0].base, withKey3601(who.key), nil)
	if out := ask3711(t, here, http.StatusOK, http.MethodPost, alerts3752+"/test", nil); asJSON(out["sent_to"]) != "[]" {
		t.Errorf("with the app open nowhere the test was sent to %v", out["sent_to"])
	}
	mac, windows := app3752(t, found[0].base, who.key, "Macintosh; Intel Mac OS X 10_15_7"), app3752(t, found[1].base, who.key, "Windows NT 10.0; Win64; x64")
	if out := ask3711(t, here, http.StatusOK, http.MethodPost, alerts3752+"/test", nil); len(asAnyList(out["sent_to"])) != 2 {
		t.Errorf("with two computers the test was sent to %v", out["sent_to"])
	}
	for name, s := range map[string]*stream3601{"the Mac": mac, "the Windows computer": windows} {
		waitFor(t, "the test alert on "+name, func() (bool, string) { return strings.Contains(s.said(), `"test"`), s.said() })
	}
	if strings.Contains(browser.said(), `"test"`) {
		t.Errorf("a browser was sent the test:\n%s", browser.said())
	}
	choose3752(t, here, map[string]any{"kinds": []any{}, "show_message": false})
	if got := portal3712(t, there, alerts3752); asJSON(got["kinds"]) != "[]" || got["show_message"] != false {
		t.Errorf("the other replica reads %v", got)
	}
	if status, out := here.rest(http.MethodPut, "/api/v1/portal"+alerts3752, jsonBody(t, map[string]any{"kinds": []any{"budget"}})); status != http.StatusBadRequest {
		t.Errorf("a type that does not alert is answered %d %v", status, out)
	}
}

// TestIssue3752_OffTheProjectNothingAlerts covers criterion 5: once somebody is off a
// project, nothing about it alerts, and what alerted before can no longer be read.
// Criterion 6, an ordinary browser, is told of its Inbox and of no alert.
func TestIssue3752_OffTheProjectNothingAlerts(t *testing.T) {
	left, own := newWork3711(t, "Left"), newWork3711(t, "Still theirs")
	restore3752(t, left.peer)
	choose3752(t, left.peer, map[string]any{"kinds": kinds3752, "quiet": map[string]any{"on": false, "from": "19:00", "to": "07:30", "zone": "UTC"}})
	page, other := asString(left.item(t, map[string]any{"title": "Order the tills"})["id"]), asString(own.item(t, map[string]any{"title": "Count the float"})["id"])
	s, browser := app3752(t, left.peer.base, keyPeer2892, "X11; Linux x86_64"), open3601(t, left.peer.base, withKey3601(keyPeer2892), nil)

	say3596(t, left.lead, page, "Before, "+mentionOf(emailPeer2892), nil)
	before := s.anAlert(t, "on the team")
	left.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	if status, out := left.peer.rest(http.MethodGet, "/api/v1/portal"+alerts3752+"/"+before, http.NoBody); status != http.StatusNotFound {
		t.Errorf("off the team the alert from before answers %d %v", status, out)
	}
	say3596(t, left.lead, page, "After, "+mentionOf(emailPeer2892), nil)
	say3596(t, own.lead, other, "Elsewhere, "+mentionOf(emailPeer2892), nil)
	// The later one of the two alerts, and it is the next one that does.
	next := portal3712(t, left.peer, alerts3752+"/"+s.anAlert(t, "the project they are still on"))
	if !strings.Contains(asString(next["path"]), own.id) || strings.Contains(asJSON(next), left.id) {
		t.Errorf("the next alert is %v", next)
	}
	browser.await(t, "a browser is told of the Inbox", event3601{Kind: "inbox"})
	if strings.Contains(browser.said(), `"alert"`) {
		t.Errorf("an ordinary browser is told of an alert:\n%s", browser.said())
	}
}
