//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Issue #3600: the Inbox badge counts what waits on the reader by name. Every
// waiting item says who it waits on; what waits on nobody in particular is in a
// group of its own that no badge counts; insights are counted in Knowledge
// alone; and a new request is told to the people it waits on.
//
// The browser cases are in ui/e2e/waiting-on-you: the bar, the tab and Home
// show one number, which each criterion below gives them.
//
// Wire forms: GET /api/v1/portal/waiting takes kind and limit in the query, and
// kind=insight, which an earlier release sent; GET .../approvals/list and
// .../approvals/{id}/page take no body; POST .../approvals/{id}/approve takes
// no body; POST .../sites/{site}/promote takes a JSON object of strings and
// manage_site promote the same as literal params; PUT /api/v1/portal/me/home
// takes a JSON object whose widget settings hold a list of strings.

// admins3600 is the persona every administrator has.
var admins3600 = persona2290{name: "admin", role: "dp_admin"}

// people3600 is two administrators and a member, none of whom has anything
// waiting on them.
type people3600 struct {
	root    *client
	a, b, c keyed2907
}

func newPeople3600(t *testing.T) people3600 {
	t.Helper()
	root := connect(t)
	p := people3600{
		root: root,
		a:    newKeyed2907(t, root, admins3600, "3600a"),
		b:    newKeyed2907(t, root, admins3600, "3600b"),
		c:    newKeyed2907(t, root, newPersona2290(t, root, "3600c", nil), "3600c"),
	}
	// Something of theirs, so that their Home is not that of a first day.
	asset, _ := asset2907(t, root, "3600 for everyone")
	for _, who := range []keyed2907{p.a, p.b, p.c} {
		share2908(t, root, asset, who.email, "viewer")
	}
	return p
}

// numbers fails unless each person's Inbox has their number.
func (p people3600) numbers(t *testing.T, a, b, c float64) {
	t.Helper()
	for _, one := range []struct {
		who  keyed2907
		want float64
	}{{p.a, a}, {p.b, b}, {p.c, c}} {
		if entries, total, _ := waiting2907(t, one.who.c); total != one.want || len(entries) != int(one.want) {
			t.Errorf("%s has %v waiting, want %v: %v", one.who.email, total, one.want, entries)
		}
	}
}

// shown checks in a browser that the bar, the tab and Home show the number.
func shown3600(t *testing.T, who keyed2907, count int, extra ...string) {
	t.Helper()
	waitBrowser2907(t, "one number", who.key, append([]string{fmt.Sprintf("WAIT_COUNT=%d", count)}, extra...)...)
}

// queued3600 is the entry with the id among c's administrator requests, or nil.
func queued3600(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/waiting?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading what waits: %d %v", status, out)
	}
	for _, q := range asList(out["queues"]) {
		rows := asList(q["data"])
		if q["name"] != "administrators" {
			continue
		}
		if number2588(q["total"]) < len(rows) || len(rows) == 0 {
			t.Errorf("the group counts %v with %d listed", q["total"], len(rows))
		}
		for _, e := range rows {
			if e["id"] == id {
				return e
			}
		}
	}
	return nil
}

// told3600 is who was told that release 1 of the site waits.
func told3600(t *testing.T, site string) []string {
	t.Helper()
	var out []string
	for to, subjects := range issue2873Subjects(t, "Release 1 of site "+site) {
		for _, subject := range subjects {
			if asksApproval(subject, "Release 1 of site "+site) {
				out = append(out, strings.ToLower(to))
			}
		}
	}
	return out
}

// waitsOn3600 fails unless c reads on the request's page that it waits on the
// one person, or on the administrators for "", and why.
func waitsOn3600(t *testing.T, c *client, id, email, why string) {
	t.Helper()
	page := c.got("/api/v1/portal/approvals/" + url.PathEscape(id) + "/page")
	on := asMap(page["waits_on"])
	people, _ := on["people"].([]any)
	if on["why"] != why || (email == "") != (len(people) == 0) || (email != "" && (len(people) != 1 || !strings.EqualFold(asString(people[0]), email))) {
		t.Errorf("the request waits on %v; want %q, because %s", on, email, why)
	}
	if email == "" && on["queue"] != "administrators" {
		t.Errorf("the request waits on %v; want the administrators", on)
	}
}

// asksToRelease3600 is a site of owner's whose release 1 the person asks to put
// on prod in the portal, and the request that waits.
func asksToRelease3600(t *testing.T, owner, asks keyed2907) (*site2604, string) {
	t.Helper()
	s := newSite2604(t, owner.key, "acc3600-")
	if owner.email != asks.email {
		s.share(t, owner.key, map[string]any{"email": asks.email, "level": "manage"})
	}
	sendsToApprovals2938(t, s.name, "prod")
	s.publish(t, owner.key, "one")
	status, got := s.rest(t, asks.key, http.MethodPost, "/promote", map[string]any{"from": "dev", "to": "prod", "reason": "Acceptance #3600"})
	want2559(t, "asking for the release", status, http.StatusOK, got)
	id := asString(asMap(got["approval"])["id"])
	if got["status"] != "awaiting_approval" || id == "" {
		t.Fatalf("the release does not wait: %v", got)
	}
	return s, id
}

