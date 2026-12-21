package scriptplan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/plantest"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/scriptcallsite"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// world is a run's surroundings: a policy that allows so many items a run, an
// upstream that takes calls, and the session between them.
type world struct {
	t     *testing.T
	store *plantest.Store
	queue *plantest.Queue
	m     *Manager
	pass  *Pass
	// keeper keeps the plans m makes.
	keeper *planstore.Keeper

	// plans, margin and limit are the policy's, and kept the connection's.
	plans  bool
	margin int
	limit  int
	kept   bool
	deny   string
	// margins is the margin of the policies on one connection, where it is not
	// margin.
	margins map[string]int
	// policy names the policy that holds, and counted what it has counted.
	policy  string
	counted map[string]int
	calls   int
	// made are the calls the upstream took, as they arrived.
	made []string
	// versions are the file versions each of those was sent with.
	versions []map[string]int
	// fail is the call, counted among those made, the upstream refuses.
	fail int
	// statements are the application database's.
	statements []string
	files      []string
	state      *script.StateWrite
	tokens     *tokenCalls
	// readOnly is a tool that says it only reads.
	readOnly string
}

// DeclaresReadOnly implements scriptrun.ReadOnlyDeclarer.
func (w *world) DeclaresReadOnly(_ context.Context, name string) (readOnly, known bool) {
	return name == w.readOnly, name == w.readOnly
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, plans: true, limit: 1000, kept: true, policy: "list-limit", counted: map[string]int{},
		store: plantest.NewStore(),
		queue: plantest.NewQueue(),
	}
	w.seal(true)

	return w
}

// seal gives the deployment an encryption key, or takes it away.
func (w *world) seal(on bool) {
	w.keeper = planstore.On(w.store, w.queue, plantest.Lock{Off: !on})
	files := storedfile.Finder(nil)
	if w.m != nil {
		files = w.m.files
	}
	w.m = New(w.keeper, files)
	w.m.PlansWhile(func() bool { return true })
}

// CallTool implements scriptrun.Caller: what the session and the handlers'
// layer do with a call.
func (w *world) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if scriptsession.IsAppDBCall(name) {
		w.statements = append(w.statements, fmt.Sprintf("%s %v", name, args["sql"]))
		if name == scriptsession.AppDBBegin {
			return map[string]any{"transaction": "tx1"}, nil
		}
		return map[string]any{"columns": []any{}, "rows": []any{}, "row_count": 0}, nil
	}
	raw, err := json.Marshal(args)
	require.NoError(w.t, err)
	var parsed map[string]any
	require.NoError(w.t, json.Unmarshal(raw, &parsed))
	if strings.HasPrefix(name, "read_") {
		return map[string]any{"rows": []any{}}, nil
	}
	w.calls++
	id := fmt.Sprintf("call-%d", w.calls)
	body, _ := parsed["body"].(map[string]any)
	items, _ := body["members"].([]any)
	connection, _ := parsed["connection"].(string)
	margin, ok := w.margins[connection]
	if !ok {
		margin = w.margin
	}
	write := &callrun.Write{
		Call: &callhandler.Call{
			Tool: name, Connection: connection, Operation: "addMembers", Method: "POST", Path: "/lists/7/members",
			Arguments: parsed, Persona: "analyst",
		},
		Raw: raw, ID: id, Items: max(len(items), 1), Plans: w.plans && connection != "", Margin: margin, Kept: w.kept, Known: !strings.HasPrefix(name, "vendor__"),
		Decide: func(context.Context, bool) callrun.Verdict { return w.decide(id, connection, len(items)) },
		Forget: func(context.Context) { delete(w.counted, id) },
	}
	r := w.pass.Write(ctx, write)
	if r.Answer != nil {
		return answered(r.Answer)
	}
	w.made = append(w.made, string(raw))
	w.versions = append(w.versions, storedfile.Versions(scriptcallsite.Meta(ctx)))
	if len(w.made) == w.fail {
		return map[string]any{"status": float64(422), "body": map[string]any{"error": "bad member"}}, nil
	}
	return map[string]any{"status": float64(200), "body": map[string]any{"id": float64(len(w.made))}}, nil
}

