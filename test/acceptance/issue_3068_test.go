//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3068: a draft in an application reads the name and the
// variables of the environment its SQL runs in, the application's first.
//
// Wire forms: run_draft takes name, source and application as strings and
// timeout_seconds as a number; manage_application set_variable takes variable,
// value and environment as strings, environment left out for the application's
// default. POST /api/v1/portal/scripts/{id}/dry-run takes a JSON object. No
// parameter here admits a second form.

const source3068 = `def main():
    """Reads what this environment sets."""
    print("page size " + platform.env("PAGE_SIZE", "500"))
    platform.result({
        "environment": platform.environment(),
        "page_size": platform.env("PAGE_SIZE", "500"),
        "greeting": platform.env("GREETING", "none"),
        "only_prod": platform.env("ONLY_PROD", "not here"),
    })
`

// first3068 is what source3068 answers in the application's first environment.
const first3068 = `{"environment":"dev","greeting":"hello","only_prod":"not here","page_size":"50"}`

// app3068 is an application of dev and prod: PAGE_SIZE set in each, GREETING
// as the application's default, ONLY_PROD in prod alone.
func app3068(t *testing.T) *app2696 {
	t.Helper()
	a := newApp2696(t)
	for _, v := range []map[string]any{
		{"variable": "PAGE_SIZE", "value": "50", "environment": "dev"},
		{"variable": "PAGE_SIZE", "value": "9000", "environment": "prod"},
		{"variable": "GREETING", "value": "hello"},
		{"variable": "ONLY_PROD", "value": "prod's own", "environment": "prod"},
	} {
		v["command"], v["application"] = "set_variable", a.name
		a.admin.application(v)
	}
	return a
}

// TestIssue3068_ADraftReadsTheFirstEnvironment: an unsaved script drafted with
// application, its replayed test, the same script as a part, the portal's
// editor, and a real run in that environment.
func TestIssue3068_ADraftReadsTheFirstEnvironment(t *testing.T) {
	a := app3068(t)
	name := "acc-3068-" + unique1579()

	draft := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068, "application": a.name})
	if asJSON(draft["result"]) != first3068 || draft["environment"] != "dev" {
		t.Fatalf("a draft given the application: %v", draft)
	}
	recording, _ := draft["recording"].(string)
	withTest := source3068 + fmt.Sprintf(`
def test_replays():
    """The draft's own environment and variables."""
    testing.replay(%q)
    main()
    assert.eq(testing.outputs().result, {"environment": "dev", "page_size": "50", "greeting": "hello", "only_prod": "not here"})
`, recording)
	if out := a.admin.call("manage_script", map[string]any{"command": "test", "name": name, "source": withTest}); !testsPassed(out) {
		t.Fatalf("a test replaying the draft read other values: %v", out)
	}

	// In no application the script reads None and its fallbacks.
	alone := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068})
	if got := asJSON(alone["result"]); got != `{"environment":null,"greeting":"none","only_prod":"not here","page_size":"500"}` {
		t.Errorf("a draft in no application read %s", got)
	}
	if _, named := alone["environment"]; named {
		t.Errorf("a draft in no application names an environment: %v", alone["environment"])
	}

	// Saved and made a part, it drafts the same with no application named.
	if out := a.admin.call("manage_script", map[string]any{"command": "create", "name": name, "source": withTest}); out["status"] != "created" {
		t.Fatalf("the script was not saved: %v", out)
	}
	t.Cleanup(func() {
		_, _, _ = a.admin.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
	})
	id, _ := a.admin.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	a.admin.application(map[string]any{"command": "add_part", "application": a.name, "kind": "script", "part_id": id})
	part := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source3068})
	if asJSON(part["result"]) != first3068 || part["environment"] != "dev" {
		t.Errorf("a draft of the application's part: %v", part)
	}
	status, dry := a.admin.rest(http.MethodPost, "/api/v1/portal/scripts/"+id+"/dry-run", jsonBody(t, map[string]any{}))
	if status != http.StatusOK || !strings.Contains(fmt.Sprint(dry["log"]), "page size 50") || dry["environment"] != "dev" {
		t.Errorf("the portal's editor: %d %v", status, dry)
	}
}

// TestIssue3068_ADraftReadsWhatARunInItReads: an endpoint part answers in dev
// what its draft returned.
func TestIssue3068_ADraftReadsWhatARunInItReads(t *testing.T) {
	a := app3068(t)
	a.admin.application(map[string]any{"command": "release", "application": a.name, "note": "to dev"})
	a.wants2696(t, "dev", `"greeting":"hello"`)
	a.wants2696(t, "dev", `"env":"dev"`)
	draft := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": a.endpoint, "source": handler2696(1) + draftMain(sample2696)})
	got := asMap(asMap(draft["result"])["json"])
	if got["env"] != "dev" || got["greeting"] != "hello" {
		t.Errorf("the draft read %v where its run in dev reads dev and hello", got)
	}
}

