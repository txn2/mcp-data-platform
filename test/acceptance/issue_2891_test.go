//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Issue #2891: a platform report has its own manage_feedback action, so it
// cannot be filed as a General thread. action=report takes the report's
// fields and no body, target or topic, and always goes to platform feedback;
// a create carrying a report's field, or the removed topic, is refused naming
// action=report and opens nothing; a create with only a body still opens a
// General thread; with platform feedback off a report is refused with the off
// message and opens no thread; the session-start note and the refusal prompt
// name action=report, and no tool description or built-in page names
// topic=platform.
//
// Wire forms: manage_feedback's action, kind, trying_to, blocked_by, tool,
// suggestion, observed, proposal, benefit, benefit_kind, target_type, body and
// topic are strings, each sent in that one form; calls is the JSON array of
// mcp:call: references the schema declares, sent as a literal list in the
// tools/call params. No parameter touched admits a second form.

// issue2891Report files a report with the given fields and returns whether it
// was refused, its text and its decoded answer.
func issue2891Report(t *testing.T, c *client, fields map[string]any) (bool, string, map[string]any) {
	t.Helper()
	args := map[string]any{"action": "report"}
	for k, v := range fields {
		args[k] = v
	}
	res, text, err := c.callRaw("manage_feedback", args)
	if err != nil {
		return true, err.Error(), nil
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return res.IsError, text, out
}

// issue2891Threads counts the threads whose first message holds marker.
func issue2891Threads(t *testing.T, marker string) int {
	t.Helper()
	var n int
	if err := devDB(t).QueryRowContext(context.Background(), `SELECT count(DISTINCT e.thread_id) FROM portal_thread_events e
		WHERE e.body LIKE '%' || $1 || '%'`, marker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// issue2891Posts counts the platform feedback posts whose text holds marker.
func issue2891Posts(t *testing.T, marker string) int {
	t.Helper()
	var n int
	if err := devDB(t).QueryRowContext(context.Background(), `SELECT count(*) FROM platform_feedback
		WHERE trying_to LIKE '%' || $1 || '%' OR blocked_by LIKE '%' || $1 || '%' OR observed LIKE '%' || $1 || '%'`,
		marker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// issue2891ForgetThreads deletes the threads holding marker when the test ends.
func issue2891ForgetThreads(t *testing.T, marker string) {
	t.Helper()
	db := devDB(t)
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM portal_threads WHERE id IN
			(SELECT thread_id FROM portal_thread_events WHERE body LIKE '%' || $1 || '%')`, marker)
	})
}

// TestIssue2891_AReportReachesTheChannelWithItsCalls: action=report with
// trying_to, blocked_by and calls as a JSON array is stored as a platform
// feedback post, and its envelope reaches a test webhook with those fields
// and the call references.
func TestIssue2891_AReportReachesTheChannelWithItsCalls(t *testing.T) {
	c := connect(t)
	source := issue1996Source(t, c, 300)
	hook := issue1996Connection(t, c, issue1996SelfURL()+"/hooks/"+source, map[string]any{"hmac_preset": "platform"})
	issue2820On(t, c, issue1997Channel(t, c, hook, "json"))
	var ids []string
	issue2820Forget(t, &ids)

	trying := fmt.Sprintf("acc-2891 report %d: export the orders table", time.Now().UnixNano())
	refused, text, out := issue2891Report(t, c, map[string]any{
		"trying_to": trying, "blocked_by": "trino_export answered that the bucket is not configured",
		"tool": "trino_export", "calls": []string{"mcp:call:acc2891a", "mcp:call:acc2891b"},
	})
	if refused {
		t.Fatalf("the report was refused: %s", text)
	}
	id, _ := out["id"].(string)
	ids = append(ids, id)
	if id == "" || issue2891Posts(t, trying) != 1 {
		t.Fatalf("the report is not one stored post: %s", text)
	}
	ev := issue1997Landed(t, c, source, "Platform feedback: "+trying)
	data, _ := ev.payload["data"].(map[string]any)
	calls, _ := data["calls"].([]any)
	if ev.typ != "platform.feedback" || data["id"] != id || data["trying_to"] != trying || data["kind"] != "blocked" ||
		len(calls) != 2 || calls[0] != "mcp:call:acc2891a" || calls[1] != "mcp:call:acc2891b" {
		t.Errorf("the envelope = %s %v", ev.typ, data)
	}
}

// TestIssue2891_AnImprovementReportsItsKindAndNamesAMissingField: action=report
// kind=improvement with observed, proposal and benefit reaches the webhook
// with kind improvement; without proposal it is refused naming the field.
func TestIssue2891_AnImprovementReportsItsKindAndNamesAMissingField(t *testing.T) {
	c := connect(t)
	source := issue1996Source(t, c, 300)
	hook := issue1996Connection(t, c, issue1996SelfURL()+"/hooks/"+source, map[string]any{"hmac_preset": "platform"})
	issue2820On(t, c, issue1997Channel(t, c, hook, "json"))
	var ids []string
	issue2820Forget(t, &ids)

	stamp := time.Now().UnixNano()
	observed := fmt.Sprintf("acc-2891 improvement %d: fetched and edited each of twelve assets in turn", stamp)
	proposal := fmt.Sprintf("acc-2891 %d: manage_asset update taking a list of asset ids", stamp)
	fields := map[string]any{
		"kind": "improvement", "observed": observed, "proposal": proposal,
		"benefit": "one call instead of twenty-four", "benefit_kind": "fewer_calls", "tool": "manage_asset",
		"calls": []string{"mcp:call:acc2891c"},
	}
	refused, text, out := issue2891Report(t, c, fields)
	if refused {
		t.Fatalf("the improvement was refused: %s", text)
	}
	id, _ := out["id"].(string)
	ids = append(ids, id)
	ev := issue1997Landed(t, c, source, "Platform improvement: "+proposal)
	data, _ := ev.payload["data"].(map[string]any)
	if ev.typ != "platform.feedback" || data["id"] != id || data["kind"] != "improvement" || data["observed"] != observed {
		t.Errorf("the improvement's envelope = %v", data)
	}

	delete(fields, "proposal")
	fields["observed"] = observed + " again"
	refused, text, _ = issue2891Report(t, c, fields)
	if !refused || !strings.Contains(text, "proposal") || !strings.Contains(text, "platform_feedback_invalid") {
		t.Errorf("an improvement without proposal: refused=%v %s", refused, text)
	}
}

// TestIssue2891_ACreateNeverFilesAReport: a create sending the removed topic,
// and a create with a body and a report's field, are refused naming
// action=report, and neither opens a thread or makes a post; a create with
// only a body still opens a General thread.
func TestIssue2891_ACreateNeverFilesAReport(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	marker := fmt.Sprintf("acc-2891 create %d", time.Now().UnixNano())
	issue2891ForgetThreads(t, marker)

	res, text, err := c.callRaw("manage_feedback", map[string]any{
		"action": "create", "target_type": "standalone", "topic": "platform",
		"trying_to": marker, "blocked_by": "the export bucket is missing",
	})
	if err == nil && !res.IsError {
		t.Fatalf("a create with topic=platform was not refused: %s", text)
	}
	if err != nil {
		text = err.Error()
	}
	if !strings.Contains(text, "action=report") || !strings.Contains(text, `"topic"`) {
		t.Errorf("the topic refusal does not name action=report: %s", text)
	}

	res, text, err = c.callRaw("manage_feedback", map[string]any{
		"action": "create", "target_type": "standalone", "kind": "correction",
		"body": "Platform gap (" + marker + "): the export bucket is missing", "trying_to": marker,
	})
	if err != nil || !res.IsError || !strings.Contains(text, "action=report") || !strings.Contains(text, "trying_to") ||
		!strings.Contains(text, "wrong_action") {
		t.Errorf("a create with a body and trying_to: %v %s", err, text)
	}
	if n := issue2891Threads(t, marker); n != 0 {
		t.Errorf("a refused create opened %d thread(s)", n)
	}
	if n := issue2891Posts(t, marker); n != 0 {
		t.Errorf("a refused create made %d post(s)", n)
	}

	res, text, err = c.callRaw("manage_feedback", map[string]any{
		"action": "create", "target_type": "standalone", "body": "General note " + marker,
	})
	if err != nil || res.IsError {
		t.Fatalf("a create with only a body was refused: %v %s", err, text)
	}
	if n := issue2891Threads(t, marker); n != 1 {
		t.Errorf("a create with only a body opened %d threads, want 1", n)
	}
	var thread map[string]any
	_ = json.Unmarshal([]byte(text), &thread)
	if thread["target_type"] != "standalone" {
		t.Errorf("the General thread = %s", text)
	}
}

// TestIssue2891_AReportIsRefusedWhileFeedbackIsOff: with platform feedback off
// (every replica agreeing), action=report is refused with the off message and
// neither a post nor a General thread is created.
func TestIssue2891_AReportIsRefusedWhileFeedbackIsOff(t *testing.T) {
	c := connect(t)
	issue2820Configure(t, c, map[string]any{"enabled": false})
	issue2885AwaitInstructions(t, "the administrator with platform feedback off", devAPIKey(), false)
	marker := fmt.Sprintf("acc-2891 off %d", time.Now().UnixNano())
	issue2891ForgetThreads(t, marker)

	refused, text, _ := issue2891Report(t, connect(t), map[string]any{
		"trying_to": marker, "blocked_by": "the export bucket is missing", "calls": []string{"mcp:call:acc2891d"},
	})
	if !refused || !strings.Contains(text, "platform_feedback_off") || !strings.Contains(text, "platform feedback is off") {
		t.Errorf("a report while feedback is off: refused=%v %s", refused, text)
	}
	if n := issue2891Threads(t, marker); n != 0 {
		t.Errorf("a refused report opened %d thread(s)", n)
	}
	if n := issue2891Posts(t, marker); n != 0 {
		t.Errorf("a refused report made %d post(s)", n)
	}
}

// TestIssue2891_EveryPromptNamesActionReport: the session-start note and the
// refusal prompt name action=report; no tool description, and no built-in
// knowledge page, names topic=platform.
func TestIssue2891_EveryPromptNamesActionReport(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	if note := issue2885Instructions(t, devAPIKey()); !strings.Contains(note, "`manage_feedback` action=report") ||
		strings.Contains(note, "topic=platform") {
		t.Errorf("the session-start note: %s", note)
	}
	s := connect(t)
	if text := issue2885Refuse(t, s, "manage_asset", map[string]any{"action": "list", "bogus_2891": "x"}); !strings.Contains(text, "manage_feedback action=report with trying_to and blocked_by") ||
		strings.Contains(text, "topic=platform") {
		t.Errorf("the refusal prompt: %s", text)
	}
	for _, tool := range s.tools() {
		raw, _ := json.Marshal(tool)
		if strings.Contains(string(raw), "topic=platform") {
			t.Errorf("%s's description or schema names topic=platform", tool.Name)
		}
		if tool.Name == "manage_feedback" && !strings.Contains(tool.Description, "action=report") {
			t.Errorf("manage_feedback's description does not name action=report: %s", tool.Description)
		}
	}
	var pages int
	if err := devDB(t).QueryRowContext(context.Background(), `SELECT count(*) FROM portal_knowledge_pages
		WHERE builtin AND deleted_at IS NULL AND body LIKE '%topic=platform%'`).Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if pages != 0 {
		t.Errorf("%d built-in page(s) name topic=platform", pages)
	}
}
