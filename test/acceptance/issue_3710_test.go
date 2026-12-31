//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Issue #3710: a waiting request is taken by one of the people who may decide
// it, handed to another, put back, and never forgotten: the person it waits on
// is reminded after a period, and after a longer one the others see it too.
//
// The buttons, the sheet and the words "Taken by" are the vitest cases of
// ui/src/pages/approvals/Holder.test.tsx. That two replicas remind once, and
// that one of two changes at the same moment is written, are RealDB tests of
// internal/waitson/holding and internal/httpserver/accessreqwire.
//
// Threat model: who has a request is told to those who may read it and to
// nobody else; what one person wrote to another only to those who may decide
// it, never to the audit log. An agent changes none of it for its person.
//
// Wire forms: POST .../waiting/{kind}/{id}/holder takes a JSON object of
// person, note and held_by strings, an empty object and no body at all; DELETE
// on it, GET on it and on .../people, and POST on .../remind take no body. PUT
// /api/v1/admin/settings/approval-queue-alert takes remind_person_days and
// show_others_days as whole numbers, 0 for never. manage_approval get takes id
// as a string, and api_invoke_endpoint path as a string and body as an object.

func holder3710(kind, id string) string {
	return "/api/v1/portal/waiting/" + kind + "/" + url.PathEscape(id) + "/holder"
}

// change3710 changes whose a request is and fails unless it answers want.
func change3710(t *testing.T, c *client, method, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	status, out := c.rest(method, path, jsonBody(t, body))
	if status != want {
		t.Fatalf("%s %s with %v answers %d, want %d: %v", method, path, body, status, want, out)
	}
	return out
}

// held3710 fails unless c finds the request in the administrators' group, with
// the person who has it, "" for nobody, and why.
func held3710(t *testing.T, c *client, id, person, why string) map[string]any {
	t.Helper()
	on := asMap(queued3600(t, c, id)["waits_on"])
	people := asAnyList(on["people"])
	if on["why"] != why || (person == "") != (len(people) == 0) || (person != "" && !strings.EqualFold(asString(people[0]), person)) {
		t.Errorf("the group says the request waits on %v; want %q, %s", on, person, why)
	}
	return on
}

// told3710 is how many notices whose subject begins so person has about the
// site.
func told3710(t *testing.T, site, person, begins string) int {
	t.Helper()
	n := 0
	for to, subjects := range issue2873Subjects(t, site) {
		for _, subject := range subjects {
			if strings.EqualFold(to, person) && strings.Contains(subject, begins) {
				n++
			}
		}
	}
	return n
}

// ago3710 sets back when a request was asked.
func ago3710(t *testing.T, id string, days int) {
	t.Helper()
	if _, err := devDB(t).Exec(`UPDATE approval_requests SET created_at = NOW() - make_interval(days => $2, hours => 1) WHERE id = $1`, id, days); err != nil {
		t.Fatalf("setting the request back %d days: %v", days, err)
	}
}

