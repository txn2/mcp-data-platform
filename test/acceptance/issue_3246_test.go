//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3246: an administrator lets a persona's members run drafts past 60
// seconds, up to a limit of its own that never passes scripts.draft.max_seconds
// (900 on the dev stack). Such a draft runs in the background as an
// administrator's does. One person has at most two running; each reads and
// cancels their own. help reports the caller's limit. Only an administrator
// sets the limits, never a tool call, so an agent cannot raise its own.
//
// The member is acme-owner-key, whose persona is collaborator, the persona
// of the dev stack's people who may call manage_script; the person outside it
// is acme-ingest-key, of persona ingest-service.
//
// Wire forms: run_draft's timeout_seconds is an integer, sent at 240, 900 and
// left out; get_run and cancel_run take run_id as a string. The settings route
// takes {"personas": [{"persona": string, "seconds": integer}]}, sent with one
// persona and with none; api_invoke_endpoint is sent connection, method, path
// and purpose as strings and body as an object and as a string of JSON.

const (
	member3246  = "collaborator"
	limits3246  = "/api/v1/admin/settings/draft-limits"
	purpose3246 = "Acceptance #3246: draft limits by persona."
)

// slow3246 prints, waits, and prints again, about 15 seconds in all.
const slow3246 = `def main():
    """Prints a line, waits, and prints again."""
    print("started")
    for i in range(3):
        platform.sleep(5)
        print("waited %d" % (i + 1))
    platform.result({"done": True})
`

func setLimits3246(t *testing.T, admin *client, personas []map[string]any) {
	t.Helper()
	if status, body := admin.rest(http.MethodPut, limits3246, jsonBody(t, map[string]any{"personas": personas})); status != http.StatusOK {
		t.Fatalf("setting the draft limits answered %d: %v", status, body)
	}
}

func allow3246(t *testing.T) *client {
	t.Helper()
	admin := connect(t)
	setLimits3246(t, admin, []map[string]any{{"persona": member3246, "seconds": 300}})
	t.Cleanup(func() { setLimits3246(t, admin, []map[string]any{}) })
	return admin
}

func draft3246(c *client, seconds any) (map[string]any, string) {
	args := map[string]any{"command": "run_draft", "name": fmt.Sprintf("acc-3246-%d", time.Now().UnixNano()), "source": slow3246}
	if seconds != nil {
		args["timeout_seconds"] = seconds
	}
	res, text, err := c.callRaw("manage_script", args)
	if err != nil || res.IsError {
		return nil, text
	}
	return c.parse(text), ""
}

func TestIssue3246_WithoutTheSettingAMemberIsHeldTo60(t *testing.T) {
	setLimits3246(t, connect(t), []map[string]any{})
	out, refused := draft3246(connectAs(t, devOwnerAPIKey), 240)
	if refused != "" {
		t.Fatal(refused)
	}
	if out["status"] == "running" || !strings.Contains(asJSON(out["timeout_note"]), "lowered to 60") {
		t.Errorf("a member with no limit set was not held to 60 and told so: %v", out)
	}
}

func TestIssue3246_AnAllowedMembersDraftRunsInTheBackground(t *testing.T) {
	allow3246(t)
	member := connectAs(t, devOwnerAPIKey)
	began := time.Now()
	out, refused := draft3246(member, 240)
	if refused != "" {
		t.Fatal(refused)
	}
	runID, _ := out["run_id"].(string)
	if runID == "" || time.Since(began) > time.Minute {
		t.Fatalf("a 240-second draft did not answer a run id within a minute (%s): %v", time.Since(began), out)
	}
	sawLog := false
	var got map[string]any
	waitFor(t, "the background draft to end", func() (bool, string) {
		got = member.call("manage_script", map[string]any{"command": "get_run", "run_id": runID})
		if got["status"] == "running" && strings.Contains(asJSON(got["log"]), "started") {
			sawLog = true
		}
		return got["status"] != "running", asJSON(got["status"])
	})
	if !sawLog {
		t.Error("get_run never showed the draft's log while it ran")
	}
	if got["status"] != "succeeded" || !strings.Contains(asJSON(got["draft"]), `"done":true`) {
		t.Errorf("the draft did not end with its result: %v", got)
	}
}

