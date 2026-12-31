//go:build integration

package acceptance

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Acceptance for #3740: what happens in a project starts an automation. A Lead
// adds a handler of kind project to a script they own; the run reads what
// happened as run.project_event, with the rights of the script's author.
//
// Wire forms: handler_set's project is a project's id and the word all, its events
// an array of strings, sub_projects a boolean, and only_when an array of objects
// of what and is, an empty array and left out; handler, name and environment are
// strings. The portal's routes take a JSON object with the same fields, project
// an empty string there for every one, and PUT with only_when alone.
// work_archive's refs is an array of strings, work_update's ref and state are
// strings and attributes an object, and log_add's entries an array of objects.

// starts3740 is a project whose Lead has an automation it starts.
type starts3740 struct {
	*work3259
	t *testing.T
}

func newStarts3740(t *testing.T, name string) *starts3740 {
	t.Helper()
	return &starts3740{work3259: newWork3711(t, name), t: t}
}

// tell3740 answers what the run was told.
const tell3740 = "    platform.result(run.project_event)\n"

// script saves an automation of c's whose main() is body.
func (s *starts3740) script(c *client, body string) string {
	s.t.Helper()
	name := handlerNonce("acc-3740")
	s.t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	c.seedPreGate(s.t, map[string]any{"command": "create", "name": name, "source": "def main():\n    \"\"\"Runs for what happens in a project.\"\"\"\n" + body})
	return name
}

// on adds the handler that runs c's automation name for events of the project.
func (s *starts3740) on(c *client, name string, events []string, more map[string]any) string {
	s.t.Helper()
	args := map[string]any{"project": s.id, "events": events}
	maps.Copy(args, more)
	h := c.handlerSet(name, "project", args)
	s.t.Cleanup(func() { c.handlerOff(h["handler"]) })
	return asString(h["handler"])
}

func when3740(what, is string) map[string]any {
	return map[string]any{"only_when": []any{map[string]any{"what": what, "is": is}}}
}

// state changes the state of an item as c's agent.
func (s *starts3740) state(c *client, ref, state string) {
	s.t.Helper()
	args := map[string]any{"project": s.id, "ref": ref, "state": state}
	switch state {
	case "blocked":
		args["blocked_reason"] = "Waits for a delivery"
	case "closed":
		args["outcome"] = "done"
	}
	tool3712(c, "work_update", args)
}

// ran waits until the automation has want runs that ended, and answers them, the
// first one first.
func (s *starts3740) ran(c *client, name string, want int) []map[string]any {
	s.t.Helper()
	var runs []map[string]any
	waitFor(s.t, fmt.Sprintf("%d runs of %s", want, name), func() (bool, string) {
		runs = listOf(c.call("manage_script", map[string]any{"command": "runs", "name": name}), "runs")
		over := slices.IndexFunc(runs, func(r map[string]any) bool { return r["status"] == "pending" || r["status"] == "running" }) < 0
		return over && len(runs) >= want, asJSON(runs)
	})
	if len(runs) != want {
		s.t.Fatalf("%s ran %d times, want %d: %v", name, len(runs), want, runs)
	}
	slices.Reverse(runs)
	return runs
}

// settled waits until nothing that happened in the project waits for a run, and
// no run it started is going on.
func (s *starts3740) settled() {
	s.t.Helper()
	waitFor(s.t, "what happened is dealt with", func() (bool, string) {
		var waits, runs int
		err := devDB(s.t).QueryRowContext(s.t.Context(), `SELECT (SELECT COUNT(*) FROM project_handler_events WHERE project_id = $1),
			(SELECT COUNT(*) FROM script_project_runs p JOIN script_runs r ON r.id = p.run_id WHERE p.project_id = $1 AND r.status IN ('pending', 'running'))`, s.id).Scan(&waits, &runs)
		return err == nil && waits+runs == 0, fmt.Sprintf("%d wait, %d run, %v", waits, runs, err)
	})
}

// told is what a run answered: the changes it was told of.
func (s *starts3740) told(c *client, run map[string]any) []map[string]any {
	s.t.Helper()
	got := c.call("manage_script", map[string]any{"command": "get_run", "run_id": run["run_id"]})
	return asList(asMap(got["result"])["changes"])
}

