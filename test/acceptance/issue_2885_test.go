//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #2885: agents hear about platform feedback where it matters. With the
// feature on and the persona allowed, a session starts with one note naming both
// learning loops (data lessons to memory_capture, platform lessons to
// manage_feedback action=report, #2891); a missing capability is reported the first
// time it is refused, any other refusal once the session was refused before
// by any tool, and a script save a gate refused once per session; a session's
// own calls showing a pattern add one line citing them; which prompt a result
// carried is in its audit row and counted per persona for the operator. An
// improvement post (observed, proposal, benefit, calls) is stored and
// delivered; repeats fold and rank; a repeat of a shipped or declined item is
// answered with its release or reason.
//
// Wire forms: manage_feedback's action, kind, trying_to,
// blocked_by, tool, observed, proposal, benefit and benefit_kind are strings
// and calls a list of strings, each sent in that one form; the settings route
// takes a JSON object (enabled a boolean, channels and personas lists of
// strings, the limits numbers); the status route takes a JSON object whose
// status, release and reason are strings; the list's kind, rank and q and the
// prompts route's days are query strings. No parameter touched admits a
// second form.

const (
	issue2885Posts    = "/api/v1/admin/platform-feedback"
	issue2885TwoLoops = "Two loops make later sessions better"
	// issue2885Capture is the baseline's knowledge-capture guidance, which
	// the note sits beside and does not replace.
	issue2885Capture = "in `memory_capture` `sources`"
	issue2885Missing = "If the tool, parameter or action you need does not exist here, report it"
	issue2885Refusal = "If the platform cannot do what you need, report it the first time"
	issue2885Gate    = "If this gate makes you work around the platform rather than fix your script, report it"
)

// issue2885Instructions is the agent instructions a new session of apiKey
// starts with.
func issue2885Instructions(t *testing.T, apiKey string) string {
	t.Helper()
	text, _ := connectAs(t, apiKey).info["agent_instructions"].(string)
	return text
}

// issue2885AwaitInstructions polls new sessions until the note's presence
// matches want in four in a row: each replica reads the settings at most 15
// seconds stale, and the suite's proxy sends consecutive sessions to each
// replica in turn, so four agreeing sessions mean every replica has read the
// change before the criterion goes on.
func issue2885AwaitInstructions(t *testing.T, who, apiKey string, want bool) {
	t.Helper()
	agreeing := 0
	waitFor(t, fmt.Sprintf("%s's instructions to name both loops = %v", who, want), func() (bool, string) {
		text := issue2885Instructions(t, apiKey)
		if strings.Contains(text, issue2885TwoLoops) != want {
			agreeing = 0
			return false, text
		}
		agreeing++
		return agreeing >= 4, text
	})
}

// TestIssue2885_TheSessionStartNoteFollowsTheSetting: on with every persona,
// a session's instructions carry the note beside the knowledge-capture
// guidance; with only admin allowed an analyst's do not; off, no one's do.
func TestIssue2885_TheSessionStartNoteFollowsTheSetting(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	text := issue2885Instructions(t, devAPIKey())
	for _, want := range []string{issue2885Capture, "`memory_capture`", "kind=improvement", "observed, proposal, benefit"} {
		if !strings.Contains(text, want) {
			t.Errorf("the instructions lack %q", want)
		}
	}
	if strings.Count(text, issue2885TwoLoops) != 1 {
		t.Errorf("the note appears %d times, want once", strings.Count(text, issue2885TwoLoops))
	}

	issue2820Configure(t, c, map[string]any{"enabled": true, "recipients": map[string]any{"channels": []string{}}, "personas": []string{"admin"}, "persona_daily_limit": 10000})
	issue2885AwaitInstructions(t, "an analyst outside the allowed personas", "acme-analyst-key", false)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)

	issue2820Configure(t, c, map[string]any{"enabled": false, "recipients": map[string]any{"channels": []string{}}})
	issue2885AwaitInstructions(t, "the administrator with platform feedback off", devAPIKey(), false)
	if text := issue2885Instructions(t, devAPIKey()); !strings.Contains(text, issue2885Capture) {
		t.Error("the knowledge-capture guidance left with the note")
	}
}

// issue2885Rows polls the platform's database until query returns at least
// want rows, at most 30 seconds (audit rows are written asynchronously), and
// returns the first column of every row.
func issue2885Rows(t *testing.T, want int, query string, args ...any) []string {
	t.Helper()
	db := devDB(t)
	var out []string
	deadline := time.Now().Add(30 * time.Second)
	for {
		out = out[:0]
		rows, err := db.QueryContext(context.Background(), query, args...)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		_ = rows.Close()
		if len(out) >= want || time.Now().After(deadline) {
			return out
		}
		time.Sleep(time.Second)
	}
}

