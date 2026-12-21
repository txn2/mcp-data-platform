//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2438: a policy plans a whole run. The run reads as any run
// does and its writes are recorded; under every policy's limit they are sent
// in the same run, and over one the run waits on a single request, whose
// approval sends exactly what was recorded, or runs the script again up to
// what was approved.
//
// The upstream is a mailing service the test starts: the criteria are about
// which writes reach it, with which bytes, and when.
//
// Wire forms: handler_set's plan is sent as true and false and plan_margin as
// a number; manage_approval's call as a number and its decision as approve,
// deny and withdraw; run_script's wait_seconds as a number.

const spec2438 = `
openapi: 3.0.3
info: {title: Mailing, version: "1"}
paths:
  /contacts:
    get:
      operationId: listContacts
      summary: Everyone who asked for mail
      responses: {"200": {description: ok}}
  /lists:
    post:
      operationId: createList
      summary: Make a list
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
  /lists/{id}/members:
    post:
      operationId: addMembers
      summary: Add people to a list
      parameters: [{name: id, in: path, required: true, schema: {type: string}}]
      requestBody: {content: {application/json: {schema: {type: object}}}}
      responses: {"200": {description: ok}}
  /files/{name}:
    put:
      operationId: putFile
      summary: Attach a file
      parameters: [{name: name, in: path, required: true, schema: {type: string}}]
      requestBody: {content: {application/octet-stream: {schema: {type: string, format: binary}}}}
      responses: {"200": {description: ok}}
`

const (
	itemPolicy2438 = `def decide(call):
    """Holds a caller past 1,000 items in an hour."""
    used = platform.count(call["user"], "1h", call["items"])
    if used > 1000:
        return platform.require_approval(["administrators"], "%d items in an hour; the limit is 1,000." % used)
    return platform.allow()
`

	// head2438 is what both scripts share: the read, and one bulk call.
	head2438 = `CONN, WHY = %q, "Acceptance #2438: a contact list sent to a mailing service."

def contacts():
    """Everyone who asked for mail."""
    asked = platform.call("api_invoke_endpoint", {"connection": CONN, "operation_id": "listContacts", "purpose": WHY})
    return asked["body"]["contacts"]

def add(list_id, group):
    """Adds one group of people to a list."""
    platform.call("api_invoke_endpoint", {
        "connection": CONN, "operation_id": "addMembers", "path_params": {"id": list_id},
        "headers": {"X-Account-Key": "%s"}, "body": {"members": group, "z": 1, "a": "<b> & \u2028"}, "purpose": WHY,
    })

`
	batches2438 = head2438 + `def main():
    """Sends the contact list, 500 people to a call."""
    people = contacts()
    for i in range(0, len(people), 500):
        add("spring", people[i:i + 500])
    platform.result(len(people))
`
	answers2438 = `NEEDS_ANSWERS = True
` + head2438 + `def main():
    """Makes a list and sends the contacts to the one it made."""
    made = platform.call("api_invoke_endpoint", {
        "connection": CONN, "operation_id": "createList", "body": {"name": "spring"}, "purpose": WHY,
    })
    people = contacts()
    for i in range(0, len(people), 500):
        add((made["body"] or {}).get("id", "unmade"), people[i:i + 500])
    platform.result(len(people))
`
)

// write2438 is one write as the upstream got it.
type write2438 struct{ call, body, key string }

// mailing2438 is the upstream, a connection to it, and the search of every
// record for the words planted in its contacts.
type mailing2438 struct {
	*letters3183
	owner  *client
	conn   string
	people int
	who    string
	writes []write2438
	// refuse, when set, answers the n-th write to a list (from 1) with 422.
	refuse int
}

func (s *mailing2438) answer(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		people := make([]string, 0, s.people)
		for i := range s.people {
			people = append(people, fmt.Sprintf("%s%04d@example.com", s.who, i))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"contacts": people})
		return
	}
	s.writes = append(s.writes, write2438{r.Method + " " + r.URL.Path, string(body), r.Header.Get("X-Account-Key")})
	if s.refuse > 0 && len(s.writes) == s.refuse {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, `{"error": {"message": "one address is not valid"}}`)
		return
	}
	_, _ = io.WriteString(w, `{"id": "list-7"}`)
}