func (w *world) decide(id, connection string, items int) callrun.Verdict {
	if w.deny != "" {
		return callrun.Verdict{Outcome: callrun.VerdictDenied, Reason: w.deny, Handler: "guard"}
	}
	if connection == "" {
		return callrun.Verdict{Outcome: callrun.VerdictRuns}
	}
	w.counted[id] = items
	total := 0
	for _, n := range w.counted {
		total += n
	}
	if total <= w.limit {
		return callrun.Verdict{Outcome: callrun.VerdictRuns}
	}
	return callrun.Verdict{
		Outcome: callrun.VerdictHeld, Approvers: []string{"lead@example.com"},
		Asks: []approval.HandlerAsk{{ID: w.policy, Script: w.policy, Summary: fmt.Sprintf("%d items", total)}},
	}
}

// answered is a tool's answer as a script's session reads it.
func answered(res *mcp.CallToolResult) (map[string]any, error) {
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return nil, fmt.Errorf("encoding the answer: %w", err)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	if !res.IsError {
		return out, nil
	}
	text := string(raw)
	if len(res.Content) > 0 {
		if c, ok := res.Content[0].(*mcp.TextContent); ok {
			text = c.Text
		}
	}
	return nil, errors.New(text)
}

// Export implements scriptrun.Exporter.
func (w *world) Export(ctx context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	data, _, err := scriptrun.FormatOutput(req)
	if err != nil {
		return nil, err
	}
	if req.Destination.Bucket != "" {
		// A file for a bucket is delivered by a call of the run's own.
		if _, err := w.CallTool(ctx, "s3_object", map[string]any{"connection": req.Destination.Connection, "body": map[string]any{"members": []any{string(data)}}}); err != nil {
			return nil, err
		}
		return &scriptrun.ExportResult{Bucket: req.Destination.Bucket, Key: "real/" + req.Name}, nil
	}
	if req.Destination.IsResource() {
		w.files = append(w.files, req.Name+"@"+req.Library.Scope)
		return &scriptrun.ExportResult{ResourceID: "res_1", ResourceURI: "mcp://files/" + req.Name, ResourceRef: "mcp:resource:res_1", Scope: req.Library.Scope}, nil
	}
	w.files = append(w.files, req.Name+"="+string(data))
	return &scriptrun.ExportResult{AssetID: "asset_" + req.Name, AssetVersion: 1, Bytes: len(data)}, nil
}

// PublishData implements scriptrun.Exporter.
func (w *world) PublishData(_ context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	w.files = append(w.files, fmt.Sprintf("%s<%v", req.Name, req.Data))
	return &scriptrun.ExportResult{AssetID: "asset_" + req.Name}, nil
}

// run runs source as one run of a script, as the worker does.
func (w *world) run(r *script.Run, source string) script.RunResult {
	w.t.Helper()
	ctx := context.Background()
	w.pass = w.m.Begin(r, &script.Script{ID: "script_1", Name: "add-members", OwnerEmail: "owner@example.com"}, &script.Version{ID: "sver_1", Source: source})
	opts := scriptrun.RunLimits(scriptrun.PlatformLimits{})
	opts.Source, opts.Name, opts.RunID, opts.FireTime = source, "add-members", r.ID, time.Unix(1_700_000_000, 0)
	opts.Caller, opts.Exporter, opts.Params = w, w, r.Params
	opts.Destinations = []script.Destination{
		script.PortalDestination(),
		{Name: "drops", Kind: script.DestinationKindS3, Connection: "acme-s3", Bucket: "acme-drops"},
		{Name: script.DestinationResources, Kind: script.DestinationKindResource},
	}
	if w.tokens != nil {
		opts.Tokens = w.tokens
	}
	opts.Live = scriptlive.New(opts.MaxLogBytes, opts.MaxResultBytes)
	res, err := w.pass.Run(ctx, opts, scriptrun.Run)
	out := script.RunResult{Status: script.RunStatusSucceeded}
	if res != nil {
		out.Log, out.State, out.Checkpoint, out.Result = res.Log, res.State, res.Checkpoint, res.Return
		out.Metrics.Exports = len(res.Exports)
	}
	if err != nil {
		out.Status, out.Error = script.RunStatusFailed, err.Error()
	}
	w.pass.Finish(ctx, &out)
	w.state = out.State
	return out
}

func first() *script.Run {
	return &script.Run{ID: "sr_1", ScriptID: "script_1", VersionID: "sver_1", Version: 3, Trigger: script.TriggerSchedule}
}

// approvedRun is the run approving first's plan starts.
func approvedRun() *script.Run {
	r := first()
	r.ID, r.Trigger, r.ContinuesRunID = "sr_2", runwait.TriggerApproval, "sr_1"
	return r
}