func TestIssue3246_AnAskPastTheLimitIsLoweredAndOthersStayAt60(t *testing.T) {
	allow3246(t)
	out, refused := draft3246(connectAs(t, devOwnerAPIKey), 900)
	if refused != "" {
		t.Fatal(refused)
	}
	if asJSON(out["timeout_seconds"]) != "300" || !strings.Contains(asJSON(out["timeout_note"]), "lowered to 300") ||
		!strings.Contains(asJSON(out["timeout_note"]), member3246) {
		t.Errorf("900 was not lowered to 300 naming the persona: %v", out)
	}
	connectAs(t, devOwnerAPIKey).call("manage_script", map[string]any{"command": "cancel_run", "run_id": out["run_id"]})
	other, refused := draft3246(connectAs(t, devIngestAPIKey), 240)
	if refused != "" {
		t.Fatal(refused)
	}
	if other["status"] == "running" || !strings.Contains(asJSON(other["timeout_note"]), "lowered to 60") {
		t.Errorf("a person outside the persona was not held to 60: %v", other)
	}
}

func TestIssue3246_OwnDraftsOnlyAndAtMostTwo(t *testing.T) {
	allow3246(t)
	member := connectAs(t, devOwnerAPIKey)
	ids := []string{}
	for range 2 {
		out, refused := draft3246(member, 240)
		if refused != "" {
			t.Fatal(refused)
		}
		id, _ := out["run_id"].(string)
		ids = append(ids, id)
	}
	if _, refused := draft3246(member, 240); !strings.Contains(refused, "2 background drafts running") {
		t.Errorf("a third running draft answered %q, not naming the bound", refused)
	}
	other := connect(t) // an administrator is someone else too
	if res, text, _ := other.callRaw("manage_script", map[string]any{"command": "cancel_run", "run_id": ids[0]}); !res.IsError {
		t.Errorf("someone else canceled the member's draft: %s", text)
	}
	outsider := connectAs(t, devIngestAPIKey)
	if res, text, _ := outsider.callRaw("manage_script", map[string]any{"command": "get_run", "run_id": ids[0]}); !res.IsError {
		t.Errorf("someone else read the member's draft: %s", text)
	}
	for _, id := range ids {
		got := member.call("manage_script", map[string]any{"command": "cancel_run", "run_id": id})
		if got["status"] != "canceled" {
			t.Errorf("canceling %s answered %v", id, got)
		}
	}
	waitFor(t, "the canceled draft to read as canceled", func() (bool, string) {
		r := member.call("manage_script", map[string]any{"command": "get_run", "run_id": ids[0]})
		return r["status"] == "canceled", asJSON(r["status"])
	})
}

func TestIssue3246_HelpReportsTheCallersLimit(t *testing.T) {
	allow3246(t)
	for key, want := range map[string]string{devOwnerAPIKey: "300", devIngestAPIKey: "60"} {
		help := asJSON(connectAs(t, key).call("manage_script", map[string]any{"command": "help"}))
		if !strings.Contains(help, `"draft_max_seconds":`+want) {
			t.Errorf("help for %s does not report %s", key, want)
		}
	}
	if help := asJSON(connect(t).call("manage_script", map[string]any{"command": "help"})); !strings.Contains(help, `"draft_max_seconds":900`) {
		t.Error("help for an administrator does not report 900")
	}
}

// TestIssue3246_AnAgentCannotRaiseItsOwnLimit: through the platform-admin
// connection, neither a member nor an administrator's agent writes the limits.
func TestIssue3246_AnAgentCannotRaiseItsOwnLimit(t *testing.T) {
	admin := connect(t)
	setLimits3246(t, admin, []map[string]any{})
	body := map[string]any{"personas": []any{map[string]any{"persona": member3246, "seconds": 900}}}
	for who, c := range map[string]*client{"member": connectAs(t, devOwnerAPIKey), "administrator": admin} {
		for _, sent := range []any{body, asJSON(body)} {
			_, _, _ = c.callRaw("api_invoke_endpoint", map[string]any{
				"connection": "platform-admin", "method": "PUT", "path": limits3246, "body": sent, "purpose": purpose3246,
			})
		}
		_, got := admin.rest(http.MethodGet, limits3246, http.NoBody)
		if strings.Contains(asJSON(got["personas"]), member3246) {
			t.Fatalf("the %s's agent raised the limit through the platform-admin connection: %v", who, got)
		}
	}
}
