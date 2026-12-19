//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3185: a test that declares an answer under a name nothing a
// script does is recorded under is refused at that line, naming the closest
// name; a test that fails on a refusal its recording holds says so; and the
// secrets page shows a test of a script that stores a secret.
//
// Wire forms: manage_script test, run_draft and create take name, source and
// application as strings and allow_writes as a boolean; testing.answer's answer
// is a dict and its error a string and a dict, testing.answers takes a list of
// dicts, and testing.sample takes one string and two. None admits another form.

// tested3185 runs source's one test and answers its result.
func tested3185(t *testing.T, c *client, source string) map[string]any {
	t.Helper()
	return firstTest1939(t, c.call("manage_script", map[string]any{"command": "test", "name": "acc-3185-" + unique1579(), "source": source}))
}

// stores3185 is a script that stores value as a secret.
func stores3185(value string) string {
	return fmt.Sprintf(`def main():
    """Stores the key."""
    platform.result(platform.secret_put("ticket-key", %q)["name"])
`, value)
}

// TestIssue3185_ANameNothingCallsIsRefusedAtItsLine: for each builtin and each
// form of its arguments.
func TestIssue3185_ANameNothingCallsIsRefusedAtItsLine(t *testing.T) {
	c := connect(t)
	const source = `def main():
    """Mints a token."""
    platform.result(platform.mint_token({"order": 7}, ttl = 60, secret = "k"))

def test_mints():
    """The token is handed back."""
    %s
    main()
    assert.eq(testing.outputs().result, "t")
`
	value := "v3185-" + unique1579()
	for call, want := range map[string]string{
		`testing.answer("mint_token", {}, {"token": "` + value + `"})`:             `"platform.mint_token"`,
		`testing.answer("secret_put", {"value": "` + value + `"}, {"set": True})`:  `"platform.secret_put"`,
		`testing.answer("secret_put", {}, error = "` + value + `")`:                `"platform.secret_put"`,
		`testing.answer("secret_put", {}, error = {"message": "` + value + `"})`:   `"platform.secret_put"`,
		`testing.answers("mint_token", {}, [{"token": "` + value + `"}])`:          `"platform.mint_token"`,
		`testing.sample("mint_token")`:                                             `"platform.mint_token"`,
		`testing.sample("platform.manage_resource", "create")`:                     `"manage_resource"`,
		`testing.answer("platform.query", {}, {"rows": [{"n": "` + value + `"}]})`: "trino_query or appdb.query",
	} {
		got := tested3185(t, c, fmt.Sprintf(source, call))
		failure := asString(got["failure"])
		if got["passed"] == true || !strings.Contains(failure, want) || fmt.Sprint(got["line"]) != "7" {
			t.Errorf("%s: want a failure at line 7 naming %s, got %v", call, want, got)
		}
		noCanary(t, "the failure", []byte(failure), map[string]string{"value the test passed": value})
	}
	if got := tested3185(t, c, fmt.Sprintf(source, `testing.answer("platform.mint_token", {}, {"token": "t"})`)); got["passed"] != true {
		t.Errorf("the whole name was refused: %v", got)
	}
}