// starts is a handler as the project's Details show it to c.
func (s *starts3740) starts(c *client, handler string) map[string]any {
	s.t.Helper()
	for _, h := range asList(portal3712(s.t, c, "/projects/"+s.id+"/handlers")["handlers"]) {
		if h["handler"] == handler {
			return h
		}
	}
	s.t.Fatalf("the project's Details do not list handler %s", handler)
	return nil
}

// TestIssue3740_AnItemThatBecomesBlockedStartsOneRun covers criterion 1: one run
// for each item that becomes Blocked, changed through one replica and through the
// other, by an agent and in the portal, with the value before and after and who did
// it. Another state, a change that is refused and a project the handler is not of
// start none.
func TestIssue3740_AnItemThatBecomesBlockedStartsOneRun(t *testing.T) {
	s := newStarts3740(t, "Tills")
	name := s.script(s.lead, tell3740)
	handler := s.on(s.lead, name, []string{"state"}, when3740("State", "Blocked"))
	reps := replicas(t)
	for i, r := range reps[:2] {
		it := s.item(t, map[string]any{"title": fmt.Sprintf("Order till %d", i), "state": "todo"})
		id, ref := asString(it["id"]), asString(it["reference"])
		peer := connectAt(t, r.base, keyPeer2892)
		if i == 0 {
			s.state(peer, ref, "blocked")
		} else {
			patch := map[string]any{"state": "blocked", "blocked_reason": "Waits for a delivery"}
			ask3711(t, peer, http.StatusOK, http.MethodPatch, "/projects/"+s.id+"/work/"+ref, patch)
		}
		runs := s.ran(s.lead, name, i+1)
		changes := s.told(s.lead, runs[i])
		if len(changes) != 1 {
			t.Fatalf("the run is told of %d changes: %v", len(changes), changes)
		}
		is2439(t, "the change", changes[0], map[string]any{"event": "state", "action": "changed", "before": "todo", "after": "blocked", "left_out": []any{}})
		is2439(t, "the item", asMap(changes[0]["item"]), map[string]any{"kind": "work_item", "id": id, "reference": ref, "state": "blocked"})
		is2439(t, "who did it", asMap(changes[0]["by"]), map[string]any{"email": emailPeer2892, "assistant": i == 0})
	}

	it := s.item(t, map[string]any{"title": "Order the printer"})
	ref := asString(it["reference"])
	s.refusal(t, s.peer, "work_update", map[string]any{"ref": ref, "state": "blocked", "blocked_reason": "x", "title": strings.Repeat("x", 5000)})
	s.refusal(t, s.outside, "work_update", map[string]any{"ref": ref, "state": "blocked", "blocked_reason": "x"})
	s.state(s.peer, ref, "todo")
	other := newWork3711(t, "Elsewhere")
	other.do(t, "work_update", map[string]any{"ref": other.item(t, map[string]any{"title": "Not here"})["reference"], "state": "blocked", "blocked_reason": "x"})
	time.Sleep(6 * time.Second) // past what a call has to end and be looked at
	s.settled()
	s.ran(s.lead, name, len(reps[:2]))

	shown := s.starts(s.peer, handler)
	is2439(t, "the project's Details", shown, map[string]any{"enabled": true, "events": []any{"state"}, "runs": 2})
	is2439(t, "the last run on them", asMap(shown["last"]), map[string]any{"status": "succeeded"})
	is2439(t, "whose it is", asMap(shown["owner"]), map[string]any{"email": devOwnerEmail})
	if status, _ := s.outside.rest(http.MethodGet, "/api/v1/portal/projects/"+s.id+"/handlers", nil); status != http.StatusNotFound {
		t.Errorf("somebody outside the project reads what it starts: HTTP %d", status)
	}
}