// TestIssue3600_WhatAnAdministratorsAgentAsksWaitsOnThem: A's agent asks to
// release a site that A owns. A has one and is told; B has none, finds the
// request in Approvals as assigned to A, and may approve it.
func TestIssue3600_WhatAnAdministratorsAgentAsksWaitsOnThem(t *testing.T) {
	p := newPeople3600(t)
	s := newSite2604(t, p.a.key, "acc3600-own-")
	s.publish(t, p.a.key, "one")
	res, text, err := p.a.c.callRaw("manage_site", map[string]any{"command": "promote", "site": s.name, "from": "dev", "to": "prod"})
	if err != nil || !res.IsError || !strings.Contains(text, "APPROVAL_REQUIRED") {
		t.Fatalf("the agent's release did not wait for a person: %v %s", err, text)
	}
	id := requestIn2643(t, text)
	p.numbers(t, 1, 0, 0)
	if e := entry2907(t, p.a.c, "approval", id); e == nil || asMap(e["waits_on"])["why"] != "asked" {
		t.Errorf("what waits on A does not say why: %v", e)
	}
	if queued3600(t, p.b.c, id) != nil {
		t.Error("A's request is among B's administrator requests")
	}
	if told := told3600(t, s.name); len(told) != 1 || told[0] != p.a.email {
		t.Errorf("told %v; want A alone, once", told)
	}
	row := named(rows(t, p.b.c.got("/api/v1/portal/approvals/list?q="+url.QueryEscape(s.name)), "items"), "id", id)
	if on, _ := asMap(row["waits_on"])["people"].([]any); len(on) != 1 || asString(on[0]) != p.a.email {
		t.Errorf("B's Approvals does not say it waits on A: %v", row)
	}
	waitsOn3600(t, p.b.c, id, p.a.email, "asked")
	shown3600(t, p.a, 1)
	shown3600(t, p.b, 0, "WAIT_APPROVAL="+id, "WAIT_NOT_MINE=1")
	if status, out := p.b.c.rest(http.MethodPost, "/api/v1/portal/approvals/"+id+"/approve", jsonBody(t, map[string]any{})); status != http.StatusOK {
		t.Errorf("B approves it: %d %v", status, out)
	}
	p.numbers(t, 0, 0, 0)
}

// TestIssue3600_WhatIsAskedOfAnOwnersSiteWaitsOnTheOwner: C asks to release a
// site that A, an administrator, owns. A has one, B none.
func TestIssue3600_WhatIsAskedOfAnOwnersSiteWaitsOnTheOwner(t *testing.T) {
	p := newPeople3600(t)
	s, id := asksToRelease3600(t, p.a, p.c)
	p.numbers(t, 1, 0, 0)
	waitsOn3600(t, p.a.c, id, p.a.email, "owner")
	if told := told3600(t, s.name); len(told) != 1 || told[0] != p.a.email {
		t.Errorf("told %v; want A alone, once", told)
	}
	shown3600(t, p.a, 1)
	shown3600(t, p.b, 0)
}

// TestIssue3600_WhatNobodyIsNamedForIsInAGroup: C, who is no administrator, asks
// to release their own site. Neither administrator's number has it, and both
// find it among the administrator requests, which C does not have.
func TestIssue3600_WhatNobodyIsNamedForIsInAGroup(t *testing.T) {
	p := newPeople3600(t)
	s, id := asksToRelease3600(t, p.c, p.c)
	p.numbers(t, 0, 0, 0)
	for _, admin := range []keyed2907{p.a, p.b} {
		if e := queued3600(t, admin.c, id); e == nil || asMap(e["waits_on"])["why"] != "queue" {
			t.Errorf("%s does not find it among the administrator requests: %v", admin.email, e)
		}
	}
	if queued3600(t, p.c.c, id) != nil {
		t.Error("C, who may not decide it, is shown the administrators' group")
	}
	waitsOn3600(t, p.a.c, id, "", "queue")
	told := strings.Join(told3600(t, s.name), " ")
	if !strings.Contains(told, p.a.email) || !strings.Contains(told, p.b.email) || strings.Contains(told, p.c.email) {
		t.Errorf("told %s; want every administrator and not C", told)
	}
	shown3600(t, p.a, 0, "WAIT_QUEUED="+id)
}