// TestIssue3068_ABackgroundDraftReadsItToo: a draft longer than a minute runs
// on its own and answers through get_run.
func TestIssue3068_ABackgroundDraftReadsItToo(t *testing.T) {
	a := app3068(t)
	started := a.admin.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3068-long-" + unique1579(), "source": source3068,
		"application": a.name, "timeout_seconds": 300,
	})
	runID, _ := started["run_id"].(string)
	if runID == "" {
		t.Fatalf("the draft answered no run: %v", started)
	}
	var run map[string]any
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
		run = a.admin.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		if run["status"] != "running" && run["status"] != "pending" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the draft did not end: %v", run)
		}
	}
	draft := asMap(run["draft"])
	if run["status"] != "succeeded" || draft["environment"] != "dev" || asJSON(draft["result"]) != first3068 {
		t.Errorf("the background draft: %v", run)
	}
}

// TestIssue3068_ASecretReferenceStaysAsWritten: the draft is handed the
// placeholder, the upstream the value, and the value is in no answer, log,
// recording or audit row.
func TestIssue3068_ASecretReferenceStaysAsWritten(t *testing.T) {
	a := newApp2696(t)
	secret, value := secret2051(t, a.admin, nil, fixture2051)
	placeholder := "{{secret:" + secret + "}}"
	a.admin.application(map[string]any{"command": "set_variable", "application": a.name, "variable": "TOKEN", "value": placeholder, "environment": "dev"})

	source := `def main():
    """Prints and sends what it was handed."""
    token = platform.env("TOKEN", "none")
    print("token is " + token)
    res = platform.call("api_invoke_endpoint", {
        "connection": "api-test-fixture", "method": "GET", "path": "/v1/echo",
        "headers": {"X-Portal-Login": token},
        "purpose": "Acceptance #3068: a variable's secret reference reaches the upstream.",
    })
    platform.result({"token": token, "echo": res["body"]})
`
	since := time.Now().Add(-time.Second)
	name := "acc-3068-secret-" + unique1579()
	draft := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": name, "source": source, "application": a.name})
	if asMap(draft["result"])["token"] != placeholder || !strings.Contains(fmt.Sprint(draft["log"]), placeholder) {
		t.Fatalf("the draft was not handed the reference as written: %v", draft)
	}
	if !strings.Contains(asJSON(draft["result"]), "[REDACTED:"+secret+"]") {
		t.Errorf("the upstream did not receive the value: %v", draft["result"])
	}
	// The recording holds the reference: a test replaying it is handed it, and
	// prints what it was.
	recording, _ := draft["recording"].(string)
	replayed := a.admin.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + fmt.Sprintf(`
def test_replays():
    """The reference, never the value."""
    testing.replay(%q)
    main()
    fail(json.encode([testing.outputs().result, [c for c in testing.outputs().calls]]))
`, recording)})
	if !strings.Contains(asJSON(replayed), secret) {
		t.Fatalf("the replay shows nothing of the recording: %v", replayed)
	}
	for _, form := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)), hex.EncodeToString([]byte(value)), url.QueryEscape(value)} {
		for where, text := range map[string]string{"the draft's answer": asJSON(draft), "its recording, replayed,": asJSON(replayed)} {
			if strings.Contains(text, form) {
				t.Errorf("%s holds the secret (%q)", where, form)
			}
		}
	}
	// The draft's call is audited in the background: the rows are read once
	// the draft's own are there.
	db := devDB(t)
	waitFor(t, "the draft's audit rows", func() (bool, string) {
		var rows, holding int
		err := db.QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE row_to_json(a)::text LIKE '%' || $2 || '%')
			FROM audit_logs a WHERE timestamp >= $1 AND tool_name = 'api_invoke_endpoint' AND purpose LIKE '%Acceptance #3068%'`, since, value).Scan(&rows, &holding)
		if err != nil {
			t.Fatal(err)
		}
		if holding != 0 {
			t.Fatalf("%d audit rows hold the secret", holding)
		}
		return rows > 0, fmt.Sprintf("%d rows", rows)
	})
}

// TestIssue3068_WhoMayDraftInItDoesNotChange: an application that is not there,
// and one the person may not draft in, are refused with nothing of it read; and
// a draft never reads a value set in a later environment.
func TestIssue3068_WhoMayDraftInItDoesNotChange(t *testing.T) {
	a := app3068(t)
	for label, c := range map[string]struct {
		as  *client
		app string
	}{
		"an application there is none of":  {a.admin, "acc-3068-no-such-app"},
		"an application of someone else's": {connectAs(t, devOwnerAPIKey), a.name},
	} {
		res, text, err := c.as.callRaw("manage_script", map[string]any{
			"command": "run_draft", "name": "acc-3068-refused-" + unique1579(), "source": source3068, "application": c.app,
		})
		if err != nil || !res.IsError || !strings.Contains(text, "application") || strings.Contains(text, "page_size") || strings.Contains(text, "hello") {
			t.Errorf("a draft in %s: %s %v", label, text, err)
		}
	}
	out := a.admin.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3068-later-" + unique1579(), "source": source3068, "application": a.name})
	if asJSON(out["result"]) != first3068 {
		t.Errorf("a draft reads dev's values: %v", out)
	}
	// Its name and its ids are made of chance digits, which can hold "9000".
	for _, id := range []string{"name", "run_id", "recording", "recording_note"} {
		delete(out, id)
	}
	draft := asJSON(out)
	for _, later := range []string{"9000", "prod's own"} {
		if strings.Contains(draft, later) {
			t.Errorf("a draft read prod's %q: %s", later, draft)
		}
	}
}