// TestIssue3710_TakenHandedAndPutBack: C, a member, asks to release their own
// site, which waits on nobody in particular. B takes it: B has one, and A sees
// that B has it. B hands it to A: A is told, A has one, B none. A puts it back:
// it is the group's again. Each change is on the request with who and when and
// in the audit log, and none of them decided anything.
func TestIssue3710_TakenHandedAndPutBack(t *testing.T) {
	p := newPeople3600(t)
	s, id := asksToRelease3600(t, p.c, p.c)
	at := holder3710("approval", id)
	p.numbers(t, 0, 0, 0)

	change3710(t, p.b.c, http.MethodPost, at, map[string]any{}, http.StatusOK)
	p.numbers(t, 0, 1, 0)
	held3710(t, p.a.c, id, p.b.email, "taken")
	if queued3600(t, p.b.c, id) != nil {
		t.Error("what B took is among B's administrator requests too")
	}
	if status, _ := p.b.c.rest(http.MethodPost, at, http.NoBody); status != http.StatusOK {
		t.Errorf("taking again what is theirs, with no body: %d", status)
	}

	const note = "You know this site better."
	out := change3710(t, p.b.c, http.MethodPost, at, map[string]any{"person": p.a.email, "note": note, "held_by": p.b.email}, http.StatusOK)
	if out["notified"] != true {
		t.Errorf("A was not told: %v", out)
	}
	p.numbers(t, 1, 0, 0)
	if on := held3710(t, p.b.c, id, p.a.email, "handed"); !strings.EqualFold(asString(on["by"]), p.b.email) || on["at"] == nil {
		t.Errorf("the group does not say who handed it over and when: %v", on)
	}
	pollUntil(t, "the notice to A", 20*time.Second, func() (bool, string) {
		n := told3710(t, s.name, p.a.email, "handed you a request")
		return n == 1, fmt.Sprint(n)
	})

	change3710(t, p.a.c, http.MethodDelete, at, nil, http.StatusOK)
	p.numbers(t, 0, 0, 0)
	held3710(t, p.a.c, id, "", "queue")

	var said []string
	for _, c := range rows(t, p.a.c.got(at), "changes") {
		said = append(said, fmt.Sprint(c["what"]))
		if c["by"] == nil || c["at"] == nil {
			t.Errorf("a change does not say who made it and when: %v", c)
		}
	}
	if strings.Join(said, " ") != "taken handed put_back" {
		t.Errorf("the request has the changes %v", said)
	}
	if text := asJSON(p.c.c.got(at)); strings.Contains(text, note) {
		t.Errorf("C, who asked and may not decide it, reads what B wrote to A: %s", text)
	}
	audited3710(t, id, note, "waiting.take", "waiting.hand", "waiting.put_back")
	if page := p.a.c.got("/api/v1/portal/approvals/" + id + "/page"); page["status"] != "pending" {
		t.Errorf("the request is %v after nobody decided it", page["status"])
	}
}