// TestIssue3185_NamesThatAreCalledAreAccepted: a tool, an application database
// call, a gateway's own tool, a resource read and a member recorded under its
// whole name, each answering the call it is declared for.
func TestIssue3185_NamesThatAreCalledAreAccepted(t *testing.T) {
	got := tested3185(t, connect(t), `def main():
    """Makes one call of each kind."""
    platform.result([
        platform.call("api_invoke_endpoint", {"connection": "crm", "method": "GET", "path": "/v1/x"})["status"],
        platform.query("select 1 as n", connection = "orders-db")["rows"][0]["n"],
        platform.call("mcp-test-fixture__whoami", {})["who"],
        platform.read_resource("mcp://global/a.txt").filename,
        platform.scan("text")["verdict"],
    ])

def test_each_is_answered():
    """Each call gets the answer declared for it."""
    testing.answer("api_invoke_endpoint", {}, {"status": 200})
    testing.answer("trino_query", {}, {"columns": ["n"], "rows": [{"n": 1}], "stats": {"row_count": 1}})
    testing.answer("appdb.query", {}, {"rows": []})
    testing.answer("mcp-test-fixture__whoami", {}, {"who": "me"})
    testing.answer("resource.read", {}, {"content": "", "uri": "mcp://global/a.txt"})
    testing.answer("platform.scan", {}, {"verdict": "clean"})
    main()
    assert.eq(testing.outputs().result, [200, 1, "me", "a.txt", "clean"])
`)
	if got["passed"] != true {
		t.Errorf("a name a script calls was refused: %v", got)
	}
}

// TestIssue3185_AScriptThatStoresASecretIsTestedAndSavedWithNoRecording: the
// answer declared under the whole name passes, the script is saved by a person
// whose script is in no application, and no secret is stored by any of it.
func TestIssue3185_AScriptThatStoresASecretIsTestedAndSavedWithNoRecording(t *testing.T) {
	secrets := func() int {
		return platformCount2539(t, `SELECT count(*) FROM gateway_secrets WHERE name LIKE '%3185%'`)
	}
	owner := connectAs(t, devOwnerAPIKey)
	name := "acc-3185-" + unique1579()
	source := strings.ReplaceAll(stores3185("entered"), "ticket-key", "key-3185") + `
def test_stores():
    """The stored name is reported."""
    testing.answer("platform.secret_put", {"name": "key-3185"}, {"name": "app/support/key-3185", "set": True})
    main()
    assert.eq(testing.outputs().result, "app/support/key-3185")
`
	before := secrets()
	if got := tested3185(t, owner, source); got["passed"] != true {
		t.Fatalf("the test did not pass: %v", got)
	}
	if out := owner.call("manage_script", map[string]any{"command": "create", "name": name, "source": source}); out["status"] != "created" {
		t.Errorf("the script was not saved: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	if after := secrets(); after != before {
		t.Errorf("a test stored a secret: %d before, %d after", before, after)
	}
}

// TestIssue3185_ARecordedRefusalSaysItWasRecorded: the draft of a script in no
// application is refused naming run_draft's application; a test replaying it
// fails saying the refusal was recorded, in which run, and what replaces it,
// with no value the script passed; a declared answer replaces it.
func TestIssue3185_ARecordedRefusalSaysItWasRecorded(t *testing.T) {
	c := connect(t)
	value := "v3185-" + unique1579()
	source := stores3185(value)
	draft := c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3185-" + unique1579(), "source": source, "allow_writes": true})
	text := asString(draft["error"])
	if draft["status"] != "failed" || !strings.Contains(text, "is not a part of an application") || !strings.Contains(text, "run_draft takes application") {
		t.Fatalf("the draft in no application: %v", draft)
	}
	recording := asString(draft["recording"])
	test := fmt.Sprintf(`
def test_stores():
    """The stored name is reported."""
    testing.replay(%q)
    %%s
    main()
    assert.eq(testing.outputs().result, "app/support/ticket-key")
`, recording)

	got := tested3185(t, c, source+fmt.Sprintf(test, "pass"))
	failure := asString(got["failure"])
	for _, want := range []string{"is not a part of an application", "recorded in run " + recording, `testing.answer("platform.secret_put"`, "new draft"} {
		if got["passed"] == true || !strings.Contains(failure, want) {
			t.Errorf("the replayed refusal does not say %q: %v", want, got)
		}
	}
	noCanary(t, "the failure", []byte(failure), map[string]string{"value the test passed": value})

	declared := `testing.answer("platform.secret_put", {}, {"name": "app/support/ticket-key"})`
	if got := tested3185(t, c, source+fmt.Sprintf(test, declared)); got["passed"] != true {
		t.Errorf("a declared answer did not replace the recorded refusal: %v", got)
	}
}

// TestIssue3185_ADraftInAnApplicationStoresAndATestDoesNot: an unsaved script
// drafted with application and allow_writes stores its secret there; tests that
// declare a put and a delete, and one that replays the draft, leave the
// application's secrets as they were.
func TestIssue3185_ADraftInAnApplicationStoresAndATestDoesNot(t *testing.T) {
	a := newApp3116(t)
	secrets := func() string {
		status, panel := a.admin.rest(http.MethodGet, "/api/v1/portal/applications/"+a.name+"/secrets", http.NoBody)
		if status != http.StatusOK {
			t.Fatalf("the Secrets panel answered %d %v", status, panel)
		}
		return asJSON(panel)
	}
	source := stores3185("v3185-" + unique1579())
	draft := a.admin.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3185-" + unique1579(), "source": source, "application": a.name, "allow_writes": true,
	})
	full := "app/" + a.name + "/ticket-key"
	if draft["status"] != "succeeded" || draft["result"] != full {
		t.Fatalf("the draft in the application: %v", draft)
	}
	before := secrets()
	if !strings.Contains(before, "ticket-key") {
		t.Fatalf("the application holds no ticket-key: %s", before)
	}

	for how, test := range map[string]string{
		"a declared put": source + fmt.Sprintf(`
def test_stores():
    """The stored name is reported."""
    testing.answer("platform.secret_put", {}, {"name": %q})
    main()
    assert.eq(testing.outputs().result, %q)
`, full, full),
		"a replayed put": source + fmt.Sprintf(`
def test_stores():
    """The draft's stored name is reported."""
    testing.replay(%q)
    main()
    assert.eq(testing.outputs().result, %q)
`, asString(draft["recording"]), full),
		"a declared delete": fmt.Sprintf(`def main():
    """Removes the key."""
    platform.result(platform.secret_delete(%q)["deleted"])

def test_removes():
    """The key is reported removed."""
    testing.answer("platform.secret_delete", {}, {"deleted": True})
    main()
    assert.eq(testing.outputs().result, True)
`, full),
	} {
		out := a.admin.call("manage_script", map[string]any{"command": "test", "name": "acc-3185-" + unique1579(), "source": test})
		if out["ok"] != true {
			t.Errorf("%s: %v", how, out)
		}
		if after := secrets(); after != before {
			t.Errorf("%s changed the application's secrets: %s, then %s", how, before, after)
		}
	}
}

