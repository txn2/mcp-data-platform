//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance for #3027: an endpoint's allowed origin "null", in any case and
// spacing, is refused with a message that says why (every sandboxed frame
// sends it) and points to the mcp:endpoint:<name> reference a portal asset
// calls an endpoint through, naming the knowledge page that shows how; the
// page it names teaches the reference. A real origin is still accepted.
//
// Wire forms: manage_script handler_set kind=endpoint takes allowed_origins
// as a JSON array of strings, sent as ["null"], ["NULL"], [" null "] and
// ["https://forms.example.com"]; fetch takes reference and purpose as JSON
// strings. No parameter admits a second form.

const page3027 = "platform-asset-references-and-the-refresh-loop"

func TestIssue3027_NullIsRefusedPointingToTheEndpointReference(t *testing.T) {
	admin := connect(t)
	name := endpointName("acc-3027")
	saveEndpointScript(t, admin, name, issue2171EchoHandler, `{"params": {}, "caller": None}`)
	for _, origin := range []string{"null", "NULL", " null "} {
		out, text := endpointSet(t, admin, name, "", map[string]any{
			"endpoint": name, "methods": []string{"GET"}, "auth_mode": "authenticated", "callers": []string{"*"},
			"allowed_origins": []string{origin},
		})
		if out != nil {
			t.Fatalf("allowed origin %q was accepted: %v", origin, out)
		}
		for _, want := range []string{"sandboxed frame", "mcp:endpoint:<name>", "needs no allowed origin", page3027} {
			if !strings.Contains(text, want) {
				t.Errorf("the refusal of %q does not say %q: %s", origin, want, text)
			}
		}
	}
	bindEndpoint(t, admin, name, "", map[string]any{
		"endpoint": name, "methods": []string{"GET"}, "auth_mode": "authenticated", "callers": []string{"*"},
		"allowed_origins": []string{issue2174Origin},
	})
}

func TestIssue3027_ThePageTheRefusalNamesTeachesTheReference(t *testing.T) {
	c := connect(t)
	page := fmt.Sprint(c.call("fetch", map[string]any{"reference": "mcp:knowledge_page:" + page3027, "purpose": "Reading how an asset calls an endpoint, as the null-origin refusal says to."}))
	if !strings.Contains(page, "mcp:endpoint:") {
		t.Fatalf("the page does not teach mcp:endpoint:<name>: %.400s", page)
	}
}