// TestIssue3740_OneCallIsOneRun: 50 entries added together are one run told of
// each, and items archived together are one.
func TestIssue3740_OneCallIsOneRun(t *testing.T) {
	admin := connect(t)
	log := log3712(t, admin, spec3712{label: "Site visits", fields: []any{field3712("Hours", "duration")}})
	key := asString(log["key"])
	s := newStarts3740(t, "Rounds")
	it := s.item(t, map[string]any{"title": "Visit the shops"})
	name := s.script(s.lead, tell3740)
	s.on(s.lead, name, []string{"entry", "archived"}, nil)
	entries := make([]any, 50)
	for i := range entries {
		entries[i] = map[string]any{"log": key, "ref": it["reference"], "values": map[string]any{at3712(log, "fields", 0, "key").(string): "1h"}, "note": fmt.Sprintf("Shop %d", i)}
	}
	tool3712(s.peer, "log_add", map[string]any{"project": s.id, "entries": entries, "again": true})
	changes := s.told(s.lead, s.ran(s.lead, name, 1)[0])
	if len(changes) != len(entries) {
		t.Fatalf("the run is told of %d entries, want %d", len(changes), len(entries))
	}
	is2439(t, "an entry", changes[0], map[string]any{"event": "entry", "action": "added", "before": nil})
	is2439(t, "its logbook", asMap(asMap(changes[0]["entry"])["logbook"]), map[string]any{"key": key})
	is2439(t, "what it says", asMap(changes[0]["after"]), map[string]any{"note": "Shop 0", "person": emailPeer2892})

	refs := []any{}
	for i := range 3 {
		refs = append(refs, map[string]any{"ref": s.item(t, map[string]any{"title": fmt.Sprintf("Old item %d", i)})["reference"]})
	}
	s.do(t, "work_archive", map[string]any{"work_items": refs})
	if changes = s.told(s.lead, s.ran(s.lead, name, 2)[1]); len(changes) != len(refs) || changes[0]["event"] != "archived" {
		t.Errorf("%d items archived together are told as %v", len(refs), changes)
	}
}

// TestIssue3740_WhatAnAutomationChangesDoesNotStartIt covers criteria 2 and 3: an
// automation that closes the item it was told about runs once, and two that change
// each other's items stop after five steps, which the project's Details say.
func TestIssue3740_WhatAnAutomationChangesDoesNotStartIt(t *testing.T) {
	s := newStarts3740(t, "Returns")
	change := func(state, more string) string {
		return fmt.Sprintf("    ref = run.project_event[\"changes\"][0][\"item\"][\"reference\"]\n"+
			"    platform.call(\"manage_project\", {\"command\": \"work_update\", \"project\": %q, \"ref\": ref, \"state\": %q%s})\n", s.id, state, more)
	}
	closer := s.script(s.lead, change("closed", `, "outcome": "done"`))
	h := s.on(s.lead, closer, []string{"state"}, nil)
	ref := asString(s.item(t, map[string]any{"title": "Send the label"})["reference"])
	s.state(s.peer, ref, "todo")
	s.ran(s.lead, closer, 1)
	time.Sleep(6 * time.Second)
	s.settled()
	s.ran(s.lead, closer, 1)
	if got := s.get(t, s.lead, ref)["state"]; got != "closed" {
		t.Errorf("the item is %v: the automation did not close it", got)
	}
	s.lead.handlerOff(h)

	block, open := s.script(s.lead, change("blocked", `, "blocked_reason": "again"`)), s.script(s.lead, change("todo", ""))
	first := s.on(s.lead, block, []string{"state"}, when3740("State", "To Do"))
	second := s.on(s.lead, open, []string{"state"}, when3740("State", "Blocked"))
	s.state(s.peer, asString(s.item(t, map[string]any{"title": "Back and forth"})["reference"]), "blocked")
	said := ""
	waitFor(t, "the chain ends", func() (bool, string) {
		said = asString(at3712(s.starts(s.peer, first), "not_run", "reason")) + asString(at3712(s.starts(s.peer, second), "not_run", "reason"))
		return said != "", said
	})
	if !strings.Contains(said, "a chain of automations stopped after 5 steps") {
		t.Errorf("the project's Details say %q", said)
	}
	s.settled()
	total := 0
	for _, name := range []string{block, open} {
		total += len(listOf(s.lead.call("manage_script", map[string]any{"command": "runs", "name": name}), "runs"))
	}
	if total != 5 {
		t.Errorf("the two ran %d times, want 5", total)
	}
}