// addMembers sends n members in calls of 500.
func addMembers(n int) string {
	return fmt.Sprintf(`def main():
    members = [{"email": "m%%d@example.com" %% i, "key": "{{secret:list-key}}"} for i in range(%d)]
    for i in range(0, len(members), 500):
        res = platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": members[i:i + 500]}})
        if not res.get("planned"):
            print("sent", res["body"]["id"])
`, n)
}

// TestUnderTheLimit is a plan every policy allows: sent in the run that made
// it, in order, with no request.
func TestUnderTheLimit(t *testing.T) {
	w := newWorld(t)
	res := w.run(first(), addMembers(900))
	assert.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.made, 2)
	assert.Empty(t, w.queue.Filed)
	assert.Empty(t, w.store.Plans, "nothing is stored for a plan nobody has to approve")
	assert.Contains(t, res.Log, "Sent 2 of 2 calls.")
	assert.False(t, w.pass.Unrecorded())
}

// TestOverTheLimit is one request for the whole run, and the approval sending
// exactly what was recorded (#2438).
func TestOverTheLimit(t *testing.T) {
	w := newWorld(t)
	res := w.run(first(), addMembers(2500))
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Empty(t, w.made, "nothing is sent before the approval")
	assert.Empty(t, w.counted, "what was counted for calls that were not made is dropped")
	assert.True(t, w.pass.Unrecorded())
	require.Len(t, w.queue.Filed, 1)
	in := w.queue.Filed[0]
	assert.Equal(t, res.RequestID, in.ID)
	assert.Equal(t, 5, in.Plan.Calls)
	assert.Equal(t, 2500, in.Plan.Items)
	assert.Equal(t, approval.PlanExact, in.Plan.Mode)
	assert.True(t, in.Plan.Kept)
	assert.Equal(t, []approval.PlanGroup{{
		Kind: "call", Operation: "addMembers", Route: "POST /lists/7/members", Connection: "acme-mailing", Calls: 5, Items: 2500,
	}}, in.Plan.Groups)
	assert.Equal(t, []string{"lead@example.com"}, in.Approvers)
	assert.Equal(t, "owner@example.com", in.RequesterEmail)
	assert.Equal(t, "analyst", in.RequesterPersona)
	require.Len(t, in.Handlers, 1)
	assert.Equal(t, "2500 items", in.Handlers[0].Summary, "a policy that counts names the whole run's count")
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "m1@example.com", "a request names counts and never a body")
	assert.NotContains(t, w.store.Plans[in.ID].Sealed, "example.com")

	plan := &planbody.Payload{}
	text, err := plantest.Lock{}.OpenBound(in.ID, w.store.Plans[in.ID].Sealed)
	require.NoError(t, err)
	require.NoError(t, planbody.Decode([]byte(text), plan))
	assert.Contains(t, string(plan.Effects[0].Args), "{{secret:list-key}}", "a stored secret is kept as it was written")

	res = w.run(approvedRun(), "def main():\n    fail('an exact plan runs no script')\n")
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	require.Len(t, w.made, 5)
	for i := range w.made {
		assert.Equal(t, string(plan.Effects[i].Args), w.made[i], "call %d is sent as it was recorded", i+1)
	}
	assert.Equal(t, approval.PlanResult{RunID: "sr_2", Sent: 5, Of: 5}, w.queue.Results[in.ID])
	assert.Empty(t, w.store.Plans[in.ID].Sealed, "what the plan held is deleted once it is sent")
	assert.Equal(t, "5/5", w.store.Marks[len(w.store.Marks)-1])
	assert.True(t, w.pass.Unrecorded())
}

// TestACallFails stops at a call the upstream refused and says how far it got.
func TestACallFails(t *testing.T) {
	w := newWorld(t)
	w.run(first(), addMembers(2500))
	w.fail = 4
	res := w.run(approvedRun(), addMembers(2500))
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "Call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422. 3 of 5 calls were sent.")
	assert.Contains(t, res.Error, "3 of 5 calls were sent")
	assert.NotContains(t, res.Error, "platform.call", "the platform's own sending script is not the reader's")
	assert.Len(t, w.made, 4)
	got := w.queue.Results[w.queue.Filed[0].ID]
	assert.Equal(t, 3, got.Sent)
	assert.Equal(t, 5, got.Of)
	assert.Equal(t, "call 4 of 5, addMembers on acme-mailing, failed: the upstream answered 422", got.Error, "the request says the count itself")
}

const growing = `NEEDS_ANSWERS = True

def main():
    ids = []
    for i in range(run.params["pages"]):
        res = platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"after": ids[-1:], "members": list(range(500))}})
        ids.append(res["body"].get("id"))
    print("ids", ids)
`

