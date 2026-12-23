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

// Acceptance for #2439: an automation runs once for each new version of a
// file, and platform.require_approved(ref) has a run wait until a person
// approves the version it is about to read. The run that goes on reads that
// version and no other.
//
// The people are the dev stack's: the automation's owner, a peer who approves,
// an analyst with no part in it, and the administrator.
//
// Wire forms: handler_set's file is sent as an mcp:resource reference, an
// mcp:asset reference and an mcp:// address, and its approvers as an array of
// strings, an empty array and left out, over the tool and the portal's route
// alike; handler as a string; run_script's args as an object and wait_seconds
// as a number; manage_approval's command, id, decision, kind and comment as
// strings; the approvals files route's reference as a query string, in both
// spellings. In a script, require_approved's ref is a string and approvers a
// list or left out, and read_resource's version a number or left out; the same
// file is read there by fetch, its reference a string, and by api_invoke_endpoint on
// the admin API, whose path is a string.

const (
	// limit2439 outlasts a criterion that waits for several runs.
	limit2439 = 5 * time.Minute

	sync2439 = `def main():
    """Publishes a file once somebody has approved it."""
    ref = run.params["ref"]
    n = platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    platform.result({"version": n, "text": platform.read_resource(ref).text, "new": (run.data or {}).get("version")})
`
	page2439 = `def main():
    """Publishes a page once somebody has approved it."""
    ref = run.params["ref"]
    n = platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    page = platform.call("manage_asset", {"action": "get_content", "asset_id": ref.split(":")[2], "purpose": "Acceptance #2439: publishing an approved page."})
    platform.result({"version": n, "text": str(page["content"]), "new": (run.data or {}).get("version")})
`
)

// gate2439 is the people of one criterion.
type gate2439 struct {
	t                           *testing.T
	owner, peer, analyst, admin *client
}

func newGate2439(t *testing.T) *gate2439 {
	t.Helper()
	as := func(key string) *client { return connectAtFor(t, baseURL(), key, limit2439) }
	return &gate2439{t: t, owner: as(devOwnerAPIKey), peer: as(devPeerAPIKey), analyst: as(analystAPIKey1994), admin: connectFor(t, limit2439)}
}

// file stores a file as c, and returns its reference and name.
func (g *gate2439) file(c *client, content string) (ref, name string) {
	g.t.Helper()
	name = handlerNonce("acc-2439") + ".csv"
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": "acc-2439", "filename": name, "display_name": name, "description": "Acceptance #2439.",
		"content": content, "content_type": "text/csv",
	})
	if ref = asString(out["reference"]); ref == "" {
		g.t.Fatalf("storing the file: %v", out)
	}
	g.t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })
	return ref, name
}

// upload saves the next version of a file.
func (g *gate2439) upload(c *client, ref, content string) {
	g.t.Helper()
	c.call("manage_resource", map[string]any{"action": "replace_content", "reference": ref, "content": content, "change_summary": "Acceptance #2439."})
}

// params2439 declares ref, which a run nobody gives one reads as ref.
func params2439(ref string) []any {
	return []any{map[string]any{"name": "ref", "type": "string", "default": ref, "description": "The file."}}
}