// has makes the contact list people long, each address beginning with who.
func (s *mailing2438) has(people int, who string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.people, s.who = people, who
}

// got is every write the upstream received since it was last asked to forget.
func (s *mailing2438) got() []write2438 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.writes)
}

func (s *mailing2438) forget() []write2438 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.writes
	s.writes = nil
	return out
}

// members are the people a write added, in order.
func (s *mailing2438) members(writes []write2438) []string {
	s.t.Helper()
	var out []string
	for _, w := range writes {
		var body struct{ Members []string }
		if err := json.Unmarshal([]byte(w.body), &body); err != nil {
			s.t.Fatalf("the upstream was sent %.200s: %v", w.body, err)
		}
		out = append(out, body.Members...)
	}
	return out
}

func newMailing2438(t *testing.T) *mailing2438 {
	t.Helper()
	s := &mailing2438{owner: connectAs(t, devOwnerAPIKey), letters3183: &letters3183{
		t: t, admin: connect(t), since: time.Now().Add(-time.Second), marks: map[string]int64{}, words: map[string]string{},
	}}
	for _, f := range sinks3183() {
		if info, err := os.Stat(f); err == nil {
			s.marks[f] = info.Size()
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(s.answer))
	t.Cleanup(srv.Close)
	s.conn = handlerNonce("acc-2438")
	route := "/api/v1/admin/api-catalogs"
	if status := s.admin.restJSON(http.MethodPost, route, map[string]any{"id": s.conn, "name": s.conn, "display_name": "Acceptance 2438", "description": "Mailing."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { s.admin.rest(http.MethodDelete, route+"/"+s.conn, http.NoBody) })
	if status := s.admin.restJSON(http.MethodPut, route+"/"+s.conn+"/specs/mailing", map[string]any{"source_kind": "inline", "content": spec2438}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(s.conn, s.conn)
	cfg["base_url"] = srv.URL
	if status := s.admin.restJSON(http.MethodPut, connection3183(s.conn), map[string]any{"config": cfg, "description": "Acceptance #2438"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { s.admin.rest(http.MethodDelete, connection3183(s.conn), http.NoBody) })
	return s
}

// script saves source as the owner's automation, drafted while no policy
// applies to it, and returns its name and what its draft sent.
func (s *mailing2438) script(source string) (string, []write2438) {
	s.t.Helper()
	name := handlerNonce("acc-2438-send")
	s.owner.saveScript(map[string]any{"command": "create", "name": name, "source": source}, nil)
	s.t.Cleanup(func() { _, _, _ = s.owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name, s.forget()
}

// policy binds the item policy to the connection's bulk calls, and returns the
// policy's script and its handler.
func (s *mailing2438) policy(settings map[string]any) (name, handler string) {
	s.t.Helper()
	name = handlerNonce("acc-2438-items")
	saveHandlerScript(s.t, s.admin, name, itemPolicy2438, "decide", sampleCall, strings.Replace(sampleCall, `"items": 2`, `"items": 1500`, 1))
	s.t.Cleanup(func() { _, _, _ = s.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	bound := map[string]any{"connection": s.conn, "operations": []string{"addMembers"}, "items_path": "members", "plan": true}
	for k, v := range settings {
		bound[k] = v
	}
	return name, idOf(bindHandler(s.t, s.admin, name, "", "policy", bound))
}

// run starts the automation name and waits for it to stop in status want.
func (s *mailing2438) run(name, want string) map[string]any {
	s.t.Helper()
	run := s.owner.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if run["status"] != want {
		s.t.Fatalf("the run is %v, want %s: %v", run["status"], want, run)
	}
	return run
}

// held fails unless the run's Flow tab, its session and the audit log each count
// its planned writes, and none as a call that failed or as one that succeeded.
func (s *mailing2438) held(name string, id any, planned int) {
	s.t.Helper()
	flow := runFlow1907(s.t, s.owner, asString(s.owner.call("manage_script", map[string]any{"command": "get", "name": name})["id"]), asString(id))
	drawn, failed := 0.0, 0.0
	for _, node := range asMap(flow["nodes"]) {
		n, _ := asMap(node)["planned_calls"].(float64)
		f, _ := asMap(node)["failed_calls"].(float64)
		drawn, failed = drawn+n, failed+f
	}
	if int(drawn) != planned || failed != 0 {
		s.t.Errorf("the flow draws %v planned calls and %v failed, want %d and none", drawn, failed, planned)
	}
	status, session := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/admin/sessions/%v", id), nil)
	if status != http.StatusOK || strings.Count(asJSON(session), `"held":true`) != planned || !strings.Contains(asJSON(session), `"failure_count":0`) {
		s.t.Errorf("the run's session: HTTP %d %v; want %d held calls and no failure", status, session, planned)
	}
	for _, success := range []string{"true", "false"} {
		if _, list := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/admin/audit/events?session_id=%v&success=%s", id, success), nil); strings.Contains(asJSON(list), "addMembers") {
			s.t.Errorf("the audit log lists a planned call under success=%s: %v", success, list)
		}
	}
	if _, all := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/admin/audit/events?session_id=%v", id), nil); strings.Count(asJSON(all), `"error_category":"planned"`) != planned {
		s.t.Errorf("the audit log of the run: %v; want %d planned calls", all, planned)
	}
}

func (s *mailing2438) getRun(id any) map[string]any {
	s.t.Helper()
	return s.owner.call("manage_script", map[string]any{"command": "get_run", "run_id": id})
}

func (s *mailing2438) request(id any) map[string]any {
	s.t.Helper()
	return s.admin.call("manage_approval", map[string]any{"command": "get", "id": id})
}

// decide decides a request as c, and fails unless it is taken.
func (s *mailing2438) decide(c *client, id any, decision string) {
	s.t.Helper()
	c.call("manage_approval", map[string]any{"command": "decide", "id": id, "decision": decision, "comment": "Acceptance #2438."})
}

// approved approves a request and waits for the run it starts to end,
// returning what the request says came of it and that run.
func (s *mailing2438) approved(id any) (result, run map[string]any) {
	s.t.Helper()
	s.decide(s.admin, id, "approve")
	waitFor(s.t, "the end of the approved plan's run", func() (bool, string) {
		seen := s.request(id)
		result = asMap(asMap(seen["plan"])["result"])
		return result != nil, asString(seen["status"])
	})
	return result, s.getRun(result["run_id"])
}

// requests is every plan request the owner's scripts filed on this connection.
func (s *mailing2438) requests() []map[string]any {
	s.t.Helper()
	return slices.DeleteFunc(listOf(s.admin.call("manage_approval", map[string]any{"command": "list", "kind": "plan"}), "requests"),
		func(r map[string]any) bool { return !strings.Contains(asJSON(r), s.conn) })
}

// counted fails unless a plan's counts are what is wanted of it.
func (s *mailing2438) counted(what string, plan any, want map[string]int) {
	s.t.Helper()
	got := asMap(plan)
	for field, n := range want {
		if v, _ := got[field].(float64); int(v) != n {
			s.t.Errorf("%s: %s is %v, want %d (%v)", what, field, got[field], n, got)
		}
	}
}

// kept is whether anything a run would send is still stored for a request.
func (s *mailing2438) kept(id any) bool {
	s.t.Helper()
	var n int
	if err := devDB(s.t).QueryRowContext(s.t.Context(), `SELECT count(*) FROM script_plans WHERE request_id = $1 AND effects IS NOT NULL`, id).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n > 0
}

// TestIssue2438_ApprovingSendsExactlyWhatWasPlanned: 2,500 people against a
// limit of 1,000 items leaves the run waiting with nothing sent and one
// request for 5 calls and 2,500 items. Approving it sends the recorded calls,
// byte for byte what the same script sends when nothing plans it, though the
// list has changed since; and nothing of them is kept afterwards.
func TestIssue2438_ApprovingSendsExactlyWhatWasPlanned(t *testing.T) {
	s := newMailing2438(t)
	s.has(2500, "ann")
	name, control := s.script(fmt.Sprintf(batches2438, s.conn, "none"))
	if len(control) < 5 {
		t.Fatalf("the draft sent %d calls, want 5", len(control))
	}
	control = control[len(control)-5:]
	s.policy(nil)
	run := s.run(name, "waiting")
	if got := s.got(); len(got) != 0 {
		t.Fatalf("%d writes reached the upstream before approval", len(got))
	}
	id := run["request_id"]
	s.counted("the waiting run", run["plan"], map[string]int{"calls": 5, "items": 2500, "sent": 0})
	seen := s.request(id)
	s.counted("the request", seen["plan"], map[string]int{"calls": 5, "items": 2500})
	s.held(name, run["run_id"], 5)
	if seen["status"] != "pending" || asMap(seen["plan"])["mode"] != "exact" || seen["requester_email"] != devOwnerEmail {
		t.Errorf("the request reads %v", seen)
	}
	if groups := listOf(asMap(seen["plan"]), "groups"); len(groups) != 1 || groups[0]["operation"] != "addMembers" || groups[0]["connection"] != s.conn {
		t.Errorf("the request counts %v; want one operation", groups)
	}
	if all := s.requests(); len(all) != 1 {
		t.Errorf("%d requests were filed for one run", len(all))
	}
	s.recorded(id, control)
	s.has(10, "changed")
	result, sent := s.approved(id)
	if got := s.got(); !slices.Equal(got, control) {
		t.Errorf("the upstream was sent %d calls that are not the ones planned", len(got))
	}
	s.counted("what came of the request", result, map[string]int{"sent": 5, "of": 5})
	s.counted("the run that sent it", sent["plan"], map[string]int{"approved": 5, "sent": 5, "sent_items": 2500})
	if sent["status"] != "succeeded" || sent["trigger"] != "approval" || sent["continues_run_id"] != run["run_id"] || sent["result"] != float64(2500) {
		t.Errorf("the run that sent it: %v", sent)
	}
	if first := s.getRun(run["run_id"]); first["status"] != "approved" {
		t.Errorf("the run that waited is %v", first["status"])
	}
	if s.kept(id) {
		t.Error("the recorded calls are still stored after they were sent")
	}
	if status, _ := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/portal/approvals/%v/plan/1", id), nil); status != http.StatusGone {
		t.Errorf("a sent plan's call answers HTTP %d, want 410", status)
	}
}

// recorded reads each recorded call as an approver does, from the tool and the
// portal, and holds its body to what the script would send.
func (s *mailing2438) recorded(id any, want []write2438) {
	s.t.Helper()
	for i, w := range want {
		_, portal := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/portal/approvals/%v/plan/%d", id, i+1), nil)
		tool := s.admin.call("manage_approval", map[string]any{"command": "get", "id": id, "call": i + 1})
		for where, call := range map[string]map[string]any{"the portal": portal, "manage_approval": asMap(tool["call"])} {
			var args struct{ Body map[string]any }
			var body map[string]any
			_ = json.Unmarshal([]byte(asString(call["arguments"])), &args)
			_ = json.Unmarshal([]byte(w.body), &body)
			if call["number"] != float64(i+1) || call["items"] != float64(500) || asJSON(args.Body) != asJSON(body) {
				s.t.Errorf("%s shows call %d as %.400s", where, i+1, asJSON(call))
			}
		}
	}
	if status, _ := s.admin.rest(http.MethodGet, fmt.Sprintf("/api/v1/portal/approvals/%v/plan/%d", id, len(want)+1), nil); status != http.StatusNotFound {
		s.t.Errorf("a call the plan does not have answers HTTP %d, want 404", status)
	}
	if status, _ := connectAs(s.t, devPeerAPIKey).rest(http.MethodGet, fmt.Sprintf("/api/v1/portal/approvals/%v/plan/1", id), nil); status != http.StatusNotFound {
		s.t.Errorf("someone who may not read the request is answered HTTP %d, want 404", status)
	}
}

// TestIssue2438_UnderTheLimitItIsSentInTheSameRun: 800 people are sent in one
// run with nobody asked. The same policy without a plan decides each call as it
// is made: of 2,500 people two calls go out and the third ends the run.
func TestIssue2438_UnderTheLimitItIsSentInTheSameRun(t *testing.T) {
	s := newMailing2438(t)
	s.has(800, "bo")
	name, control := s.script(fmt.Sprintf(batches2438, s.conn, "none"))
	policy, handler := s.policy(nil)
	run := s.run(name, "succeeded")
	if got := s.forget(); !slices.Equal(got, control[len(control)-2:]) {
		t.Errorf("the upstream was sent %d calls; want the script's 2", len(got))
	}
	s.counted("the run", run["plan"], map[string]int{"calls": 2, "items": 800, "sent": 2, "sent_items": 800})
	if run["result"] != float64(800) || run["request_id"] != nil {
		t.Errorf("the run: %v", run)
	}
	if all := s.requests(); len(all) != 0 {
		t.Errorf("%d requests were filed for a run under the limit", len(all))
	}
	if off := s.admin.handlerSet(policy, "policy", map[string]any{"handler": handler, "plan": false}); off["plan"] == true || off["items_path"] != "members" {
		t.Fatalf("turning plan off left the policy as %v", off)
	}
	_, text := s.admin.handlerSetRaw(policy, "policy", map[string]any{"handler": handler, "plan": false, "plan_margin": 10})
	if !strings.Contains(text, "plan_margin") {
		t.Errorf("a margin with no plan was taken: %s", text)
	}

	s = newMailing2438(t)
	s.has(2500, "cy")
	name, _ = s.script(fmt.Sprintf(batches2438, s.conn, "none"))
	s.policy(map[string]any{"plan": false})
	if run := s.run(name, "failed"); run["plan"] != nil || len(s.got()) != 2 || !strings.Contains(asString(run["error"]), "1500 items") {
		t.Errorf("with no plan %d calls went out: %v", len(s.got()), run)
	}
}

// TestIssue2438_ARunThatNeedsItsAnswersStopsAtWhatWasApproved: a script that
// sends to a list it made is measured with nothing written, and runs again
// once approved. The list grew from 2,500 to 3,500 meanwhile: it stops at the
// approved 2,500 and files a request for the rest, which its own approval
// sends to the list that was made, each person once. With room allowed past
// the approval it finishes in one go.
func TestIssue2438_ARunThatNeedsItsAnswersStopsAtWhatWasApproved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		margin   int
		first    int
		maxItems int
	}{{"no room", 0, 2500, 2501}, {"half as much again", 50, 3500, 3751}} {
		t.Run(tc.name, func(t *testing.T) {
			s := newMailing2438(t)
			s.has(3, "dee")
			name, _ := s.script(fmt.Sprintf(answers2438, s.conn, "none"))
			s.policy(map[string]any{"plan_margin": tc.margin})
			s.has(2500, "eve")
			run := s.run(name, "waiting")
			if got := s.got(); len(got) != 0 {
				t.Fatalf("%d writes reached the upstream while it was measured", len(got))
			}
			plan := asMap(s.request(run["request_id"])["plan"])
			if plan["mode"] != "rerun" {
				t.Fatalf("the plan: %v", plan)
			}
			s.counted("the request", plan, map[string]int{"calls": 6, "items": 2501, "max_items": tc.maxItems})
			s.has(3500, "eve")
			result, second := s.approved(run["request_id"])
			sent := s.got()
			if sent[0].call != "POST /lists" || len(s.members(sent[1:])) != tc.first {
				t.Fatalf("the approval sent %d people in %d calls, want %d", len(s.members(sent[1:])), len(sent)-1, tc.first)
			}
			if tc.first < 3500 {
				if second["status"] != "waiting" || result["next_request_id"] != second["request_id"] {
					t.Fatalf("the run past its limit: %v, and its request: %v", second, result)
				}
				rest := asMap(s.request(second["request_id"])["plan"])
				s.counted("the second request", rest, map[string]int{"calls": 2, "items": 1000})
				_, second = s.approved(second["request_id"])
			}
			if second["status"] != "succeeded" || second["result"] != float64(3500) {
				t.Errorf("the last run: %v", second)
			}
			sent = s.got()
			people := s.members(sent[1:])
			if slices.Sort(people); len(people) != 3500 || len(slices.Compact(people)) != 3500 {
				t.Errorf("%d people were sent; want 3,500, each once", len(people))
			}
			for _, w := range sent[1:] {
				if w.call != "POST /lists/list-7/members" {
					t.Errorf("a call went to %s, not the list the script made", w.call)
				}
			}
		})
	}
}

// secret2438 stores a secret the owner's scripts may send to the connection.
func (s *mailing2438) secret(value string) string {
	s.t.Helper()
	name := handlerNonce("acc-2438-key")
	if status := s.admin.restJSON(http.MethodPut, "/api/v1/admin/secrets/"+name, map[string]any{
		"description": "Acceptance #2438.", "value": value, "allow_connections": []string{s.conn}, "allow_personas": []string{"collaborator"},
	}); !succeeded(status) {
		s.t.Fatalf("creating the secret: HTTP %d", status)
	}
	s.t.Cleanup(func() { s.admin.rest(http.MethodDelete, "/api/v1/admin/secrets/"+name, nil) })
	return name
}

// TestIssue2438_WhatWasRecordedIsInNoRecordAndEndsWithItsRequest: while the
// request waits, no person the script would send is in any table, recording,
// log, span or metric, and the call an approver reads holds the secret's
// placeholder and not its value. Declined, withdrawn or expired, nothing is
// sent and nothing recorded is kept; approved, the upstream gets the value.
func TestIssue2438_WhatWasRecordedIsInNoRecordAndEndsWithItsRequest(t *testing.T) {
	s := newMailing2438(t)
	value := s.word("the secret's value")
	secret := s.secret(value)
	s.has(3, "draft")
	name, _ := s.script(fmt.Sprintf(batches2438, s.conn, "{{secret:"+secret+"}}"))
	s.policy(nil)
	s.has(1500, s.word("a contact"))
	for ending, end := range map[string]func(id any){
		"declined":  func(id any) { s.decide(s.admin, id, "deny") },
		"withdrawn": func(id any) { s.decide(s.owner, id, "withdraw") },
		"expired": func(id any) {
			if _, err := devDB(t).ExecContext(t.Context(), `UPDATE approval_requests SET expires_at = now() - interval '1 second' WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
		},
	} {
		run := s.run(name, "waiting")
		id := run["request_id"]
		if !s.kept(id) {
			t.Fatalf("%s: nothing is kept for the request to be decided on", ending)
		}
		shown := asJSON(s.admin.call("manage_approval", map[string]any{"command": "get", "id": id, "call": 1}))
		if held := s.holds(shown); !slices.Equal(held, []string{"a contact"}) || !strings.Contains(shown, "{{secret:"+secret+"}}") {
			t.Errorf("an approver is shown %v, and the placeholder is there: %v", held, strings.Contains(shown, "{{secret:"+secret+"}}"))
		}
		s.heldNowhere()
		end(id)
		waitFor(t, "the end of a run whose request was "+ending, func() (bool, string) {
			now := s.getRun(run["run_id"])["status"]
			return now == ending && !s.kept(id), fmt.Sprintf("the run is %v, and what it recorded is kept: %v", now, s.kept(id))
		})
		if res, _, err := s.admin.callRaw("manage_approval", map[string]any{"command": "decide", "id": id, "decision": "approve"}); err != nil || !res.IsError {
			t.Errorf("%s: the request can still be approved (%v)", ending, err)
		}
	}
	if got := s.got(); len(got) != 0 {
		t.Fatalf("%d writes reached the upstream though nothing was approved", len(got))
	}
	s.heldNowhere()
	s.approved(s.run(name, "waiting")["request_id"])
	if got := s.got(); len(got) != 3 || got[0].key != value {
		t.Errorf("approved, the upstream was sent %d calls, the first with the key %q", len(got), got[0].key)
	}
	s.heldNowhere("a contact")
}

// TestIssue2438_WhoDecidesAndWhatIsCheckedAgain: the script's owner cannot
// approve their own run, and somebody else can neither read nor withdraw its
// request. A policy that denies the calls after they were approved still
// denies them, and one that holds them asks again; nothing is sent either way.
func TestIssue2438_WhoDecidesAndWhatIsCheckedAgain(t *testing.T) {
	s := newMailing2438(t)
	s.has(1500, "fay")
	name, _ := s.script(fmt.Sprintf(batches2438, s.conn, "none"))
	s.policy(nil)
	run := s.run(name, "waiting")
	peer := connectAs(t, devPeerAPIKey)
	for who, try := range map[string]struct {
		c    *client
		args map[string]any
	}{
		"the owner approving": {s.owner, map[string]any{"command": "decide", "decision": "approve"}},
		"a stranger reading":  {peer, map[string]any{"command": "get", "call": 1}},
		"a stranger's hand":   {peer, map[string]any{"command": "decide", "decision": "withdraw"}},
	} {
		if res, text, err := try.c.callRaw("manage_approval", with3183(try.args, map[string]any{"id": run["request_id"]})); err != nil || !res.IsError {
			t.Errorf("%s was let through (%v): %.300s", who, err, text)
		}
	}
	for _, tc := range []struct{ source, status string }{
		{"def decide(_call):\n    \"\"\"Denies every call.\"\"\"\n    return platform.deny(\"The service is closed today.\")\n", "failed"},
		{approvalPolicy, "waiting"},
	} {
		blocked := handlerNonce("acc-2438-later")
		saveHandlerScript(t, s.admin, blocked, tc.source, "decide")
		s.t.Cleanup(func() {
			_, _, _ = s.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": blocked})
		})
		h := bindHandler(t, s.admin, blocked, "", "policy", map[string]any{"connection": s.conn, "operations": []string{"addMembers"}})
		result, second := s.approved(run["request_id"])
		if got := s.got(); len(got) != 0 || second["status"] != tc.status || result["sent"] != float64(0) {
			t.Fatalf("a policy that came after the approval let %d calls out: %v %v", len(got), second, result)
		}
		s.admin.handlerOff(idOf(h))
		if tc.status == "waiting" {
			s.counted("the request for what was held again", asMap(s.request(second["request_id"])["plan"]), map[string]int{"calls": 3, "items": 1500})
			continue
		}
		if !strings.Contains(asJSON(second), "closed today") {
			t.Errorf("the run does not say what denied it: %v", second)
		}
		run = s.run(name, "waiting")
	}
}

// TestIssue2438_ASendThatFailsStopsAndIsNotRepeated: the upstream refuses the
// third of five calls. The run fails naming it, the last two are not sent,
// and nothing is sent again.
func TestIssue2438_ASendThatFailsStopsAndIsNotRepeated(t *testing.T) {
	s := newMailing2438(t)
	s.has(3, "gil")
	name, _ := s.script(fmt.Sprintf(batches2438, s.conn, "none"))
	s.policy(nil)
	s.has(2500, "gil")
	run := s.run(name, "waiting")
	s.mu.Lock()
	s.refuse = 3
	s.mu.Unlock()
	result, second := s.approved(run["request_id"])
	s.counted("what came of the request", result, map[string]int{"sent": 2, "of": 5})
	if second["status"] != "failed" || !strings.Contains(asString(result["error"]), "3") || !strings.Contains(asString(result["error"]), "addMembers") {
		t.Errorf("the run that failed: %v, and what its request says: %v", second["error"], result)
	}
	if s.kept(run["request_id"]) {
		t.Error("what was not sent is still stored")
	}
	// Two sweeps of what nothing else moved on.
	deadline := time.Now().Add(70 * time.Second)
	for time.Now().Before(deadline) && len(s.got()) == 3 {
		time.Sleep(2 * time.Second)
	}
	if got := s.got(); len(got) != 3 {
		t.Errorf("the upstream was sent %d calls; want the 3 it was sent once", len(got))
	}
}

const outputs2438 = `CONN, REF = %q, %q

def main():
    """Attaches a stored file, then writes a report and what it reached."""
    reached = run.state.get("reached", 0)
    platform.call("api_invoke_endpoint", {
        "connection": CONN, "method": "PUT", "path": "/files/terms.zip", "body_ref": REF,
        "purpose": "Acceptance #2438: a file attached for a mailing.",
    })
    file = platform.export("report", [{"n": reached + 1}], destination = "resources", key = "acceptance/issue-2438/" + CONN + ".csv")
    platform.save_state({"reached": reached + 1})
    platform.result({"reached": reached + 1, "file": file.get("resource_id")})
`

// TestIssue2438_AFileIsSentAsItWasAndNothingIsWrittenFirst: a stored file is
// sent as the version the plan recorded though a newer one was saved while the
// request waited; and the report, the saved state and the result exist only
// once the run was approved.
func TestIssue2438_AFileIsSentAsItWasAndNothingIsWrittenFirst(t *testing.T) {
	s := newMailing2438(t)
	files := &signing3201{letters3183: s.letters3183, conn: s.conn}
	id, _ := files.store(s.admin, []byte("the terms of 2026"))
	name, _ := s.script(fmt.Sprintf(outputs2438, s.conn, "mcp:resource:"+id))
	policy := handlerNonce("acc-2438-files")
	saveHandlerScript(t, s.admin, policy, approvalPolicy, "decide")
	s.t.Cleanup(func() {
		_, _, _ = s.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": policy})
	})
	bindHandler(t, s.admin, policy, "", "policy", map[string]any{"connection": s.conn, "operations": []string{"putFile"}, "plan": true})
	run := s.run(name, "waiting")
	if len(s.got()) != 0 || run["result"] != nil || len(listOf(run, "outputs")) != 0 {
		t.Fatalf("the waiting run sent %d calls and says %v", len(s.got()), run)
	}
	if status, out := files.upload(s.admin, http.MethodPost, "/api/v1/resources/"+id+"/content", nil, []byte("the terms of 2027")); !succeeded(status) {
		t.Fatalf("saving the file again: HTTP %d %v", status, out)
	}
	_, sent := s.approved(run["request_id"])
	if got := s.got(); len(got) != 1 || got[0].body != "the terms of 2026" {
		t.Errorf("the upstream was sent %v; want the version that was approved", got)
	}
	answer := asMap(sent["result"])
	if sent["status"] != "succeeded" || answer["reached"] != float64(1) || len(listOf(sent, "outputs")) != 1 {
		t.Fatalf("the run that sent it: %v", sent)
	}
	if status, file := s.owner.rest(http.MethodGet, "/api/v1/resources/"+asString(answer["file"]), nil); status != http.StatusOK || file["id"] != answer["file"] {
		t.Errorf("the result names a file that answers HTTP %d: %v", status, file)
	}
	second := s.run(name, "waiting")
	if _, sent = s.approved(second["request_id"]); asMap(sent["result"])["reached"] != float64(2) {
		t.Errorf("the next run did not read what the first saved: %v", sent["result"])
	}
}