func pages(r *script.Run, n int) *script.Run {
	r.Params = map[string]any{"pages": int64(n)}
	return r
}

// TestNeedsAnswers measures the run with nothing written, and on approval runs
// it again up to what was approved. A list that grew stops there and files a
// request for the rest.
func TestNeedsAnswers(t *testing.T) {
	w := newWorld(t)
	w.margin = 10
	res := w.run(pages(first(), 5), growing)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Empty(t, w.made)
	assert.NotContains(t, res.Log, "ids", "what the measured run printed is not the run's")
	in := w.queue.Filed[0]
	assert.Equal(t, approval.PlanRerun, in.Plan.Mode)
	assert.Equal(t, 5, in.Plan.Calls)
	assert.Equal(t, 5, in.Plan.MaxCalls, "10% of 5 calls is under one")
	assert.Equal(t, 2750, in.Plan.MaxItems)

	res = w.run(pages(approvedRun(), 7), growing)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.made, 5, "past what was approved nothing is sent")
	assert.Contains(t, w.made[4], `"after":[4]`, "each call is built from the last one's answer")
	require.Len(t, w.queue.Filed, 2)
	next := w.queue.Filed[1]
	assert.Equal(t, 2, next.Plan.Calls)
	assert.Equal(t, approval.PlanExact, next.Plan.Mode, "what is left is sent as it was recorded, never run again")
	assert.Equal(t, []string{"lead@example.com"}, next.Approvers)
	got := w.queue.Results[in.ID]
	assert.Equal(t, 5, got.Sent)
	assert.Equal(t, next.ID, got.NextRequestID)
	assert.True(t, w.store.Plans[in.ID].Ended)
	assert.False(t, w.store.Plans[next.ID].Ended)
}

// TestTheSmallestMargin gives a run two policies plan no more room than the
// stricter one does, whichever is asked first.
func TestTheSmallestMargin(t *testing.T) {
	const source = `NEEDS_ANSWERS = True

def main():
    for connection in ["acme-mailing", "acme-events"]:
        platform.call("api_invoke_endpoint", {"connection": connection, "body": {"members": list(range(1000))}})
`
	for name, margins := range map[string]map[string]int{
		"the stricter asked last":  {"acme-mailing": 50, "acme-events": 10},
		"the stricter asked first": {"acme-mailing": 10, "acme-events": 50},
		"one allows none":          {"acme-mailing": 50, "acme-events": 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.margins = margins
			require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
			room := min(margins["acme-mailing"], margins["acme-events"])
			assert.Equal(t, 2000+20*room, w.queue.Filed[0].Plan.MaxItems)
		})
	}
}

// TestNeedsAnswersUnderTheLimit runs again for real in the same run.
func TestNeedsAnswersUnderTheLimit(t *testing.T) {
	w := newWorld(t)
	res := w.run(pages(first(), 2), growing)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.made, 2)
	assert.Empty(t, w.queue.Filed)
	assert.Contains(t, res.Log, "ids [1, 2]")
}

// TestNeedsAnswersWithNothingPlanned leaves a script no planning policy
// touches to the policies that decide its calls.
func TestNeedsAnswersWithNothingPlanned(t *testing.T) {
	w := newWorld(t)
	w.plans = false
	res := w.run(pages(first(), 4), growing)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.made, 4)
	assert.Empty(t, w.queue.Filed)
	w = newWorld(t)
	res = w.run(pages(first(), 0), growing)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Contains(t, res.Log, "ids []")
}

// TestNotKept is a connection that does not keep what callers send: counts
// alone are stored, and approving runs the script again.
func TestNotKept(t *testing.T) {
	for name, tt := range map[string]struct {
		set func(*world)
		why string
	}{
		"the connection keeps nothing": {func(w *world) { w.kept = false }, "acme-mailing does not keep what callers send"},
		"no key":                       {func(w *world) { w.seal(false) }, planstore.NoKey},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tt.set(w)
			require.Equal(t, runwait.StatusWaiting, w.run(first(), addMembers(1500)).Status)
			in := w.queue.Filed[0]
			assert.Equal(t, approval.PlanRerun, in.Plan.Mode)
			assert.False(t, in.Plan.Kept)
			assert.Equal(t, tt.why, in.Plan.NotKept)
			assert.Empty(t, w.store.Plans[in.ID].Sealed)
			_, err := w.keeper.Call(context.Background(), in.ID, 1)
			require.ErrorIs(t, err, approval.ErrPlanNotKept)

			res := w.run(approvedRun(), addMembers(1500))
			require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
			assert.Len(t, w.made, 3)

			w.store.Plans = map[string]*planstore.Plan{}
			w.run(first(), addMembers(1500))
			w.made = nil
			res = w.run(approvedRun(), addMembers(2500))
			assert.Equal(t, script.RunStatusFailed, res.Status, "what is left cannot be kept, so it cannot wait")
			assert.Contains(t, res.Error, "what is left cannot wait for one")
			assert.Len(t, w.made, 3)
		})
	}
}