// TestIssue3185_ThePagesExamplePasses: the script on the secrets page passes
// as a test exactly as it is written there, and the help names the three
// members as a test declares them.
func TestIssue3185_ThePagesExamplePasses(t *testing.T) {
	c := connect(t)
	page := stringOf(c.call("fetch", map[string]any{
		"reference": "mcp:knowledge_page:platform-application-secrets", "purpose": "Acceptance #3185: the secrets page's tested example.",
	}))
	var source string
	for _, block := range strings.Split(page, "```python\n")[1:] {
		if body, _, _ := strings.Cut(block, "```"); strings.Contains(body, "def test_a_key_is_stored(") {
			source = body
		}
	}
	if source == "" {
		t.Fatalf("the page shows no tested script: %s", page)
	}
	out := c.call("manage_script", map[string]any{"command": "test", "name": "acc-3185-" + unique1579(), "source": source})
	if out["ok"] != true || len(listOf(out, "tests")) != 2 {
		t.Errorf("the page's example as a test: %v", out)
	}
	help := asString(c.call("manage_script", map[string]any{"command": "help"})["dialect"])
	for _, member := range []string{"platform.secret_put", "platform.secret_exists", "platform.secret_delete"} {
		if !strings.Contains(help, member) {
			t.Errorf("the help does not name %s", member)
		}
	}
}