func (g *gate2439) named(prefix string, c *client) string {
	name := handlerNonce("acc-2439-" + prefix)
	g.t.Cleanup(func() { _, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	return name
}

// drafted saves source as c's automation reading ref, the way a person does:
// drafted, and saved with a test that replays the draft.
func (g *gate2439) drafted(c *client, source, ref string) string {
	g.t.Helper()
	name := g.named("sync", c)
	c.saveScript(map[string]any{"command": "create", "name": name, "source": source, "params": params2439(ref)}, nil)
	return name
}

// script saves source, a body of main() reading ref, for a criterion about
// what the platform does with it rather than about saving it.
func (g *gate2439) script(c *client, ref, body string) string {
	g.t.Helper()
	name := g.named("gate", c)
	c.seedPreGate(g.t, map[string]any{
		"command": "create", "name": name, "params": params2439(ref),
		"source": "def main():\n    \"\"\"Reads a file once it is approved.\"\"\"\n    ref = run.params[\"ref\"]\n" + body,
	})
	return name
}

// run starts name as c and fails unless it stops in status want.
func (g *gate2439) run(c *client, name, want string) map[string]any {
	g.t.Helper()
	run := c.call("run_script", map[string]any{"name": name, "args": map[string]any{}, "wait_seconds": 60})
	if run["status"] != want {
		g.t.Fatalf("the run is %v, want %s: %v", run["status"], want, run)
	}
	return run
}

// runs waits until the runs of c's script name satisfy done, and returns them.
func (g *gate2439) runs(c *client, name, what string, done func([]map[string]any) bool) []map[string]any {
	g.t.Helper()
	var got []map[string]any
	waitFor(g.t, what, func() (bool, string) {
		got = listOf(c.call("manage_script", map[string]any{"command": "runs", "name": name}), "runs")
		return done(got), asJSON(got)
	})
	return got
}

// in2439 are the runs in status.
func in2439(runs []map[string]any, status string) []map[string]any {
	return slices.DeleteFunc(slices.Clone(runs), func(r map[string]any) bool { return r["status"] != status })
}

// goesOn waits for the run that continues run to end, and returns it.
func (g *gate2439) goesOn(c *client, name string, run map[string]any) map[string]any {
	g.t.Helper()
	next := ""
	g.runs(c, name, "the run that goes on", func(runs []map[string]any) bool {
		for _, r := range runs {
			if r["continues_run_id"] == run["run_id"] && r["status"] != "pending" && r["status"] != "running" {
				next = asString(r["run_id"])
			}
		}
		return next != ""
	})
	return c.call("manage_script", map[string]any{"command": "get_run", "run_id": next})
}

// decide decides the request a run waits on as c, and returns the refusal, ""
// when it is taken.
func (g *gate2439) decide(c *client, run map[string]any, decision string) string {
	g.t.Helper()
	res, text, err := c.callRaw("manage_approval", map[string]any{
		"command": "decide", "id": run["request_id"], "decision": decision, "comment": "Acceptance #2439.",
	})
	if err != nil {
		return err.Error()
	}
	if res.IsError {
		return text
	}
	return ""
}

func (g *gate2439) taken(c *client, run map[string]any, decision string) {
	g.t.Helper()
	if refused := g.decide(c, run, decision); refused != "" {
		g.t.Fatalf("the decision was refused: %s", refused)
	}
}

// asked are the requests for a version of the file ref, as the administrator
// lists them.
func (g *gate2439) asked(ref string) []map[string]any {
	g.t.Helper()
	return slices.DeleteFunc(listOf(g.admin.call("manage_approval", map[string]any{"command": "list", "kind": "file"}), "requests"),
		func(r map[string]any) bool { return asMap(r["file"])["reference"] != ref })
}

// states is what the page of the file ref shows of its versions' approvals.
func (g *gate2439) states(c *client, ref string) (int, []map[string]any) {
	g.t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/approvals/files?reference="+ref, nil)
	return status, listOf(out, "versions")
}

// is2439 fails unless got has every field of want.
func is2439(t *testing.T, what string, got, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if asJSON(got[k]) != asJSON(v) {
			t.Errorf("%s: %s is %s, want %s (%.600s)", what, k, asJSON(got[k]), asJSON(v), asJSON(got))
		}
	}
}

// TestIssue2439_ANewVersionStartsOneRunAndWaitsForItsApproval is the ticket's
// four sentences in one story. The version a file already has starts nothing;
// a new one starts one run carrying it, which ends waiting. Two more runs wait
// on the same request, and the approver is told once. A newer version is
// uploaded meanwhile. Approving starts each waiting run again, reading the
// approved version. The newer one still waits for an approval of its own.
func TestIssue2439_ANewVersionStartsOneRunAndWaitsForItsApproval(t *testing.T) {
	g := newGate2439(t)
	ref, file := g.file(g.owner, "store one")
	name := g.drafted(g.owner, sync2439, ref)
	h := g.owner.handlerSet(name, "data", map[string]any{"file": ref, "approvers": []string{devPeerEmailAddr}})
	t.Cleanup(func() { g.owner.handlerOff(h["handler"]) })
	is2439(t, "the handler", h, map[string]any{
		"kind": "data", "file": ref, "file_kind": "resource", "file_name": file, "approvers": []string{devPeerEmailAddr}, "enabled": true, "last_version": nil,
	})

	g.upload(g.owner, ref, "store two")
	started := g.runs(g.owner, name, "the run version 2 starts", func(rs []map[string]any) bool { return len(in2439(rs, "waiting")) > 0 })
	if len(started) != 1 {
		t.Fatalf("version 2 started %d runs, want 1: %v", len(started), started)
	}
	first := started[0]
	is2439(t, "the run", first, map[string]any{"trigger": "data", "files": []any{map[string]any{"approved": false, "name": file, "reference": ref, "version": 2}}})
	is2439(t, "what the run was started for", asMap(first["data"]), map[string]any{"reference": ref, "kind": "resource", "name": file, "version": 2})
	for range 2 {
		if again := g.run(g.owner, name, "waiting"); again["request_id"] != first["request_id"] {
			t.Errorf("a second run waits on %v, not on %v", again["request_id"], first["request_id"])
		}
	}

	asked := g.asked(ref)
	if len(asked) != 1 {
		t.Fatalf("%d requests were filed for one version: %v", len(asked), asked)
	}
	if told := issue2873Subjects(t, file); len(told) != 1 || len(told[devPeerEmailAddr]) != 1 {
		t.Errorf("the notices about the file are %v; want one, to the approver", told)
	}
	status, request := g.peer.rest(http.MethodGet, "/api/v1/portal/approvals/"+asString(first["request_id"]), nil)
	if status != http.StatusOK {
		t.Fatalf("the approver reads the request: HTTP %d %v", status, request)
	}
	is2439(t, "the request", request, map[string]any{"kind": "file", "status": "pending", "version": 2, "approvers": []string{devPeerEmailAddr}})
	is2439(t, "the file it is about", asMap(request["file"]), map[string]any{"name": file, "version": 2, "saved_by": devOwnerEmail, "kept": true, "compare_with": 1})
	if need := listOf(asMap(request["file"]), "needed_by"); len(need) != 1 || need[0]["script"] != name || need[0]["waiting"] != float64(3) {
		t.Errorf("who needs it: %v; want %s with 3 runs waiting", need, name)
	}

	g.upload(g.owner, ref, "store three")
	g.taken(g.peer, first, "approve")
	done := g.runs(g.owner, name, "the three runs that go on", func(rs []map[string]any) bool { return len(in2439(rs, "succeeded")) == 3 })
	for _, r := range in2439(done, "succeeded") {
		got := g.owner.call("manage_script", map[string]any{"command": "get_run", "run_id": r["run_id"]})
		is2439(t, "a run that went on", got, map[string]any{"trigger": "approval"})
		is2439(t, "what it read", asMap(got["result"]), map[string]any{"version": 2, "text": "store two"})
	}
	if n := len(in2439(done, "approved")); n != 3 {
		t.Errorf("%d runs read as approved, want the 3 that waited", n)
	}

	newer := in2439(g.runs(g.owner, name, "the run version 3 starts", func(rs []map[string]any) bool { return len(in2439(rs, "waiting")) == 1 }), "waiting")[0]
	is2439(t, "what the next run was started for", asMap(newer["data"]), map[string]any{"version": 3})
	if newer["request_id"] == first["request_id"] {
		t.Error("version 3 waits on the request version 2 was approved by")
	}
	g.run(g.owner, name, "waiting")
	status, states := g.states(g.owner, ref)
	if status != http.StatusOK || len(states) != 2 {
		t.Fatalf("the file's page: HTTP %d %v", status, states)
	}
	is2439(t, "version 3 on the file's page", states[0], map[string]any{"version": 3, "status": "pending", "request_id": newer["request_id"]})
	is2439(t, "version 2 on the file's page", states[1], map[string]any{"version": 2, "status": "approved", "decided_by": devPeerEmailAddr})
	g.taken(g.peer, newer, "approve")
	is2439(t, "what version 3's run read", asMap(g.goesOn(g.owner, name, newer)["result"]), map[string]any{"version": 3, "text": "store three", "new": 3})
	is2439(t, "the handler's last run", asMap(g.owner.handlersOf(name, "data", "")[0]["last_version"]), map[string]any{"version": 3})
}

// TestIssue2439_APageIsWatchedAndApprovedAsAFileIs is the same for an asset,
// which the history is told to keep three versions of: the version a run waits
// on is kept while four newer ones are saved, read once it is approved, and
// gone once nothing needs it.
func TestIssue2439_APageIsWatchedAndApprovedAsAFileIs(t *testing.T) {
	g := newGate2439(t)
	title := handlerNonce("acc-2439-page")
	id := asString(g.owner.call("save_asset", map[string]any{"name": title, "content": "# Page one\n", "content_type": "text/markdown", "description": "Acceptance #2439."})["asset_id"])
	if id == "" {
		t.Fatal("the asset was not saved")
	}
	t.Cleanup(func() { _, _, _ = g.owner.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	g.owner.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "max_versions": 3})
	save := func(content string) {
		g.owner.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": content, "change_summary": "Acceptance #2439."})
	}
	name := g.drafted(g.owner, page2439, "mcp:asset:"+id)
	h := g.owner.handlerSet(name, "data", map[string]any{"file": "mcp:asset:" + id})
	is2439(t, "the handler", h, map[string]any{"file_kind": "asset", "file_name": title, "approvers": []string{}})
	save("# Page two\n")
	waiting := in2439(g.runs(g.owner, name, "the run version 2 starts", func(rs []map[string]any) bool { return len(in2439(rs, "waiting")) == 1 }), "waiting")[0]
	is2439(t, "what the run was started for", asMap(waiting["data"]), map[string]any{"reference": "mcp:asset:" + id, "kind": "asset", "version": 2, "approvers": []string{}})
	is2439(t, "the version it needs", listOf(waiting, "files")[0], map[string]any{"name": title, "version": 2, "approved": false})
	g.owner.call("manage_script", map[string]any{"command": "handler_disable", "handler": h["handler"]})
	for _, next := range []string{"three", "four", "five", "six"} {
		save("# Page " + next + "\n")
	}
	kept := func() []string {
		status, out := g.owner.rest(http.MethodGet, "/api/v1/portal/assets/"+id+"/versions", nil)
		if status != http.StatusOK {
			t.Fatalf("the asset's versions: HTTP %d %v", status, out)
		}
		var versions []string
		for _, v := range listOf(out, "data") {
			versions = append(versions, fmt.Sprint(v["version"]))
		}
		return versions
	}
	if got := kept(); !slices.Equal(got, []string{"6", "5", "4", "2"}) {
		t.Errorf("the asset keeps versions %v; want its last three and the one a run waits on", got)
	}
	g.taken(g.peer, waiting, "approve")
	is2439(t, "what the run read", asMap(g.goesOn(g.owner, name, waiting)["result"]), map[string]any{"version": 2, "text": "# Page two\n", "new": 2})
	save("# Page seven\n")
	if got := kept(); !slices.Equal(got, []string{"7", "6", "5"}) {
		t.Errorf("the asset keeps versions %v once the run ended; want its last three", got)
	}
}

// TestIssue2439_WhoMayRunAnAutomationFromAFile: the file's owner and an
// administrator, over the tool and the portal, and nobody else, who is told the
// same of a file that is not there. It is changed, turned off and on, and
// removed there. A file named by its address is the same file.
func TestIssue2439_WhoMayRunAnAutomationFromAFile(t *testing.T) {
	g := newGate2439(t)
	ref, file := g.file(g.owner, "one")
	address := asString(asMap(g.owner.call("manage_resource", map[string]any{"action": "get", "reference": ref})["resource"])["uri"])
	theirs := g.script(g.peer, ref, "    platform.result(1)\n")
	const none = "mcp:resource:00000000000000000000000000000000"
	_, refused := g.peer.handlerSetRaw(theirs, "data", map[string]any{"file": ref})
	// Asked in a session of its own: a session's second refusal also says how to
	// report what the platform cannot do (#2885).
	_, missing := connectAtFor(t, baseURL(), devPeerAPIKey, limit2439).handlerSetRaw(theirs, "data", map[string]any{"file": none})
	if !strings.Contains(refused, "only the owner of") || strings.Contains(refused, file) || strings.ReplaceAll(refused, ref, "X") != strings.ReplaceAll(missing, none, "X") {
		t.Errorf("somebody else's file is refused as %q, and one that is not there as %q", refused, missing)
	}

	name := g.script(g.owner, ref, "    platform.result(1)\n")
	id := asString(g.owner.call("manage_script", map[string]any{"command": "get", "name": name})["id"])
	route := "/api/v1/portal/scripts/" + id + "/handlers"
	status, h := g.owner.rest(http.MethodPost, route, jsonBody(t, map[string]any{"kind": "data", "file": address, "approvers": []string{"inventory-analyst", devOwnerEmail}}))
	if status != http.StatusCreated {
		t.Fatalf("the portal added no handler for %s: HTTP %d %v", address, status, h)
	}
	is2439(t, "the handler, which leaves the script's owner out", h, map[string]any{"file": ref, "approvers": []string{"inventory-analyst"}})
	one := "/api/v1/portal/handlers/" + asString(h["handler"])
	status, h = g.owner.rest(http.MethodPut, one, jsonBody(t, map[string]any{"approvers": []string{}}))
	if status != http.StatusOK {
		t.Errorf("clearing its approvers: HTTP %d %v", status, h)
	}
	is2439(t, "the handler with its approvers cleared", h, map[string]any{"approvers": []string{}})
	for _, step := range []struct {
		path string
		on   bool
	}{{"/disable", false}, {"/enable", true}} {
		if status, h = g.owner.rest(http.MethodPost, one+step.path, nil); status != http.StatusOK || h["enabled"] != step.on {
			t.Errorf("%s: HTTP %d %v", step.path, status, h)
		}
	}
	_, all := g.admin.rest(http.MethodGet, "/api/v1/admin/handlers?type=data&search="+url.QueryEscape(file), nil)
	if !slices.ContainsFunc(listOf(all, "data"), func(r map[string]any) bool { return r["kind"] == "data" && r["target"] == file }) {
		t.Errorf("the administrators' list of handlers does not name %s", file)
	}
	if status, _ = g.owner.rest(http.MethodDelete, one, nil); !succeeded(status) {
		t.Errorf("removing the handler: HTTP %d", status)
	}
	mine := g.script(g.admin, ref, "    platform.result(1)\n")
	if h := g.admin.handlerSet(mine, "data", map[string]any{"file": ref}); h["file_name"] != file {
		t.Errorf("an administrator's handler on somebody's file: %v", h)
	}
}

// TestIssue2439_AnOwnerDoesNotApproveForThemselves: naming themselves leaves
// an automation's owner unable to decide, as is anybody nobody named, and a
// decline is no approval; an administrator decides for themselves and for all.
func TestIssue2439_AnOwnerDoesNotApproveForThemselves(t *testing.T) {
	g := newGate2439(t)
	const own = `    platform.result(platform.require_approved(ref, approvers = ["asset.owner@example.com"]))
`
	ref, _ := g.file(g.owner, "one")
	name := g.script(g.owner, ref, own)
	run := g.run(g.owner, name, "waiting")
	if refused := g.decide(g.owner, run, "approve"); !strings.Contains(refused, "your automation needs this version") {
		t.Errorf("the owner's own approval: %q", refused)
	}
	if status, _ := g.owner.rest(http.MethodPost, "/api/v1/portal/approvals/"+asString(run["request_id"])+"/decide", jsonBody(t, map[string]any{"decision": "approve"})); succeeded(status) {
		t.Errorf("the owner approved in the portal: HTTP %d", status)
	}
	if refused := g.decide(g.peer, run, "approve"); refused == "" {
		t.Error("somebody nobody named approved the version")
	}
	if states := in2439(g.runs(g.owner, name, "the run", func(rs []map[string]any) bool { return len(rs) == 1 }), "waiting"); len(states) != 1 {
		t.Error("the run went on without an approval")
	}
	g.taken(g.admin, run, "approve")
	is2439(t, "the run that went on", g.goesOn(g.owner, name, run), map[string]any{"status": "succeeded", "result": 1})

	ref, _ = g.file(g.admin, "one")
	name = g.script(g.admin, ref, "    platform.result(platform.require_approved(ref))\n")
	run = g.run(g.admin, name, "waiting")
	g.taken(g.admin, run, "approve")
	is2439(t, "an administrator's own", g.goesOn(g.admin, name, run), map[string]any{"status": "succeeded", "result": 1})
}

// TestIssue2439_ADeclinedVersionIsNotAskedAboutAgain: a persona named is the
// people in it. Declined, the run ends, the next one fails naming who declined
// it, and the next version is asked about anew.
func TestIssue2439_ADeclinedVersionIsNotAskedAboutAgain(t *testing.T) {
	g := newGate2439(t)
	ref, _ := g.file(g.owner, "one")
	name := g.script(g.owner, ref, `    platform.result(platform.require_approved(ref, approvers = ["inventory-analyst"]))
`)
	run := g.run(g.owner, name, "waiting")
	status, out := g.analyst.rest(http.MethodPost, "/api/v1/portal/approvals/"+asString(run["request_id"])+"/decide",
		jsonBody(t, map[string]any{"decision": "deny", "comment": "Store 12 is listed twice."}))
	if !succeeded(status) {
		t.Fatalf("declining: HTTP %d %v", status, out)
	}
	g.runs(g.owner, name, "the declined run", func(rs []map[string]any) bool { return len(in2439(rs, "declined")) == 1 })
	if again := g.run(g.owner, name, "failed"); !strings.Contains(asString(again["error"]), "was declined by") || again["request_id"] != nil {
		t.Errorf("the next run: %v", again)
	}
	g.upload(g.owner, ref, "two")
	if next := g.run(g.owner, name, "waiting"); next["request_id"] == run["request_id"] {
		t.Error("version 2 waits on the request that declined version 1")
	}
}

// TestIssue2439_AnApprovalOpensNoFile: a script that names a file its owner
// cannot read is told what it is told of one that is not there, and nobody is
// asked. An approver who could not open the file still cannot once they have
// approved it, and what it holds is in nothing they are sent or shown, nor in
// any record of the request.
func TestIssue2439_AnApprovalOpensNoFile(t *testing.T) {
	g := newGate2439(t)
	word := "zq" + strings.ReplaceAll(handlerNonce("held"), "-", "x")
	ref, _ := g.file(g.owner, "store,note\n12,"+word+"\n")
	const none = "mcp:resource:00000000000000000000000000000000"
	const peek = `    platform.require_approved(ref, approvers = ["asset.owner@example.com"])
    platform.result(platform.read_resource(ref).text)
`
	theirs, missing := g.run(g.peer, g.script(g.peer, ref, peek), "failed"), g.run(g.peer, g.script(g.peer, none, peek), "failed")
	why := func(run map[string]any, ref string) string {
		_, said, _ := strings.Cut(asString(run["error"]), "Error in ") // past the lines that name the script
		return strings.ReplaceAll(said, ref, "X")
	}
	if got := why(theirs, ref); got == "" || got != why(missing, none) {
		t.Errorf("a file they cannot read fails as %v, one that is not there as %v", theirs["error"], missing["error"])
	}
	if asked := g.asked(ref); len(asked) != 0 {
		t.Errorf("somebody was asked: %v", asked)
	}

	name := g.script(g.owner, ref, `    platform.result(platform.require_approved(ref, approvers = ["asset.peer@example.com"]))
`)
	run := g.run(g.owner, name, "waiting")
	shown := func() string {
		_, request := g.peer.rest(http.MethodGet, "/api/v1/portal/approvals/"+asString(run["request_id"]), nil)
		_, inbox := g.peer.rest(http.MethodGet, "/api/v1/portal/notifications?per_page=50", nil)
		return asJSON(request) + asJSON(inbox) + asJSON(g.peer.call("manage_approval", map[string]any{"command": "list", "kind": "file"}))
	}
	before := shown()
	g.taken(g.peer, run, "approve")
	g.goesOn(g.owner, name, run)
	seen := map[string]string{"what the approver is shown": before + shown()}
	for _, table := range []string{"approval_requests", "notifications", "script_run_files", "script_data_handlers", "script_runs"} {
		var text string
		if err := devDB(t).QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(row_to_json(x)::text, ' '), '') FROM `+table+` x WHERE x.created_at > NOW() - INTERVAL '10 minutes'`).Scan(&text); err != nil {
			t.Fatalf("reading %s: %v", table, err)
		}
		seen["the table "+table] = text
	}
	for where, text := range seen {
		if slices.ContainsFunc(forms3183(word), func(f string) bool { return strings.Contains(text, f) }) {
			t.Errorf("%s holds what is in the file", where)
		}
	}
	if status, _ := g.states(g.peer, ref); status != http.StatusNotFound {
		t.Errorf("the approver reads the file's versions: HTTP %d, want 404", status)
	}
	if res, text, err := g.peer.callRaw("manage_resource", map[string]any{"action": "get", "reference": ref}); err == nil && !res.IsError && strings.Contains(text, ".csv") {
		t.Errorf("approving opened the file: %s", text)
	}
}

// TestIssue2439_ARunReadsNothingNewerThanWhatWasApproved: every way the run
// reads the file gives the approved version or an older one, whichever script
// asked, and a download link it hands out does too, though a newer version is
// there. Naming the newer one is refused.
func TestIssue2439_ARunReadsNothingNewerThanWhatWasApproved(t *testing.T) {
	g := newGate2439(t)
	ref, _ := g.file(g.owner, "one")
	reads := g.script(g.owner, ref, `    n = platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    got = platform.call("manage_resource", {"action": "get", "reference": ref})
    link = platform.call("manage_resource", {"action": "download_link", "reference": ref, "expires": "6h"})
    platform.result({
        "text": platform.read_resource(ref).text, "same": platform.read_resource(ref, version = n).text,
        "older": platform.read_resource(ref, version = 1).text, "size": got["resource"]["size_bytes"], "link": link["url"],
    })
`)
	past := g.script(g.owner, ref, `    platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    platform.result(platform.read_resource(ref, version = 3).text)
`)
	g.upload(g.owner, ref, "two")
	reading, over := g.run(g.owner, reads, "waiting"), g.run(g.owner, past, "waiting")
	if reading["request_id"] != over["request_id"] {
		t.Error("two automations that ask the same people about one version ask twice")
	}
	g.upload(g.owner, ref, "newer!")
	g.taken(g.peer, reading, "approve")
	got := asMap(g.goesOn(g.owner, reads, reading)["result"])
	is2439(t, "what the run read", got, map[string]any{"text": "two", "same": "two", "older": "one", "size": 3})
	if status, _, body := fetch2847(t, asString(got["link"])); status != http.StatusOK || body != "two" {
		t.Errorf("the link the run handed out serves HTTP %d %q, want the approved version", status, body)
	}
	if last := g.goesOn(g.owner, past, over); last["status"] != "failed" || !strings.Contains(asString(last["error"]), "cannot read version 3 of") || strings.Contains(asJSON(last), "newer!") {
		t.Errorf("reading past what was approved: %v", last)
	}
}

// TestIssue2439_TheAdminAPIAndFetchAreNoWayRoundIt: a run that reads the file
// by its document or through the platform's own REST API, which it reaches
// inside this process, is given the approved version there too, and the newer
// one is neither listed to it nor served.
func TestIssue2439_TheAdminAPIAndFetchAreNoWayRoundIt(t *testing.T) {
	g := newGate2439(t)
	ref, _ := g.file(g.admin, "first text")
	name := g.script(g.admin, ref, `    platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    base = "/api/v1/resources/" + ref.split(":")[-1]
    def get(path):
        return platform.call("api_invoke_endpoint", {"connection": "platform-admin", "method": "GET", "path": base + path}, on_error = "return")
    platform.result({
        "fetched": platform.call("fetch", {"reference": ref}), "row": get(""), "content": get("/content"),
        "versions": get("/versions"), "older": get("/versions/1/content"), "newest": get("/versions/3/content"),
    })
`)
	g.upload(g.admin, ref, "second text")
	run := g.run(g.admin, name, "waiting")
	g.upload(g.admin, ref, "unapproved third text")
	g.taken(g.peer, run, "approve")
	last := g.goesOn(g.admin, name, run)
	if last["status"] != "succeeded" {
		t.Fatalf("the approved run ended %v: %v", last["status"], last["error"])
	}
	got := asMap(last["result"])
	if strings.Contains(asJSON(got), "unapproved third text") {
		t.Errorf("a version nobody approved reached the run: %v", got)
	}
	for part, want := range map[string]string{"fetched": "second text", "content": "second text", "older": "first text"} {
		if !strings.Contains(asJSON(got[part]), want) {
			t.Errorf("%s gives %v, want %q", part, got[part], want)
		}
	}
	if row := asMap(asMap(got["row"])["body"]); fmt.Sprint(row["size_bytes"]) != "11" {
		t.Errorf("the file's own record is the newer version's: %v", row)
	}
	listed := asJSON(got["versions"])
	if fmt.Sprint(asMap(got["newest"])["status"]) != "404" || !strings.Contains(listed, `"version":2`) || strings.Contains(listed, `"version":3`) {
		t.Errorf("the newer version is served as %v and listed as %v", got["newest"], got["versions"])
	}
}

// TestIssue2439_AScriptAsksBeforeItWrites: asked after a write, whether or not
// the version is approved, the run fails telling its author to ask first, and
// nobody is asked: the run that goes on would write twice. A table is refused
// naming what to ask about instead.
func TestIssue2439_AScriptAsksBeforeItWrites(t *testing.T) {
	g := newGate2439(t)
	ref, _ := g.file(g.owner, "one")
	late := g.script(g.owner, ref, `    platform.call("manage_resource", {"action": "update", "reference": ref, "description": "Written first."})
    platform.result(platform.require_approved(ref))
`)
	if run := g.run(g.owner, late, "failed"); !strings.Contains(asString(run["error"]), "before the first write") {
		t.Errorf("asking after a write: %v", run["error"])
	}
	if asked := g.asked(ref); len(asked) != 0 {
		t.Errorf("somebody was asked: %v", asked)
	}
	first := g.script(g.owner, ref, "    platform.result(platform.require_approved(ref))\n")
	run := g.run(g.owner, first, "waiting")
	g.taken(g.admin, run, "approve")
	g.goesOn(g.owner, first, run)
	if again := g.run(g.owner, late, "failed"); !strings.Contains(asString(again["error"]), "before the first write") {
		t.Errorf("asking after a write about a version that is approved: %v", again["error"])
	}
	table := g.script(g.owner, "mcp:table:none", "    platform.require_approved(ref)\n")
	if run := g.run(g.owner, table, "failed"); !strings.Contains(asString(run["error"]), "the file it was made from") {
		t.Errorf("asking about a table: %v", run["error"])
	}
}

// TestIssue2439_AnAutomationIsNotStartedByWhatItSaves: one that rewrites the
// file it watches runs once for each version a person saves, and never for its
// own; another automation on the file is started by both.
func TestIssue2439_AnAutomationIsNotStartedByWhatItSaves(t *testing.T) {
	g := newGate2439(t)
	ref, _ := g.file(g.owner, "one")
	tidy := g.script(g.owner, ref, `    platform.call("manage_resource", {"action": "replace_content", "reference": ref, "content": "tidied " + str(run.data["version"]), "change_summary": "Tidied."})
`)
	beside := g.script(g.owner, ref, "    platform.result(run.data[\"version\"])\n")
	for _, name := range []string{tidy, beside} {
		h := g.owner.handlerSet(name, "data", map[string]any{"file": ref})
		t.Cleanup(func() { g.owner.handlerOff(h["handler"]) })
	}
	for _, want := range []int{2, 4} {
		g.upload(g.owner, ref, fmt.Sprintf("by hand %d", want))
		g.runs(g.owner, beside, fmt.Sprintf("the %d runs beside it", want), func(rs []map[string]any) bool { return len(in2439(rs, "succeeded")) == want })
	}
	ran := g.runs(g.owner, tidy, "the runs that tidied", func(rs []map[string]any) bool { return len(in2439(rs, "succeeded")) >= 2 })
	var versions []string
	for _, r := range ran {
		versions = append(versions, fmt.Sprint(asMap(r["data"])["version"]))
	}
	if slices.Sort(versions); !slices.Equal(versions, []string{"2", "4"}) {
		t.Errorf("it ran for versions %v; want 2 and 4, which a person saved", versions)
	}
}

// TestIssue2439_AVersionAndThenAPlan: a script that needs an approved version
// and whose writes a policy plans waits once for each, on two requests.
// Nothing is sent before both, and what is sent is what the approved version
// holds, though the file changed since.
func TestIssue2439_AVersionAndThenAPlan(t *testing.T) {
	s := newMailing2438(t)
	g := newGate2439(t)
	ref, _ := g.file(g.owner, "ann")
	name := g.script(g.owner, ref, fmt.Sprintf(`    platform.require_approved(ref, approvers = ["asset.peer@example.com"])
    who = platform.read_resource(ref).text.strip()
    platform.call("api_invoke_endpoint", {"connection": %q, "operation_id": "addMembers", "path_params": {"id": "spring"}, "body": {"members": [who] * 1100}, "purpose": "Acceptance #2439."})
`, s.conn))
	s.policy(nil)
	run := g.run(g.owner, name, "waiting")
	g.upload(g.owner, ref, "eve")
	g.taken(g.peer, run, "approve")
	planned := g.goesOn(g.owner, name, run)
	if planned["status"] != "waiting" || planned["request_id"] == run["request_id"] {
		t.Fatalf("the run that went on: %v; want it waiting on a plan", planned)
	}
	if got := s.got(); len(got) != 0 {
		t.Fatalf("%d writes were sent before the plan was approved", len(got))
	}
	if refused := g.decide(g.peer, planned, "approve"); refused == "" {
		t.Error("the version's approver approved the plan too")
	}
	g.taken(g.admin, planned, "approve")
	if last := g.goesOn(g.owner, name, planned); last["status"] != "succeeded" {
		t.Errorf("the last run: %v", last)
	}
	people := s.members(s.got())
	if len(people) != 1100 || people[0] != "ann" || people[1099] != "ann" {
		t.Errorf("%d people were sent, the first %v; want the approved version's 1,100", len(people), people[:min(1, len(people))])
	}
}