// TestIssue3740_APlatformThatStopsStartsTheRunWhenItIsBack covers criterion 4:
// every replica is killed right after an item becomes Blocked, before its run is
// there, and the run is started once they are back, once.
func TestIssue3740_APlatformThatStopsStartsTheRunWhenItIsBack(t *testing.T) {
	s := newStarts3740(t, "Power cut")
	name := s.script(s.lead, tell3740)
	s.on(s.lead, name, []string{"state"}, when3740("State", "Blocked"))
	ref := asString(s.item(t, map[string]any{"title": "Fit the lights"})["reference"])
	reps := replicas(t)
	bases, pids := make([]string, len(reps)), make([]int, len(reps))
	for i, r := range reps {
		bases[i], pids[i] = r.base, issue1902ProcessOn(t, r.base)
	}
	s.state(s.peer, ref, "blocked")
	for _, pid := range pids {
		issue1902Signal(t, pid, syscall.SIGKILL)
	}
	var waits, runs int
	err := devDB(t).QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM project_handler_events WHERE project_id = $1), (SELECT COUNT(*) FROM script_project_runs WHERE project_id = $1)`, s.id).Scan(&waits, &runs)
	restartReplicas2058(t, bases...)
	if err != nil || waits != 1 || runs != 0 {
		t.Fatalf("stopped with %d changes waiting and %d runs, want 1 and 0: %v", waits, runs, err)
	}
	owner := connectAs(t, keyOwner2892)
	if changes := s.told(owner, s.ran(owner, name, 1)[0]); len(changes) != 1 || changes[0]["after"] != "blocked" {
		t.Errorf("the run is told of %v", changes)
	}
}

// TestIssue3740_ALeadWhoIsNoLongerOne covers criterion 5: the handler of somebody
// who no longer leads this project starts nothing, is turned off, and says why on the
// project's Details and on the automation. Turning it on again takes a Lead.
func TestIssue3740_ALeadWhoIsNoLongerOne(t *testing.T) {
	s := newStarts3740(t, "Handover")
	s.member(t, emailPeer2892, "lead")
	name := s.script(s.peer, tell3740)
	handler := s.on(s.peer, name, []string{"state"}, nil)
	ref := asString(s.item(t, map[string]any{"title": "Hand over"})["reference"])
	s.state(s.lead, ref, "todo")
	s.ran(s.peer, name, 1)

	s.member(t, emailPeer2892, "member")
	s.state(s.lead, ref, "blocked")
	waitFor(t, "the handler is stopped", func() (bool, string) {
		h := s.starts(s.lead, handler)
		return h["enabled"] == false, asJSON(h)
	})
	s.settled()
	s.ran(s.peer, name, 1)
	onIt := s.peer.call("manage_script", map[string]any{"command": "handler_get", "handler": handler})
	for where, h := range map[string]map[string]any{"the project's Details": s.starts(s.lead, handler), "the automation": onIt} {
		if said := asString(h["stopped"]); !strings.Contains(said, "no longer leads this project") {
			t.Errorf("%s say %q", where, said)
		}
	}
	res, text, err := s.peer.callRaw("manage_script", map[string]any{"command": "handler_enable", "handler": handler})
	if err != nil || !res.IsError || !strings.Contains(text, "only a Lead of the project or an administrator") {
		t.Errorf("a Member turns it on again: %v %s", err, text)
	}
	s.member(t, emailPeer2892, "lead")
	s.peer.call("manage_script", map[string]any{"command": "handler_enable", "handler": handler})
	s.state(s.lead, ref, "todo")
	s.ran(s.peer, name, 2)
	if h := s.starts(s.lead, handler); h["enabled"] != true || h["stopped"] != nil {
		t.Errorf("turned on again by a Lead it reads %v", h)
	}
}

// TestIssue3740_AChangeWaitsForNoAutomation covers criterion 6: items in a project
// whose automation fails each time, and in one whose automation is slow, are saved
// as fast as in one without, and the Details show the failure.
func TestIssue3740_AChangeWaitsForNoAutomation(t *testing.T) {
	without, with := newStarts3740(t, "Without"), newStarts3740(t, "With")
	failing := with.script(with.lead, "    fail(\"the other system is down\")\n")
	handler := with.on(with.lead, failing, []string{"state"}, nil)
	with.on(with.lead, with.script(with.lead, "    n = 0\n    for i in range(3000000):\n        n += i\n    platform.result(n)\n"), []string{"state"}, nil)
	took := map[*starts3740][]time.Duration{}
	refs := map[*starts3740]string{}
	for _, s := range []*starts3740{without, with} {
		refs[s] = asString(s.item(t, map[string]any{"title": "Change it"})["reference"])
	}
	for i := range 12 {
		for _, s := range []*starts3740{without, with} {
			state := map[string]any{"state": []string{"todo", "backlog"}[i%2]}
			from := time.Now()
			ask3711(t, s.lead, http.StatusOK, http.MethodPatch, "/projects/"+s.id+"/work/"+refs[s], state)
			took[s] = append(took[s], time.Since(from))
		}
	}
	middle := func(s *starts3740) time.Duration { return slices.Sorted(slices.Values(took[s]))[len(took[s])/2] }
	if a, b := middle(without), middle(with); b > 2*a+100*time.Millisecond {
		t.Errorf("a change takes %s with a failing automation and %s without", b, a)
	}
	waitFor(t, "the Details show the failure", func() (bool, string) {
		last := asMap(with.starts(with.lead, handler)["last"])
		return last["status"] == "failed" && strings.Contains(asString(last["error"]), "the other system is down"), asJSON(last)
	})
}

// TestIssue3740_WhoMayHaveOne: a Member and somebody outside add none, in the same
// words as for a project that is not there; a Lead adds none for every project; an
// administrator does, and to a Lead's automation. The portal's routes take and
// refuse what the tool does.
func TestIssue3740_WhoMayHaveOne(t *testing.T) {
	s := newStarts3740(t, "Rules")
	name := s.script(s.peer, tell3740)
	missing := ""
	for _, project := range []string{"prj_not_there", s.id} {
		h, text := s.peer.handlerSetRaw(name, "project", map[string]any{"project": project, "events": []string{"state"}})
		if h != nil || !strings.Contains(text, "only a Lead of the project or an administrator") {
			t.Errorf("a Member adds one for %s: %v %s", project, h, text)
		}
		// The first refusal of a session is followed by where to report a gap.
		text, _, _ = strings.Cut(text, " If the platform cannot do what you need")
		if missing != "" && text != missing {
			t.Errorf("a project that is not there says %q, one they do not lead %q", missing, text)
		}
		missing = text
	}
	mine := s.script(s.lead, tell3740)
	for want, args := range map[string]map[string]any{
		"only an administrator can run an automation for every project": {"project": "all", "events": []string{"state"}},
		"say what runs it":             {"project": s.id},
		"opened does not equal any of": {"project": s.id, "events": []string{"opened"}},
		"Title does not equal any of: [State Assignee Epic Logbook Priority]": {"project": s.id, "events": []string{"state"}, "only_when": []any{map[string]any{"what": "Title", "is": "x"}}},
		"project says where": {"events": []string{"state"}},
	} {
		if h, text := s.lead.handlerSetRaw(mine, "project", args); h != nil || !strings.Contains(text, want) {
			t.Errorf("handler_set %v: %v %s, want %q", args, h, text, want)
		}
	}

	id := asString(s.lead.call("manage_script", map[string]any{"command": "get", "name": mine})["id"])
	body := map[string]any{"kind": "project", "project": s.id, "sub_projects": true, "events": []string{"state", "late"}, "only_when": []any{map[string]any{"what": "priority", "is": "High"}}}
	made := ask3711(t, s.lead, http.StatusCreated, http.MethodPost, "/scripts/"+id+"/handlers", body)
	handler := asString(made["handler"])
	is2439(t, "a handler added in the portal", made, map[string]any{
		"kind": "project", "project": s.id, "sub_projects": true, "events": []any{"state", "late"}, "only_when": []any{map[string]any{"what": "Priority", "is": "High"}}, "enabled": true,
	})
	changed := ask3711(t, s.lead, http.StatusOK, http.MethodPut, "/handlers/"+handler, map[string]any{"only_when": []any{}})
	is2439(t, "changed in the portal", changed, map[string]any{"events": []any{"state", "late"}, "only_when": []any{}})
	if status, _ := s.peer.rest(http.MethodPut, "/api/v1/portal/handlers/"+handler, jsonBody(t, map[string]any{"events": []string{"due"}})); status < 400 {
		t.Errorf("a Member changes the Lead's handler: HTTP %d", status)
	}
	every := s.admin.handlerSet(mine, "project", map[string]any{"owner_email": devOwnerEmail, "project": "all", "events": []string{"linked"}, "enabled": false})
	is2439(t, "for every project", every, map[string]any{"project": "", "enabled": false})
	if h := s.starts(s.peer, asString(every["handler"])); h["enabled"] != false {
		t.Errorf("the project's Details show the one for every project as %v", h)
	}
	for _, h := range []string{handler, asString(every["handler"])} {
		s.lead.call("manage_script", map[string]any{"command": "handler_delete", "handler": h})
	}
	if left := asList(portal3712(t, s.lead, "/projects/"+s.id+"/handlers")["handlers"]); slices.ContainsFunc(left, func(h map[string]any) bool { return h["handler"] == handler }) {
		t.Errorf("a deleted handler is still listed: %v", left)
	}
}

// TestIssue3740_TheRunHasItsAuthorsAccess: an administrator runs a Member's and an
// outsider's automations for a project. The Member's is told that an attribute for
// Leads changed and neither which nor to what; the outsider's is started by nothing,
// and the handler says that.
func TestIssue3740_TheRunHasItsAuthorsAccess(t *testing.T) {
	admin := connect(t)
	group := group3711(t, admin, "Terms", kinds3711{kinds: []string{"work_item"}, all: true},
		map[string]any{"label": "Rate", "type": "text", "visibility": "managers"}, map[string]any{"label": "Place", "type": "text"})
	s := newStarts3740(t, "Terms")
	name, theirs := s.script(s.peer, tell3740), s.script(s.outside, tell3740)
	s.on(admin, name, []string{"attribute"}, map[string]any{"owner_email": emailPeer2892})
	outside := s.on(admin, theirs, []string{"attribute"}, map[string]any{"owner_email": outsider3740(t, s.outside, theirs)})
	ref := asString(s.item(t, map[string]any{"title": "Agree the terms"})["reference"])
	secret := nonce("ninety an hour ")
	s.do(t, "work_update", map[string]any{"ref": ref, "attributes": map[string]any{group: map[string]any{"rate": secret, "place": "Depot"}}})
	changes := s.told(s.peer, s.ran(s.peer, name, 1)[0])
	if len(changes) != 2 {
		t.Fatalf("the Member's automation is told of %v", changes)
	}
	if text := asJSON(changes); strings.Contains(text, secret) || strings.Contains(text, "Rate") {
		t.Errorf("what is for Leads reached a Member's automation: %s", text)
	}
	var out, place int
	for _, c := range changes {
		if asJSON(c["left_out"]) == `["attribute"]` && c["after"] == nil {
			out++
		}
		if c["after"] == "Depot" {
			place++
		}
	}
	if out != 1 || place != 1 {
		t.Errorf("one is to be named as left out and one to be there: %v", changes)
	}
	waitFor(t, "the outsider's handler says why", func() (bool, string) {
		said := asString(at3712(s.starts(admin, outside), "not_run", "reason"))
		return strings.Contains(said, "does not open the project"), said
	})
	s.ran(s.outside, theirs, 0)
}

// outsider3740 is the address the outsider's automation is of.
func outsider3740(t *testing.T, c *client, name string) string {
	t.Helper()
	owner := asString(c.call("manage_script", map[string]any{"command": "get", "name": name})["owner_email"])
	if owner == "" {
		t.Fatalf("%s has no owner", name)
	}
	return owner
}