// audited3710 fails unless each of the changes of a request is in the audit
// log, and the message in none of them.
func audited3710(t *testing.T, id, note string, tools ...string) {
	t.Helper()
	db := devDB(t)
	for _, tool := range tools {
		pollUntil(t, tool+" in the audit log", 20*time.Second, func() (bool, string) {
			var n, notes int
			if err := db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE parameters::text LIKE '%' || $3 || '%') FROM audit_logs
				WHERE tool_name = $1 AND parameters->>'id' = $2 AND user_email <> ''`, tool, id, note).Scan(&n, &notes); err != nil {
				t.Fatal(err)
			}
			if notes > 0 {
				t.Errorf("the audit log holds what one person wrote to another (%s)", tool)
			}
			return n > 0, fmt.Sprint(n)
		})
	}
}

// TestIssue3710_OfTwoWhoTakeItOneGetsIt: A and B take the same request at the
// same moment. One has it, and the other is told who.
func TestIssue3710_OfTwoWhoTakeItOneGetsIt(t *testing.T) {
	p := newPeople3600(t)
	_, id := asksToRelease3600(t, p.c, p.c)
	type answer struct {
		status int
		detail string
	}
	both, got := []keyed2907{p.a, p.b}, make([]answer, 2)
	var all sync.WaitGroup
	for i, who := range both {
		body := jsonBody(t, map[string]any{})
		all.Go(func() {
			status, out := who.c.rest(http.MethodPost, holder3710("approval", id), body)
			got[i] = answer{status, asString(out["detail"])}
		})
	}
	all.Wait()
	won := 0
	if got[1].status == http.StatusOK {
		won = 1
	}
	lost := got[1-won]
	if got[won].status != http.StatusOK || lost.status != http.StatusConflict || !strings.Contains(lost.detail, "has this request now") {
		t.Fatalf("the two were answered %v", got)
	}
	want := []float64{0, 0}
	want[won] = 1
	p.numbers(t, want[0], want[1], 0)
	held3710(t, both[1-won].c, id, both[won].email, "taken")
}

// TestIssue3710_OnlyWhoMayDecideItChangesWhoseItIs: C, who asked, may not take
// it or have it, somebody who cannot open the request is answered as for one
// that does not exist, an agent is refused for its person, and a request that
// was decided has nobody to change. Whoever has it, another who may decide it
// still does.
func TestIssue3710_OnlyWhoMayDecideItChangesWhoseItIs(t *testing.T) {
	p := newPeople3600(t)
	_, id := asksToRelease3600(t, p.c, p.c)
	at := holder3710("approval", id)
	stranger := newKeyed2907(t, p.root, newPersona2290(t, p.root, "3710d", nil), "3710d")
	for _, r := range []struct {
		who          keyed2907
		method, path string
		want         int
	}{
		{p.c, http.MethodPost, "", http.StatusForbidden},
		{p.c, http.MethodDelete, "", http.StatusForbidden},
		{p.c, http.MethodGet, "/people", http.StatusForbidden},
		{p.c, http.MethodPost, "/remind", http.StatusForbidden},
		{stranger, http.MethodGet, "", http.StatusNotFound},
		{stranger, http.MethodPost, "", http.StatusNotFound},
		{stranger, http.MethodGet, "/people", http.StatusNotFound},
	} {
		out := change3710(t, r.who.c, r.method, at+r.path, nil, r.want)
		if r.want == http.StatusNotFound {
			if none := change3710(t, r.who.c, r.method, holder3710("approval", "apr_none")+r.path, nil, r.want); asJSON(none) != asJSON(out) {
				t.Errorf("a request they cannot open answers %v, and one that is not there %v", out, none)
			}
		}
	}
	change3710(t, p.a.c, http.MethodPost, at, map[string]any{"person": p.c.email}, http.StatusUnprocessableEntity)
	change3710(t, p.a.c, http.MethodPost, holder3710("feedback", "thr_1"), nil, http.StatusUnprocessableEntity)
	change3710(t, p.a.c, http.MethodPost, holder3710("nothing", id), nil, http.StatusNotFound)

	people := asJSON(p.a.c.got(at + "/people"))
	if !strings.Contains(people, p.a.email) || !strings.Contains(people, p.b.email) || strings.Contains(people, p.c.email) || strings.Contains(people, stranger.email) {
		t.Errorf("who may decide it is %s", people)
	}

	for _, call := range [][2]string{{http.MethodPost, at}, {http.MethodDelete, at}, {http.MethodPost, at + "/remind"}} {
		_, text, err := p.a.c.callRaw("api_invoke_endpoint", map[string]any{
			"connection": "platform-admin", "method": call[0], "path": call[1], "body": map[string]any{},
			"headers": map[string]string{"Content-Type": "application/json"},
			"purpose": "Acceptance #3710: an agent changes whose a request is.",
		})
		if err != nil || !strings.Contains(text, "APPROVAL_REQUIRED") {
			t.Errorf("an agent's %s %s was answered %s (%v)", call[0], call[1], text, err)
		}
	}
	held3710(t, p.a.c, id, "", "queue")

	change3710(t, p.a.c, http.MethodPost, at, nil, http.StatusOK)
	change3710(t, p.b.c, http.MethodDelete, at, nil, http.StatusConflict)
	change3710(t, p.b.c, http.MethodPost, "/api/v1/portal/approvals/"+id+"/approve", map[string]any{}, http.StatusOK)
	p.numbers(t, 0, 0, 0)
	change3710(t, p.a.c, http.MethodPost, at, nil, http.StatusConflict)
	change3710(t, p.a.c, http.MethodDelete, at, nil, http.StatusConflict)
}

// TestIssue3710_AnAccessRequestIsTakenToo: a request to open an asset of A
// waits on A. A hands it to B, an administrator, whose agent may not answer it
// and who gives the access.
func TestIssue3710_AnAccessRequestIsTakenToo(t *testing.T) {
	p := newPeople3600(t)
	asset, _ := asset2907(t, p.a.c, "3710")
	id := accessRequest2907(t, connectAs(t, devPeerAPIKey), "/api/v1/portal/assets/"+asset)
	at := holder3710("access_request", id)
	p.numbers(t, 1, 0, 0)
	change3710(t, p.a.c, http.MethodPost, at, map[string]any{"person": p.b.email}, http.StatusOK)
	p.numbers(t, 0, 1, 0)
	if e := entry2907(t, p.b.c, "access_request", id); asMap(e["waits_on"])["why"] != "handed" {
		t.Errorf("what waits on B does not say it was handed over: %v", e)
	}
	change3710(t, p.c.c, http.MethodPost, at, nil, http.StatusNotFound)
	for answer, body := range map[string]map[string]any{"/approve": {"permission": "viewer"}, "/decline": {}} {
		_, text, err := p.b.c.callRaw("api_invoke_endpoint", map[string]any{
			"connection": "platform-admin", "method": http.MethodPost, "path": "/api/v1/portal/access-requests/" + id + answer,
			"body": body, "purpose": "Acceptance #3710: an agent answers a request for access.",
		})
		if err != nil || !strings.Contains(text, "APPROVAL_REQUIRED") {
			t.Errorf("an agent's %s of a request for access was answered %s (%v)", answer, text, err)
		}
	}
	p.numbers(t, 0, 1, 0)
	change3710(t, p.b.c, http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", map[string]any{"permission": "viewer"}, http.StatusOK)
	p.numbers(t, 0, 0, 0)
}

// alert3710 is the settings of Settings > Approvals with the periods, and puts
// back what was there.
func alert3710(t *testing.T, root *client, remind, show int) {
	t.Helper()
	out := putSettings(t, root, "/api/v1/admin/settings/approval-queue-alert", map[string]any{"enabled": true, "remind_person_days": remind, "show_others_days": show})
	if number2588(out["remind_person_days"]) != remind || number2588(out["show_others_days"]) != show {
		t.Fatalf("the periods %d and %d were saved as %v", remind, show, out)
	}
}

// TestIssue3710_ARequestIsNotForgotten: a request that waits on A for three
// days reminds A, once. By hand it is not sent again the same day. After six
// days B sees it as well, with A's name and how long, and it still waits on A.
func TestIssue3710_ARequestIsNotForgotten(t *testing.T) {
	p := newPeople3600(t)
	alert3710(t, p.root, 2, 5)
	s, id := asksToRelease3600(t, p.a, p.c)
	at := holder3710("approval", id)
	change3710(t, p.a.c, http.MethodPost, at+"/remind", nil, http.StatusConflict)
	if n := told3710(t, s.name, p.a.email, "Reminder: "); n != 0 {
		t.Errorf("A was reminded %d times of a request of today", n)
	}

	ago3710(t, id, 3)
	reminders := func() (bool, string) {
		n := told3710(t, s.name, p.a.email, "Reminder: ")
		return n > 0, fmt.Sprint(n)
	}
	pollUntil(t, "the reminder to A (the stack needs MCP_PLATFORM_REVIEW_ALERT_INTERVAL set short)", time.Minute, reminders)
	if queued3600(t, p.b.c, id) != nil {
		t.Error("after three days the request is among B's administrator requests")
	}
	out := change3710(t, p.b.c, http.MethodPost, at+"/remind", nil, http.StatusTooManyRequests)
	if !strings.Contains(asString(out["detail"]), "once in 24 hours") {
		t.Errorf("the refusal does not say when it can be sent again: %v", out)
	}

	ago3710(t, id, 6)
	on := held3710(t, p.b.c, id, p.a.email, "owner")
	if number2588(on["days"]) != 6 || on["reminded_at"] == nil {
		t.Errorf("the group does not say how long it waits on A, and when A was reminded: %v", on)
	}
	p.numbers(t, 1, 0, 0)
	// Several checks later it is still one reminder.
	time.Sleep(12 * time.Second)
	if _, n := reminders(); n != "1" {
		t.Errorf("A was reminded %s times", n)
	}
}

// TestIssue3710_RemindedByHand: B reminds A of a request that waits on A.
func TestIssue3710_RemindedByHand(t *testing.T) {
	p := newPeople3600(t)
	s, id := asksToRelease3600(t, p.a, p.c)
	at := holder3710("approval", id) + "/remind"
	out := change3710(t, p.b.c, http.MethodPost, at, nil, http.StatusOK)
	if people := asJSON(out["people"]); !strings.Contains(people, p.a.email) || out["again_at"] == nil {
		t.Errorf("the reminder answers %v", out)
	}
	pollUntil(t, "the reminder to A", 20*time.Second, func() (bool, string) {
		n := told3710(t, s.name, p.a.email, "Reminder: ")
		return n == 1, fmt.Sprint(n)
	})
	change3710(t, p.b.c, http.MethodPost, at, nil, http.StatusTooManyRequests)
}

// TestIssue3710_WhoCanNoLongerDecideItHasItNoMore: D is an administrator by a
// role given to them in the platform. A hands D a request; when the role is
// taken away the request is the group's.
func TestIssue3710_WhoCanNoLongerDecideItHasItNoMore(t *testing.T) {
	p := newPeople3600(t)
	_, id := asksToRelease3600(t, p.c, p.c)
	d := newKeyed2907(t, p.root, newPersona2290(t, p.root, "3710d", nil), "3710d")
	roles := "/api/v1/admin/people/" + url.PathEscape(d.email) + "/roles"
	change3710(t, p.root, http.MethodPost, roles, map[string]any{"role": admins3600.role}, http.StatusOK)
	pollUntil(t, "D among those who may decide it", time.Minute, func() (bool, string) {
		people := asJSON(p.a.c.got(holder3710("approval", id) + "/people"))
		return strings.Contains(people, d.email), people
	})
	change3710(t, p.a.c, http.MethodPost, holder3710("approval", id), map[string]any{"person": d.email}, http.StatusOK)
	held3710(t, p.a.c, id, d.email, "handed")
	change3710(t, p.root, http.MethodDelete, roles+"/"+admins3600.role, nil, http.StatusOK)
	pollUntil(t, "the request back in the group", time.Minute, func() (bool, string) {
		on := asMap(queued3600(t, p.b.c, id)["waits_on"])
		return on["why"] == "queue" && len(asAnyList(on["people"])) == 0, asJSON(on)
	})
	p.numbers(t, 0, 0, 0)
}

// TestIssue3710_AnAgentIsToldWhatWaitsOnItsPerson: the answer that waits for
// A's own approval says so and gives the link. A's next session is told of it
// once, B's is not, and no session of what waits on the administrators.
func TestIssue3710_AnAgentIsToldWhatWaitsOnItsPerson(t *testing.T) {
	p := newPeople3600(t)
	_, group := asksToRelease3600(t, p.c, p.c)
	s := newSite2604(t, p.a.key, "acc3710-own-")
	s.publish(t, p.a.key, "one")
	res, text, err := p.a.c.callRaw("manage_site", map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"})
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("the agent's release did not wait for a person: %v %s", err, text)
	}
	id := requestIn2643(t, text)
	if !strings.Contains(text, "the person you work for") || !strings.Contains(text, "/portal/approvals/"+id) {
		t.Errorf("the answer does not say that it waits on A, with the link: %s", text)
	}
	got := p.a.c.call("manage_approval", map[string]any{"command": "get", "id": id})
	if asMap(got["waits_on"])["why"] != "asked" {
		t.Errorf("manage_approval does not say who it waits on: %v", got)
	}

	mine := connectAs(t, p.a.key).info
	list := asList(mine["waiting_on_you"])
	if len(list) != 1 || list[0]["id"] != id || !strings.Contains(asString(list[0]["link"]), "/portal/approvals/"+id) || number2588(mine["waiting_on_you_total"]) != 1 {
		t.Errorf("A's session is told of %v", mine["waiting_on_you"])
	}
	if told := asJSON(connectAs(t, p.b.key).info); strings.Contains(told, `"waiting_on_you"`) || strings.Contains(told, id) || strings.Contains(told, group) {
		t.Error("B's session is told of a request that does not wait on B")
	}
	change3710(t, p.a.c, http.MethodPost, holder3710("approval", group), nil, http.StatusOK)
	if n := number2588(connectAs(t, p.a.key).info["waiting_on_you_total"]); n != 2 {
		t.Errorf("A's session is told of %d requests after A took the other; want 2", n)
	}
}

// TestIssue3710_ThePeriodsHaveDefaultsAndCanBeOff: where nobody set them they
// are 2 and 5 days, 0 is never, and more than a year is refused.
func TestIssue3710_ThePeriodsHaveDefaultsAndCanBeOff(t *testing.T) {
	const path = "/api/v1/admin/settings/approval-queue-alert"
	root := connect(t)
	alert3710(t, root, 0, 0)
	if _, err := devDB(t).Exec(`UPDATE platform_settings SET value = value - 'remind_person_days' - 'show_others_days' WHERE section = 'approval_queue_alert'`); err != nil {
		t.Fatalf("settings as the last release saved them: %v", err)
	}
	if out := root.got(path); number2588(out["remind_person_days"]) != 2 || number2588(out["show_others_days"]) != 5 {
		t.Errorf("without a value the periods are %v and %v", out["remind_person_days"], out["show_others_days"])
	}
	if status, out := root.rest(http.MethodPut, path, jsonBody(t, map[string]any{"remind_person_days": 366})); status != http.StatusBadRequest {
		t.Errorf("a period of 366 days answers %d %v", status, out)
	}
	if out := root.got("/api/v1/admin/settings/review-queue-alert"); out["remind_person_days"] != nil {
		t.Errorf("knowledge, which waits on nobody by name, has a period: %v", out)
	}
}
