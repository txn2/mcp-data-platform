//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3463: adding a handler to a connection counts the calls it
// would have worked on, and lists the automations that can be one.
//
// Wire forms: calls/fit takes a JSON object whose operations, personas and
// users are arrays of strings; handler-scripts takes a query of strings. No
// parameter admits a second form.

func TestIssue3463_TheCallsAChoiceFits(t *testing.T) {
	c := connect(t)
	c.call("s3_list", map[string]any{"connection": "dev-s3", "purpose": "Acceptance #3463: a call to count."})
	path := "/api/v1/admin/connections/s3/dev-s3/calls/"
	waitFor(t, "the call to be counted", func() (bool, string) {
		status, out := c.rest(http.MethodPost, path+"fit?days=1", jsonBody(t, map[string]any{"operations": []string{"s3_list"}}))
		return status == http.StatusOK && len(rows(t, out, "operations")) > 0, asJSONString(t, out)
	})
	if status, _ := c.rest(http.MethodPost, path+"fit?days=500", jsonBody(t, map[string]any{})); status != http.StatusBadRequest {
		t.Errorf("more days than are kept answer %d", status)
	}
}

func TestIssue3463_TheAutomationsThatCanBeAHandler(t *testing.T) {
	c := connect(t)
	name := handlerNonce("acc3463-policy")
	saveHandlerScript(t, c, name, "def decide(call):\n    \"\"\"Lets every call through.\"\"\"\n    return {\"decision\": \"allow\", \"reason\": call[\"operation\"]}\n", "decide")
	out := c.got("/api/v1/portal/handler-scripts?kind=policy&q=" + name)
	if itemNamed(rows(t, out, "scripts"), name) == nil || out["entry"] != "decide(call)" {
		t.Errorf("the policy is not offered: %v", out)
	}
	out = c.got("/api/v1/portal/handler-scripts?kind=transform&q=" + name)
	if itemNamed(rows(t, out, "scripts"), name) != nil || itemNamed(rows(t, out, "others"), name) == nil {
		t.Errorf("a policy is offered as a transform: %v", out)
	}
	onlyAdministrators(t, "/api/v1/portal/handler-scripts?kind=policy")
}
