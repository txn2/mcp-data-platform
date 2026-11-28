//go:build integration

package acceptance

import (
	"strings"
	"testing"
	"time"
)

// Acceptance for #2852: a script whose top level defines only a policy's
// decide(call) or a transform's transform(call, result) is a script, not a
// library, so a policy or transform is bound to it with no main(); and a
// library saved before that rule, updated to define one, becomes a script in
// place. The scripts are saved as an agent writes them, without drafted(),
// which appends the main() the criteria are about not needing.
//
// Wire forms: manage_script create and update take source, name and
// change_summary as strings and user_agreed as a JSON boolean; list takes
// search as a string and library as a JSON boolean; handler_set takes kind "policy" or "transform", connection a
// string, operations and users JSON arrays of strings and approve a JSON
// boolean; api_invoke_endpoint's body is sent as a JSON object.

// decideOnly is a policy with no main(): it refuses every call, and its test
// calls decide directly.
const decideOnly = `def decide(_call):
    """Refuses every call."""
    return platform.deny("Policy 2852 refuses this call.")

def test_decide_refuses():
    """Every call is refused with the reason."""
    got = decide({"user": "jo@example.com"})
    assert.eq(got["decision"], "deny")
    assert.eq(got["reason"], "Policy 2852 refuses this call.")
`

// transformOnly is a transform with no main(): it marks the result's body,
// and its test calls transform directly.
const transformOnly = `def transform(_call, result):
    """Marks the result as transformed."""
    body = result.get("body")
    if type(body) == "dict":
        body["transformed_by"] = "t2852"
    return result

def test_transform_marks_the_body():
    """A body is marked; a result with none passes through."""
    assert.eq(transform({}, {"body": {"a": 1}})["body"]["transformed_by"], "t2852")
    assert.eq(transform({}, {"status": 204}), {"status": 204})
`

// libraryOnly is a library: pure code with no function the platform calls.
const libraryOnly = `def double(n):
    """Twice n."""
    return n * 2

def test_double():
    """Doubles."""
    assert.eq(double(2), 4)
`

// createScript saves source as name with no draft, failing on a refusal, and
// returns what the save answered.
func createScript(t *testing.T, c *client, name, source string) map[string]any {
	t.Helper()
	out := c.call("manage_script", map[string]any{"command": "create", "name": name, "source": source})
	if out["status"] != "created" {
		t.Fatalf("%s was not saved: %v", name, out)
	}
	return out
}

// isLibrary is whether the saved script name is a library, as list reports
// it: the script is listed with library true, and among the libraries.
func isLibrary(t *testing.T, c *client, name string) bool {
	t.Helper()
	listed := c.call("manage_script", map[string]any{"command": "list", "search": name})
	found, lib := false, false
	for _, raw := range asSlice(listed["scripts"]) {
		item, _ := raw.(map[string]any)
		if item["name"] == name {
			found = true
			lib, _ = item["library"].(bool)
		}
	}
	if !found {
		t.Fatalf("%s is not listed: %v", name, listed)
	}
	libs := c.call("manage_script", map[string]any{"command": "list", "search": name, "library": true})
	among := false
	for _, raw := range asSlice(libs["scripts"]) {
		item, _ := raw.(map[string]any)
		among = among || item["name"] == name
	}
	if among != lib {
		t.Fatalf("%s lists library=%v but the library filter says %v", name, lib, among)
	}
	return lib
}

// TestIssue2852_APolicyDefiningOnlyDecideIsBoundAndDecides: a decide-only
// script saves as a script, is bound as a policy, and refuses the call it
// matches, which never reaches the upstream.
func TestIssue2852_APolicyDefiningOnlyDecideIsBoundAndDecides(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	name := handlerNonce("acc-2852-decide")
	createScript(t, admin, name, decideOnly)
	if isLibrary(t, admin, name) {
		t.Fatalf("a script defining decide(call) was saved as a library")
	}
	bindHandler(t, admin, name, "", "policy", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devOwnerEmail}})
	since := time.Now()
	trace := handlerNonce("t2852-decide")
	res, text := echoPut(t, owner, trace, map[string]any{"n": 1})
	if !res.IsError || !strings.Contains(text, "Policy 2852 refuses this call.") {
		t.Fatalf("the policy did not refuse the call: %s", text)
	}
	if n := fixtureReceived(t, since, trace); n != 0 {
		t.Errorf("the upstream received %d refused calls", n)
	}
}

// TestIssue2852_ATransformDefiningOnlyTransformIsBoundAndRuns: a
// transform-only script saves as a script, is bound as a transform, and the
// caller gets the result it returned.
func TestIssue2852_ATransformDefiningOnlyTransformIsBoundAndRuns(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	name := handlerNonce("acc-2852-transform")
	createScript(t, admin, name, transformOnly)
	if isLibrary(t, admin, name) {
		t.Fatalf("a script defining transform(call, result) was saved as a library")
	}
	bindHandler(t, admin, name, "", "transform", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devOwnerEmail}})
	res, text := echoPut(t, owner, handlerNonce("t2852-transform"), map[string]any{"n": 1})
	if res.IsError {
		t.Fatalf("the transformed call failed: %s", text)
	}
	if !strings.Contains(text, `"transformed_by":"t2852"`) && !strings.Contains(text, `"transformed_by": "t2852"`) {
		t.Fatalf("the caller did not get the transform's result: %s", text)
	}
}

// TestIssue2852_ALibraryUpdatedToDefineTransformBecomesAScript: a library no
// script loads, updated to define transform(call, result), is saved in place
// as a script, and a transform is then bound to it.
func TestIssue2852_ALibraryUpdatedToDefineTransformBecomesAScript(t *testing.T) {
	admin := connect(t)
	name := handlerNonce("acc-2852-lib")
	createScript(t, admin, name, libraryOnly)
	if !isLibrary(t, admin, name) {
		t.Fatalf("a source defining no function the platform calls was not saved as a library")
	}
	if _, refusal := admin.handlerSetRaw(name, "transform", map[string]any{
		"connection": handlerConnection, "approve": true, "everyone": true,
	}); !strings.Contains(refusal, "is a library") {
		t.Fatalf("a transform was bound to a library: %q", refusal)
	}
	out := admin.call("manage_script", map[string]any{
		"command": "update", "name": name, "source": transformOnly,
		"change_summary": "The library becomes the transform this criterion binds.", "user_agreed": true,
	})
	if out["status"] != "updated" {
		t.Fatalf("the library defining transform(call, result) was not saved in place: %v", out)
	}
	if isLibrary(t, admin, name) {
		t.Fatalf("the library defining transform(call, result) is still a library")
	}
	bindHandler(t, admin, name, "", "transform", map[string]any{"operations": []string{"PUT /v1/echo"}, "users": []string{devOwnerEmail}})
}