// TestWritesBeforeThePlan refuses to run a script again once it has written.
func TestWritesBeforeThePlan(t *testing.T) {
	w := newWorld(t)
	w.kept = false
	res := w.run(first(), `def main():
    platform.call("memory_capture", {"content": "began"})
`+strings.TrimPrefix(addMembers(1500), "def main():\n"))
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "the run had made 1 write before its writes were planned")
	assert.Contains(t, res.Error, "NEEDS_ANSWERS = True")
	assert.Len(t, w.made, 1)
}

// TestADeniedCall answers the script as any refusal does, and is not planned.
func TestADeniedCall(t *testing.T) {
	w := newWorld(t)
	w.deny = "not on Sundays"
	res := w.run(first(), addMembers(500))
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "not on Sundays")
	assert.Empty(t, w.made)
}

// TestAnAnswerIsRead says what to do about a script that reads what a planned
// write answered.
func TestAnAnswerIsRead(t *testing.T) {
	w := newWorld(t)
	res := w.run(first(), `def main():
    platform.checkpoint({"through": "09:00"})
    res = platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": [1]}})
    print(res["body"]["id"])
`)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "set NEEDS_ANSWERS = True at its top")
	assert.Nil(t, res.Checkpoint, "a checkpoint made while writes were held counts work that was not done")
	assert.Empty(t, w.made)
}

const withFiles = `def main():
    f = platform.export("report", rows=[{"n": 1}, {"n": 2}], format="csv")
    platform.publish_data("latest", {"n": 2})
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
    f = platform.export("after", rows=[{"n": 3}], format="csv")
    platform.call("notify", {"message": "report " + f["asset_id"]})
    platform.save_state({"last": f["asset_id"]})
`

// TestFiles holds the files a run writes after its first planned call, and
// names them for real once they are written.
func TestFiles(t *testing.T) {
	w := newWorld(t)
	res := w.run(first(), withFiles)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.files, 2, "what the run wrote before a policy planned it stays written")
	assert.Nil(t, res.State, "the state waits with the plan")
	assert.Equal(t, 2, res.Metrics.Exports, "a file that waits is not among those written")
	in := w.queue.Filed[0]
	kinds := map[string]int{}
	for _, g := range in.Plan.Groups {
		kinds[g.Kind] = g.Calls
	}
	assert.Equal(t, map[string]int{"call": 1, "output": 1, "message": 1, "state": 1}, kinds)
	call, err := w.keeper.Call(context.Background(), in.ID, 2)
	require.NoError(t, err)
	assert.Equal(t, "output", call.Kind)
	assert.Equal(t, "n\n3\n", strings.ReplaceAll(call.Arguments, "\r", ""))

	res = w.run(approvedRun(), withFiles)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []string{"report=n\n1\n2\n", `latest<map[n:2]`, "after=n\n3\n"}, w.files)
	assert.Contains(t, w.made[1], "report asset_after")
	require.NotNil(t, res.State)
	raw, err := json.Marshal(res.State)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "asset_after")
	assert.NotContains(t, string(raw), "planned-")
}

// TestFilesUnderTheLimit writes a held file in the run that held it.
func TestFilesUnderTheLimit(t *testing.T) {
	w := newWorld(t)
	w.limit = 5000
	res := w.run(first(), withFiles)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.files, 3)
	assert.Equal(t, 3, res.Metrics.Exports)
	raw, err := json.Marshal(res.State)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "asset_after")
}

// TestTheStateMovedOn refuses to send a plan whose state another run has
// changed since.
func TestTheStateMovedOn(t *testing.T) {
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(first(), withFiles).Status)
	w.store.Revision, w.made = 4, nil
	res := w.run(approvedRun(), withFiles)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "saved state changed while the plan waited")
	assert.Empty(t, w.made)

	// A script that only makes a checkpoint has state to move on from too.
	source := addMembers(1500) + "    platform.checkpoint({\"through\": \"09:00\"})\n"
	w = newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
	w.store.Revision = 4
	res = w.run(approvedRun(), source)
	assert.Contains(t, res.Error, "saved state changed while the plan waited")
	assert.Empty(t, w.made)
}

