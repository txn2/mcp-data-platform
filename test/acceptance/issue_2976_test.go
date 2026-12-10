//go:build integration

package acceptance

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2976: run_draft treats the built-in util connection's
// fetch_url as the read it is. A draft calling POST /util/fetch, by path or
// by operation id, runs without allow_writes and returns the fetched body; a
// POST on another API connection not marked read-only is still refused with
// refused_write; help says fetch_url is a read in a draft.
//
// Wire forms: manage_script run_draft takes command, name and source as
// strings, sent as literal tools/call params; the script's platform.call
// sends api_invoke_endpoint its body as a dict and as a string of JSON, and
// addresses fetch_url by method and path and by operation_id.

const draftFetch2976 = `def main():
    """Fetches one public page through the util connection."""
    out = platform.call("api_invoke_endpoint", %s)
    print("fetched status %%d" %% out["status"])
`

// draft2976 runs an unsaved draft calling api_invoke_endpoint with args.
func draft2976(t *testing.T, c *client, args string) map[string]any {
	t.Helper()
	return c.call("manage_script", map[string]any{
		"command": "run_draft",
		"name":    fmt.Sprintf("acc-2976-%d", time.Now().UnixNano()),
		"source":  fmt.Sprintf(draftFetch2976, args),
	})
}

func TestIssue2976_ADraftFetchesThroughUtilWithoutAllowWrites(t *testing.T) {
	c := connect(t)
	target := apiTestFixtureURL() + "/v1/sized?bytes=64"
	for form, args := range map[string]string{
		"path, body as dict":   `{"connection": "util", "method": "POST", "path": "/util/fetch", "body": {"url": "` + target + `"}, "purpose": "Acceptance #2976."}`,
		"path, body as string": `{"connection": "util", "method": "POST", "path": "/util/fetch", "body": '{"url": "` + target + `"}', "purpose": "Acceptance #2976."}`,
		"operation id":         `{"connection": "util", "operation_id": "fetch_url", "body": {"url": "` + target + `"}, "purpose": "Acceptance #2976."}`,
	} {
		ran := draft2976(t, c, args)
		if ran["status"] != "succeeded" || ran["refused_write"] != nil {
			t.Errorf("%s: the draft did not run: %v", form, ran)
			continue
		}
		if !strings.Contains(asString(ran["log"]), "fetched status 200") {
			t.Errorf("%s: the fetched answer is not in the result: %v", form, ran)
		}
	}
}

func TestIssue2976_APostOnAnotherConnectionIsStillRefused(t *testing.T) {
	c := connect(t)
	ran := draft2976(t, c, `{"connection": "`+issue1587FixtureConn+`", "method": "POST", "path": "/v1/echo", "body": {"a": 1}, "purpose": "Acceptance #2976."}`)
	refused, _ := ran["refused_write"].(map[string]any)
	if ran["status"] != "failed" || refused == nil {
		t.Errorf("a POST on another connection ran in a draft: %v", ran)
	}
}

func TestIssue2976_HelpSaysFetchURLIsARead(t *testing.T) {
	c := connect(t)
	out := c.call("manage_script", map[string]any{"command": "help"})
	if raw := text2892(out); !strings.Contains(raw, "util fetch_url (POST /util/fetch) is a") {
		t.Errorf("help does not say fetch_url is a read in a draft")
	}
}