// issue2885Text calls a tool and returns every text block of its result, as
// an agent reads it: a pattern line is a block of its own after the tool's.
func issue2885Text(t *testing.T, c *client, tool string, args map[string]any) (*mcp.CallToolResult, string) {
	t.Helper()
	res, _, err := c.callRaw(tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var parts []string
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return res, strings.Join(parts, "\n")
}

// issue2885Refuse calls a tool expecting a refusal and returns its text.
func issue2885Refuse(t *testing.T, c *client, tool string, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw(tool, args)
	if err != nil {
		return err.Error()
	}
	if !res.IsError {
		t.Fatalf("%s %v was not refused: %s", tool, args, text)
	}
	return text
}

// TestIssue2885_AMissingCapabilityIsReportedTheFirstTime: a session's first
// call with a parameter the tool does not take, and a call to a tool that does
// not exist, each carry the reporting sentence; the refusal's audit row
// records it, and the operator's prompt counts include it.
func TestIssue2885_AMissingCapabilityIsReportedTheFirstTime(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	s := connect(t)
	text := issue2885Refuse(t, s, "manage_asset", map[string]any{"action": "list", "bogus_2885": "x"})
	if !strings.Contains(text, issue2885Missing) || !strings.Contains(text, "action=report") {
		t.Errorf("an unknown parameter's first refusal: %s", text)
	}
	if text := issue2885Refuse(t, connect(t), "no_such_tool_2885", map[string]any{}); !strings.Contains(text, issue2885Missing) {
		t.Errorf("a call to a tool that does not exist: %s", text)
	}

	if rows := issue2885Rows(t, 1, `SELECT id FROM audit_logs WHERE session_id = $1 AND tool_name = 'manage_asset'
		AND feedback_prompt = 'missing'`, s.sessionID); len(rows) == 0 {
		t.Error("no audit row of the refusal records the missing prompt")
	}
	status, got := c.rest(http.MethodGet, issue2885Posts+"/prompts?days=7", nil)
	if status != http.StatusOK {
		t.Fatalf("the prompts route answered %d: %v", status, got)
	}
	personas, _ := got["personas"].([]any)
	found := false
	for _, p := range personas {
		row, _ := p.(map[string]any)
		kinds, _ := row["prompts"].(map[string]any)
		if row["persona"] == "admin" && kinds["missing"].(float64) >= 1 && row["shown"].(float64) >= 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("the prompts per persona do not count the administrator's missing prompt: %v", got)
	}
}

// TestIssue2885_ARefusalByAnotherToolCarriesTheSentence: refused by one tool,
// then by another, the session hears the sentence on the second refusal.
func TestIssue2885_ARefusalByAnotherToolCarriesTheSentence(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	s := connect(t)
	first := issue2885Refuse(t, s, "manage_asset", map[string]any{"action": "get", "asset_id": "acc-2885-missing-asset"})
	if strings.Contains(first, issue2885Refusal) {
		t.Errorf("the session's first refusal carried the sentence: %s", first)
	}
	second := issue2885Refuse(t, s, "manage_script", map[string]any{"command": "get", "name": "acc-2885-missing-script"})
	if !strings.Contains(second, issue2885Refusal) {
		t.Errorf("a refusal by another tool after one did not carry the sentence: %s", second)
	}
}

// TestIssue2885_AGateRefusedSaveCarriesTheSentenceOnce: a script save the
// gate refuses carries the sentence the first time in a session, not again.
func TestIssue2885_AGateRefusedSaveCarriesTheSentenceOnce(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	s := connect(t)
	name := "acceptance-2885-gate-" + unique1551()
	save := map[string]any{"command": "create", "name": name, "source": "x = 1\n", "description": "Acceptance #2885: refused by the save gate."}
	_, first, err := s.callRaw("manage_script", save)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, issue2885Gate) || !strings.Contains(first, `"platform_feedback"`) {
		t.Errorf("the first gate refusal: %s", first)
	}
	_, second, _ := s.callRaw("manage_script", save)
	if strings.Contains(second, issue2885Gate) {
		t.Errorf("the second gate refusal in one session repeated the sentence: %s", second)
	}
	_, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": name})
}