// TestInterrupted never sends a call twice.
func TestInterrupted(t *testing.T) {
	for name, tt := range map[string]struct {
		source        string
		sending, sent int
		want          string
		made          int
	}{
		"between two calls goes on":    {addMembers(2500), 3, 3, "", 2},
		"within a call stops":          {addMembers(2500), 4, 3, "it may or may not have gone out", 0},
		"after a file others name":     {withFiles, 2, 2, "names a file it wrote before that", 0},
		"a script that runs again":     {growing, 1, 1, "is not run again", 0},
		"a call that was not finished": {addMembers(2500), 1, 0, "while it made call 1 of the plan's 5, addMembers on acme-mailing", 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			require.Equal(t, runwait.StatusWaiting, w.run(pages(first(), 5), tt.source).Status)
			id := w.queue.Filed[0].ID
			w.store.Plans[id].Sending, w.store.Plans[id].Sent = tt.sending, tt.sent
			w.made = nil
			res := w.run(pages(approvedRun(), 5), tt.source)
			assert.Len(t, w.made, tt.made)
			if tt.want == "" {
				assert.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
				assert.Equal(t, 5, w.queue.Results[id].Sent)
				return
			}
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, tt.want)
		})
	}
}

// TestOnlyWhatWasApproved sends nothing that is not the approved plan.
func TestOnlyWhatWasApproved(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(w *world, r *planstore.Plan)
		want   string
	}{
		"not approved": {func(w *world, _ *planstore.Plan) { w.queue.Status = approval.StatusDenied }, "not approved"},
		"other calls": {func(_ *world, r *planstore.Plan) {
			r.Sealed, _ = plantest.Lock{}.SealBound(r.RequestID, `{"effects":[]}`)
		}, "changed after it was made"},
		"other hash":     {func(w *world, _ *planstore.Plan) { w.queue.Filed[0].SHA256 = "other" }, "not the one that was approved"},
		"another's seal": {func(_ *world, r *planstore.Plan) { r.Sealed, _ = plantest.Lock{}.SealBound("apr_other", `{}`) }, "could not be opened"},
		"more allowed":   {func(_ *world, r *planstore.Plan) { r.Limits.Groups[0].Calls = 99 }, "changed after it was made"},
		"already ended":  {func(_ *world, r *planstore.Plan) { r.Ended = true }, "no longer kept"},
		"no key now":     {func(w *world, _ *planstore.Plan) { w.seal(false) }, planstore.NoKey},
		"nothing held":   {func(_ *world, r *planstore.Plan) { r.Sealed = "" }, "changed after it was made"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			require.Equal(t, runwait.StatusWaiting, w.run(first(), addMembers(1500)).Status)
			tt.change(w, w.store.Plans[w.queue.Filed[0].ID])
			res := w.run(approvedRun(), addMembers(1500))
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, tt.want)
			assert.Empty(t, w.made)
		})
	}
}

// TestAPolicyTheApprovalDidNotAnswer holds what is left for its own request.
func TestAPolicyTheApprovalDidNotAnswer(t *testing.T) {
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(first(), addMembers(2500)).Status)
	w.policy = "a-newer-limit"
	res := w.run(approvedRun(), addMembers(2500))
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.made, 2, "the newer policy allows 1,000 items")
	require.Len(t, w.queue.Filed, 2)
	assert.Equal(t, 3, w.queue.Filed[1].Plan.Calls)
	assert.Equal(t, "a-newer-limit", w.queue.Filed[1].Handlers[0].ID)
	assert.Equal(t, 2, w.queue.Results[w.queue.Filed[0].ID].Sent)
}

// TestFilingFails leaves the run failed with nothing sent.
func TestFilingFails(t *testing.T) {
	for name, set := range map[string]func(*world){
		"the store":    func(w *world) { w.store.SaveErr = errors.New("down") },
		"the approval": func(w *world) { w.queue.Err = errors.New("no owner") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			set(w)
			res := w.run(first(), addMembers(2500))
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Equal(t, runstate.CausePlatform, res.Cause)
			assert.Contains(t, res.Error, "could not be filed for approval, and nothing it planned was sent")
			assert.Empty(t, w.made)
			for _, r := range w.store.Plans {
				assert.Empty(t, r.Sealed)
			}
		})
	}
}

