//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3464: a call is tested without being made, for a person
// whose persona is found, starting from a call that was made.
//
// Wire forms: handlers/test takes tool and user as strings and arguments as a
// JSON object; calls/recent takes a query of strings. No parameter admits a
// second form.

func TestIssue3464_ACallIsTestedAndNotMade(t *testing.T) {
	c := connect(t)
	test := func(user string) map[string]any {
		status, out := c.rest(http.MethodPost, "/api/v1/portal/connections/dev-s3/handlers/test", jsonBody(t, map[string]any{
			"tool": "s3_list", "arguments": map[string]any{}, "as_user": user,
		}))
		if status != http.StatusOK {
			t.Fatalf("testing a call: %d %v", status, out)
		}
		return out
	}
	out := test("asset.owner@example.com")
	if out["outcome"] != "runs" || listIn(out["not_applying"]) == nil {
		t.Errorf("a connection without a policy: %v", out)
	}
	if out := test("nobody-acc3464@example.com"); out["person_known"] != false {
		t.Errorf("an address nobody has is known: %v", out)
	}
}

func TestIssue3464_TheCallsToStartFrom(t *testing.T) {
	c := connect(t)
	c.call("s3_list", map[string]any{"connection": "dev-s3", "purpose": "Acceptance #3464: a call to start from."})
	path := "/api/v1/admin/connections/s3/dev-s3/calls/recent"
	waitFor(t, "the call in the list", func() (bool, string) {
		out := c.got(path + "?days=1&f.tool=s3_list&f.result=worked")
		items := rows(t, out, "items")
		return len(items) > 0 && items[0]["id"] != "" && items[0]["result"] == "worked", asJSONString(t, out)
	})
	onlyAdministrators(t, path)
}