// TestIssue2885_SimilarCallsEarnOneLineCitingThem: six calls to one tool
// that differ only in the item they act on add one line to the sixth result,
// citing the calls, and the seventh and eighth carry none.
func TestIssue2885_SimilarCallsEarnOneLineCitingThem(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)
	s := connect(t)
	for i := 1; i <= 8; i++ {
		res, text := issue2885Text(t, s, "list_connections", map[string]any{})
		if res.IsError {
			t.Fatalf("list_connections %d: %s", i, text)
		}
		has := strings.Contains(text, "Platform note: you made 6 calls to list_connections")
		switch {
		case i == 6 && !has:
			t.Errorf("the sixth similar call carried no pattern line: %s", text)
		case i == 6 && strings.Count(text, "mcp:call:") < 5:
			t.Errorf("the line cites fewer than five calls: %s", text)
		case i != 6 && strings.Contains(text, "Platform note:"):
			t.Errorf("call %d carried a pattern line: %s", i, text)
		}
	}
}

// TestIssue2885_AScriptRunHearsNothing: a managed script calling one tool
// eight times gets no line; none of its audit rows records a prompt.
func TestIssue2885_AScriptRunHearsNothing(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	name := "acceptance-2885-script-" + unique1551()
	issue1897Script(t, c, name, "def main():\n    \"\"\"Calls one tool eight times.\"\"\"\n    for _ in range(8):\n        platform.call(\"list_connections\", {})\n")
	run := c.call("run_script", map[string]any{"name": name, "wait_seconds": 60})
	if strings.Contains(asJSON(run), "Platform note") {
		t.Errorf("the run's result carries a pattern line: %v", run)
	}
	rows := issue2885Rows(t, 8, `SELECT coalesce(feedback_prompt, '') FROM audit_logs WHERE source = 'script'
		AND tool_name = 'list_connections' AND user_id LIKE 'script:%' AND timestamp > NOW() - interval '2 minutes'`)
	if len(rows) < 8 {
		t.Errorf("the run's eight calls are not all audited: %d rows", len(rows))
	}
	for _, prompt := range rows {
		if prompt != "" {
			t.Errorf("a script's call recorded prompt %q", prompt)
		}
	}
}

// TestIssue2885_EachLessonIsPointedAtItsLoop: a query corrected after a
// failure is pointed at memory_capture; a refusal worked around with another
// tool is pointed at manage_feedback action=report.
func TestIssue2885_EachLessonIsPointedAtItsLoop(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	issue2885AwaitInstructions(t, "the administrator", devAPIKey(), true)

	q := connect(t)
	purpose := "Acceptance #2885: a query corrected after a failure is pointed at memory_capture."
	issue2885Refuse(t, q, "trino_query", map[string]any{"sql": "SELECT nope FROM (VALUES 1) AS t(x)", "purpose": purpose})
	_, text := issue2885Text(t, q, "trino_query", map[string]any{"sql": "SELECT x FROM (VALUES 1) AS t(x)", "purpose": purpose})
	if !strings.Contains(text, "Knowledge note: this trino_query call worked after the one before it failed") ||
		!strings.Contains(text, "capture it with memory_capture") {
		t.Errorf("a corrected query was not pointed at memory_capture: %s", text)
	}

	w := connect(t)
	issue2885Refuse(t, w, "manage_script", map[string]any{"command": "get", "name": "acc-2885-workaround"})
	res, text := issue2885Text(t, w, "manage_asset", map[string]any{"action": "list", "limit": 1})
	if res.IsError {
		t.Fatalf("manage_asset list: %s", text)
	}
	if !strings.Contains(text, "Platform note: manage_script was refused and you then used manage_asset") ||
		!strings.Contains(text, "action=report kind=improvement") {
		t.Errorf("a workaround was not pointed at platform feedback: %s", text)
	}
}

// issue2885Improve posts an improvement from a new session.
func issue2885Improve(t *testing.T, observed, proposal, benefit string) (bool, string, map[string]any) {
	t.Helper()
	s := connect(t)
	res, text, err := s.callRaw("manage_feedback", map[string]any{
		"action": "report", "kind": "improvement",
		"tool": "manage_asset", "observed": observed, "proposal": proposal, "benefit": benefit,
		"benefit_kind": "fewer_calls", "calls": []string{"mcp:call:acc2885"},
	})
	if err != nil {
		t.Fatalf("manage_feedback: %v", err)
	}
	if res.IsError {
		return true, text, nil
	}
	return false, text, s.parse(text)
}