// TestIssue3600_ANamedApproverIsTheOneAsked: a request that names C as its
// approver is in C's number and in no administrator's.
func TestIssue3600_ANamedApproverIsTheOneAsked(t *testing.T) {
	p := newPeople3600(t)
	id := approval2907(t, p.root, p.c.email)
	p.numbers(t, 0, 0, 1)
	if queued3600(t, p.a.c, id) != nil {
		t.Error("a request that names somebody is among the administrator requests")
	}
	if e := entry2907(t, p.c.c, "approval", id); e == nil || asMap(e["waits_on"])["why"] != "named" {
		t.Errorf("what waits on C does not say why: %v", e)
	}
	shown3600(t, p.c, 1)
}

// TestIssue3600_AnAccessRequestWaitsOnTheOwner: a request to open C's asset is
// in C's number and in no administrator's, and not in their group.
func TestIssue3600_AnAccessRequestWaitsOnTheOwner(t *testing.T) {
	p := newPeople3600(t)
	asset, _ := asset2907(t, p.c.c, "3600")
	id := accessRequest2907(t, connectAs(t, devPeerAPIKey), "/api/v1/portal/assets/"+asset)
	p.numbers(t, 0, 0, 1)
	if queued3600(t, p.a.c, id) != nil {
		t.Error("a request to C is among the administrator requests")
	}
	if e := entry2907(t, p.c.c, "access_request", id); e == nil || asMap(e["waits_on"])["why"] != "owner" {
		t.Errorf("what waits on C does not say why: %v", e)
	}
	shown3600(t, p.c, 1)
}

// TestIssue3600_InsightsAreCountedInKnowledgeAlone: with ten insights waiting, no
// number an administrator has names them, on the Inbox, in the bar or on Home;
// Knowledge lists and counts the ten; and the kind an earlier release asks for
// answers an empty list.
func TestIssue3600_InsightsAreCountedInKnowledgeAlone(t *testing.T) {
	p := newPeople3600(t)
	word := nonce("acc3600")
	for i := range 10 {
		capture3022(t, p.c.c, fmt.Sprintf("Acceptance 3600: %s number %d waits for a review.", word, i))
	}
	p.numbers(t, 0, 0, 0)
	if kinds, total, out := asked3655(t, p.a.c, "&kind=insight"); len(kinds) != 0 || total != 0 || strings.Contains(asJSON(out), word) {
		t.Errorf("asked for insights: %v", out)
	}
	list := p.a.c.got(insightsAPI + "/list?of=review&q=" + word)
	if got := rows(t, list, "items"); len(got) != 10 || number2588(list["total"]) != 10 {
		t.Errorf("Knowledge lists %d insights of %v, want 10", len(got), list["total"])
	}
	shown3600(t, p.a, 0, "WAIT_INSIGHTS=1")
}

// TestIssue3600_AWidgetSavedWithInsightsOpens: a Home that the last release
// saved with Insights among the kinds of Waiting for you opens and keeps the
// others; saved with Insights alone it lists every kind; and a page of that
// release that is still open can save.
func TestIssue3600_AWidgetSavedWithInsightsOpens(t *testing.T) {
	p := newPeople3600(t)
	kinds := func() string {
		t.Helper()
		for _, w := range rows(t, p.a.c.got(home3650), "widgets") {
			if w["kind"] == "waiting" {
				return asJSON(asMap(w["settings"])["kinds"])
			}
		}
		t.Fatal("Waiting for you is gone from Home")
		return ""
	}
	widgets := func(saved string) string {
		return `[{"kind":"waiting","column":0,"width":2,"settings":{"kinds":` + saved + `}}]`
	}
	if _, err := devDB(t).Exec(`INSERT INTO home_arrangements (owner, widgets) VALUES ($1, $2)`, p.a.email, widgets(`["insight","mention"]`)); err != nil {
		t.Fatalf("a Home as the last release saved it: %v", err)
	}
	t.Cleanup(func() { _, _ = devDB(t).Exec(`DELETE FROM home_arrangements WHERE owner = $1`, p.a.email) })
	if got := kinds(); got != `["mention"]` {
		t.Errorf("the kinds left are %s; want the mentions", got)
	}
	shown3600(t, p.a, 0)
	if _, err := devDB(t).Exec(`UPDATE home_arrangements SET widgets = $2 WHERE owner = $1`, p.a.email, widgets(`["insight"]`)); err != nil {
		t.Fatal(err)
	}
	if got := kinds(); got != "null" {
		t.Errorf("a widget that listed insights alone has the kinds %s; want its default, every kind", got)
	}
	status, out := p.a.c.rest(http.MethodPut, home3650, jsonBody(t, map[string]any{
		"version": p.a.c.got(home3650)["version"],
		"widgets": []any{map[string]any{"kind": "waiting", "column": 0, "width": 2, "settings": map[string]any{"kinds": []any{"insight", "approval"}}}},
	}))
	if status != http.StatusOK || kinds() != `["approval"]` {
		t.Errorf("an open page of the last release saves: %d %v", status, out)
	}
}