// TestTooMuchToHold counts a run too large to keep, and runs it again.
func TestTooMuchToHold(t *testing.T) {
	w := newWorld(t)
	w.limit = 10
	res := w.run(first(), `def main():
    big = "x" * (1 << 20)
    for i in range(34):
        platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": [big]}})
`)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	in := w.queue.Filed[0]
	assert.Equal(t, 34, in.Plan.Calls)
	assert.Equal(t, approval.PlanRerun, in.Plan.Mode)
	assert.Contains(t, in.Plan.NotKept, "over 32 MB together")
}

// TestBegin plans only a run a policy may plan.
func TestBegin(t *testing.T) {
	w := newWorld(t)
	v := &script.Version{}
	assert.NotNil(t, w.m.Begin(first(), nil, v))
	w.m.PlansWhile(func() bool { return false })
	assert.Nil(t, w.m.Begin(first(), nil, v), "no policy plans runs")
	assert.NotNil(t, w.m.Begin(approvedRun(), nil, v), "an approved plan is sent whatever the policies say now")
	watch := first()
	watch.Trigger = runstate.TriggerWatch
	w.m.PlansWhile(func() bool { return true })
	assert.Nil(t, w.m.Begin(watch, nil, v), "a watch's run holds a call only an administrator reads")
	var none *Manager
	assert.Nil(t, none.Begin(first(), nil, v))
	none.PlansWhile(nil)
	none.Start(context.Background())
	none.Stop()
	w.m.Start(context.Background())
	w.m.Stop()
	assert.Nil(t, New(nil, nil))

	var off *Pass
	ctx := context.Background()
	assert.Equal(t, ctx, off.In(ctx))
	assert.False(t, off.Unrecorded())
	off.Finish(ctx, nil)
}

// appDB is one application database connection, named acme-app.
type appDB struct{ scriptsession.AppDBRunner }

func (appDB) ServesConnection(_ context.Context, name string) bool { return name == "acme-app" }

func withDatabase(t *testing.T) {
	t.Helper()
	scriptsession.InstallAppDB(scriptsession.AppDB{Runner: func() scriptsession.AppDBRunner { return appDB{} }})
	t.Cleanup(func() { scriptsession.InstallAppDB(scriptsession.AppDB{}) })
}

const planThenDatabase = `def write(tx):
    tx.execute("INSERT INTO sent VALUES (1)")
    return 1

def read(tx):
    return tx.query("SELECT 1")

def main():
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
`

// TestDatabase holds statements on an application database with the rest.
func TestDatabase(t *testing.T) {
	withDatabase(t)
	for name, tt := range map[string]struct {
		body string
		want string
		held []string
	}{
		"a statement": {`    platform.execute("INSERT INTO sent VALUES (:n)", "acme-app", {"n": 2})` + "\n", "", []string{"appdb.execute INSERT INTO sent VALUES ($1)"}},
		"a read":      {`    platform.query("SELECT 1", "acme-app")` + "\n", "", nil},
		"a writing transaction": {
			`    platform.transaction("acme-app", write)` + "\n", "cannot open a transaction that may write", nil,
		},
		"a read-only transaction": {`    platform.transaction("acme-app", read, read_only=True)` + "\n", "", nil},
		"several at once": {
			`    platform.batch("acme-app", [{"sql": "INSERT INTO sent VALUES (1)"}, {"sql": "INSERT INTO sent VALUES (2)"}])` + "\n", "", []string{"appdb.batch <nil>"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			res := w.run(first(), planThenDatabase+tt.body)
			if tt.want != "" {
				assert.Equal(t, script.RunStatusFailed, res.Status)
				assert.Contains(t, res.Error, tt.want)
				return
			}
			require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
			for _, sql := range w.statements {
				assert.NotContains(t, sql, "INSERT", "nothing is written before the approval")
			}
			w.statements = nil
			res = w.run(approvedRun(), planThenDatabase+tt.body)
			require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
			assert.Equal(t, tt.held, w.statements)
		})
	}
}

// TestDatabaseMeasured makes a measured run's writes in a transaction and
// rolls it back, so what the script reads after them is what it wrote.
func TestDatabaseMeasured(t *testing.T) {
	withDatabase(t)
	source := "NEEDS_ANSWERS = True\n" + planThenDatabase + `    platform.transaction("acme-app", write)` + "\n"
	w := newWorld(t)
	res := w.run(first(), source)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, []string{"appdb.begin <nil>", "appdb.tx_execute INSERT INTO sent VALUES (1)", "appdb.rollback <nil>"}, w.statements)
	w.statements = nil
	res = w.run(approvedRun(), source)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []string{"appdb.begin <nil>", "appdb.tx_execute INSERT INTO sent VALUES (1)", "appdb.commit <nil>"}, w.statements)
}