// TestIssue2885_AnImprovementIsStoredAndDelivered: an improvement with
// observed, proposal, benefit and calls is stored with kind improvement and
// delivered to the webhook carrying its fields; one missing proposal or
// benefit is refused naming the field.
func TestIssue2885_AnImprovementIsStoredAndDelivered(t *testing.T) {
	c := connect(t)
	source := issue1996Source(t, c, 300)
	hook := issue1996Connection(t, c, issue1996SelfURL()+"/hooks/"+source, map[string]any{"hmac_preset": "platform"})
	issue2820On(t, c, issue1997Channel(t, c, hook, "json"))
	var ids []string
	issue2820Forget(t, &ids)

	proposal := fmt.Sprintf("acc-2885 deliver %d: a get action taking several asset ids", time.Now().UnixNano())
	refused, text, out := issue2885Improve(t, "I called manage_asset get twelve times, once per asset", proposal, "One call instead of twelve")
	if refused {
		t.Fatalf("the improvement was refused: %s", text)
	}
	id, _ := out["id"].(string)
	ids = append(ids, id)
	status, got := c.rest(http.MethodGet, issue2885Posts+"/"+id, nil)
	if status != http.StatusOK || !strings.Contains(asJSON(got), `"kind":"improvement"`) || !strings.Contains(asJSON(got), proposal) {
		t.Errorf("the stored post: %d %v", status, got)
	}
	ev := issue1997Landed(t, c, source, "Platform improvement: "+proposal)
	data, _ := ev.payload["data"].(map[string]any)
	if data["kind"] != "improvement" || data["proposal"] != proposal || data["benefit_kind"] != "fewer_calls" {
		t.Errorf("the envelope's data = %v", data)
	}
	if _, ok := data["trying_to"]; ok {
		t.Errorf("an improvement's envelope carries trying_to: %v", data)
	}

	for field, post := range map[string][3]string{
		"proposal": {"I did a thing many times", "", "fewer calls"},
		"benefit":  {"I did a thing many times", "a bulk action", ""},
	} {
		refused, text, _ := issue2885Improve(t, post[0], post[1], post[2])
		if !refused || !strings.Contains(text, field+" is required") {
			t.Errorf("an improvement without %s: %s", field, text)
		}
	}
}

// TestIssue2885_DemandRanksAndClosedItemsAnswer: three near-duplicate
// improvements from three sessions are one item counted three times by three
// sessions, ranked above an item raised once; once marked shipped, a repeat is
// refused naming the release, and once declined, naming the reason.
func TestIssue2885_DemandRanksAndClosedItemsAnswer(t *testing.T) {
	c := connect(t)
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	stamp := fmt.Sprintf("acc2885rank%d", time.Now().UnixNano())
	observed := stamp + ": I exported the same report to three buckets with three separate trino_export calls"
	proposal := stamp + ": let trino_export take several destinations in one call"
	var item string
	for i := range 3 {
		refused, text, out := issue2885Improve(t, observed, proposal, "One export instead of three")
		if refused {
			t.Fatalf("improvement %d was refused: %s", i+1, text)
		}
		id, _ := out["id"].(string)
		if i == 0 {
			item, ids = id, append(ids, id)
		} else if id != item {
			t.Errorf("improvement %d was not counted on the first: %s", i+1, text)
		}
	}
	refused, text, out := issue2885Improve(t, stamp+": I paged a long table by hand", stamp+": a search filter on manage_table list", "Fewer tokens")
	if refused {
		t.Fatalf("the single improvement was refused: %s", text)
	}
	once, _ := out["id"].(string)
	ids = append(ids, once)

	status, got := c.rest(http.MethodGet, issue2885Posts+"?kind=improvement&rank=true&q="+url.QueryEscape(stamp), nil)
	posts, _ := got["posts"].([]any)
	if status != http.StatusOK || len(posts) != 2 {
		t.Fatalf("the ranked improvements: %d %v", status, got)
	}
	top, _ := posts[0].(map[string]any)
	if top["id"] != item || top["report_count"] != float64(3) || top["sessions"] != float64(3) {
		t.Errorf("the top ranked item = %v, want %s with 3 reports from 3 sessions", top, item)
	}

	for _, step := range []struct {
		body       map[string]any
		code, says string
	}{
		{map[string]any{"status": "done", "release": "v9.9.9-acc2885"}, "platform_feedback_shipped", "v9.9.9-acc2885"},
		{map[string]any{"status": "declined", "reason": "acc-2885: one destination per export keeps retries simple"}, "platform_feedback_declined", "one destination per export"},
	} {
		// The route answers the report as stored (#3109).
		if s := c.restJSON(http.MethodPut, issue2885Posts+"/"+item+"/status", step.body); s != http.StatusOK {
			t.Fatalf("closing the item %v answered %d", step.body, s)
		}
		refused, text, _ := issue2885Improve(t, observed, proposal, "One export instead of three")
		if !refused || !strings.Contains(text, step.code) || !strings.Contains(text, step.says) {
			t.Errorf("a repeat of an item closed %v: %s", step.body["status"], text)
		}
	}
}