// TestATransactionOpenWhenPlanned refuses to plan a run in the middle of a
// transaction: what it wrote cannot wait.
func TestATransactionOpenWhenPlanned(t *testing.T) {
	withDatabase(t)
	res := newWorld(t).run(first(), `def send(tx):
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": [1]}})

def main():
    platform.transaction("acme-app", send)
`)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "a transaction is open on acme-app")
	assert.Contains(t, res.Error, "NEEDS_ANSWERS = True")
}

// tokenCalls answers a script's secret members.
type tokenCalls struct{ calls []string }

func (c *tokenCalls) CallTool(_ context.Context, name string, args map[string]any) (map[string]any, error) {
	c.calls = append(c.calls, name)
	return map[string]any{"name": "app/acme/" + fmt.Sprint(args["name"]), "for_person": false, "exists": false, "set": true}, nil
}

// TestSecrets keeps a secret a script stores out of every plan.
func TestSecrets(t *testing.T) {
	const store = `    print("stored", platform.secret_put("session", "s3cret-value")["name"])
`
	w := newWorld(t)
	w.tokens = &tokenCalls{}
	res := w.run(first(), addMembers(1500)+store)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "a planned run cannot change a stored secret")
	assert.Empty(t, w.tokens.calls)

	w = newWorld(t)
	w.tokens = &tokenCalls{}
	res = w.run(first(), addMembers(1500)+"    platform.secret_delete(\"session\")\n")
	assert.Contains(t, res.Error, "a planned run cannot change a stored secret")
	assert.Empty(t, w.tokens.calls, "a planned run deletes none either")

	w = newWorld(t)
	w.tokens = &tokenCalls{}
	source := "NEEDS_ANSWERS = True\n" + addMembers(1500) + store
	require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
	assert.Equal(t, []string{"platform.secret_exists"}, w.tokens.calls, "a measured run stores nothing")
	text, err := plantest.Lock{}.OpenBound(w.queue.Filed[0].ID, w.store.Plans[w.queue.Filed[0].ID].Sealed)
	require.NoError(t, err)
	assert.NotContains(t, text, "s3cret-value")
	w.tokens.calls = nil
	res = w.run(approvedRun(), source)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []string{"platform.secret_put"}, w.tokens.calls)
	assert.Contains(t, res.Log, "stored app/acme/session")

	w = newWorld(t)
	w.tokens, w.plans = &tokenCalls{}, false
	res = w.run(first(), addMembers(500)+store)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []string{"platform.secret_put"}, w.tokens.calls)
}

// files finds stored files by their reference.
type files map[string]int

func (f files) Find(_ context.Context, ref string, _ storedfile.Want) (*storedfile.File, error) {
	v, ok := f[ref]
	if !ok {
		return nil, storedfile.ErrNotFound
	}
	return &storedfile.File{Version: v}, nil
}

// TestStoredFiles pins the version of each file a call names.
func TestStoredFiles(t *testing.T) {
	const source = `def main():
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body_ref": "mcp:asset:a1"})
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200)), "file": {"content_ref": "mcp:resource:r1"}}})
`
	w := newWorld(t)
	w.m.files = files{"mcp:asset:a1": 3, "mcp:resource:r1": 8}
	require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
	for n, want := range []map[string]int{{"mcp:asset:a1": 3}, {"mcp:resource:r1": 8}} {
		call, err := w.keeper.Call(context.Background(), w.queue.Filed[0].ID, n+1)
		require.NoError(t, err)
		assert.Equal(t, want, call.Files)
	}
	_, err := w.keeper.Call(context.Background(), w.queue.Filed[0].ID, 3)
	require.ErrorIs(t, err, approval.ErrNoPlanCall)
	_, err = w.keeper.Call(context.Background(), "apr_other", 1)
	require.ErrorIs(t, err, approval.ErrPlanNotKept)

	// Both files are saved again while the plan waits, and it is sent as it was.
	w.m.files = files{"mcp:asset:a1": 4, "mcp:resource:r1": 9}
	require.Equal(t, script.RunStatusSucceeded, w.run(approvedRun(), source).Status)
	assert.Equal(t, []map[string]int{{"mcp:asset:a1": 3}, {"mcp:resource:r1": 8}}, w.versions)

	w = newWorld(t)
	w.m.files = files{}
	res := w.run(first(), source)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "mcp:asset:a1")
}
