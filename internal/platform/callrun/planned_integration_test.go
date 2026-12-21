package callrun_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/plantest"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	itemsSrc = "def decide(call):\n    n = platform.count(call[\"user\"], \"1h\", call[\"items\"])\n    if n > 3:\n" +
		"        return platform.require_approval([\"ops-leads\"], \"%d items\" % n)\n    return platform.allow()\n"
	closedSrc = "def decide(_call):\n    return platform.deny(\"closed today\")\n"
	brokenSrc = "def decide(call):\n    fail(call[\"body\"][\"members\"][0])\n"

	// sendSrc reads, then sends six people two to a call.
	sendSrc = `def main():
    """Sends the people it read about."""
    platform.call("api_invoke_endpoint", {"connection": "billing-api", "method": "GET", "path": "/lists"})
    people = ["p%d@example.com" % i for i in range(6)]
    for i in range(0, 6, 2):
        platform.call("api_invoke_endpoint", {
            "connection": "billing-api", "method": "POST", "path": "/lists/7", "body": {"members": people[i:i + 2]},
        })
    platform.result("done")
`
)

// planned is a deployment whose policies plan runs, and its approvals queue.
type planned struct {
	*callrun.Fixture
	t     *testing.T
	m     *scriptplan.Manager
	queue *plantest.Queue
	store *plantest.Store
}

func newPlanned(t *testing.T, edit func(*callhandler.Handler), sources ...string) *planned {
	t.Helper()
	keeper, store, queue := plantest.NewKeeper(plantest.Lock{})
	p := &planned{t: t, m: scriptplan.New(keeper, nil), queue: queue, store: store}
	p.m.PlansWhile(func() bool { return true })
	p.Fixture = callrun.PolicyFixture(t, func(h *callhandler.Handler) {
		h.Plan, h.ItemsPath, h.Operations = true, "members", []string{"addSubscribers"}
		if edit != nil {
			edit(h)
		}
	}, sources...)
	return p
}

// run runs sendSrc as the worker does: a session of its own on the platform's
// server, opened with the run's planner.
func (p *planned) run(id, continues string) script.RunResult {
	p.t.Helper()
	r := &script.Run{ID: id, ScriptID: "script_1", Version: 1, Trigger: script.TriggerSchedule}
	if continues != "" {
		r.Trigger, r.ContinuesRunID = runwait.TriggerApproval, continues
	}
	pass := p.m.Begin(r, &script.Script{ID: "script_1", Name: "send", OwnerEmail: "jo@example.com"}, &script.Version{Source: sendSrc})
	session, done, err := scriptsession.Connect(pass.In(context.Background()), p.Server(), "a run")
	require.NoError(p.t, err)
	defer done()
	opts := scriptrun.RunLimits(scriptrun.PlatformLimits{})
	opts.Source, opts.Name, opts.RunID, opts.FireTime, opts.Caller = sendSrc, "send", id, time.Unix(1_700_000_000, 0), session
	res, err := pass.Run(context.Background(), opts, scriptrun.Run)
	out := script.RunResult{Status: script.RunStatusSucceeded}
	if err != nil {
		out.Status, out.Error = script.RunStatusFailed, err.Error()
	}
	if res != nil {
		out.Result = res.Return
	}
	pass.Finish(context.Background(), &out)
	return out
}

// TestAPlannedRunThroughTheServer runs a script through the MCP server, the
// handlers' layer and the planner together (#2438): its read goes out, its
// writes do not, each is on record as planned and not as made, one request
// covers them, and the approved run gives the tool the same arguments.
func TestAPlannedRunThroughTheServer(t *testing.T) {
	p := newPlanned(t, nil, itemsSrc)
	res := p.run("sr_1", "")
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	require.Len(t, p.Made(), 1, "only the read is made")
	require.Len(t, p.queue.Filed, 1)
	in := p.queue.Filed[0]
	assert.Equal(t, []approval.PlanGroup{{
		Kind: "call", Operation: "addSubscribers", Route: "POST /lists/7", Connection: "billing-api", Calls: 3, Items: 6,
	}}, in.Plan.Groups)
	assert.Equal(t, []string{"ops-leads"}, in.Approvers)
	assert.Equal(t, "6 items", in.Handlers[0].Summary)
	assert.Len(t, p.Released(), 3, "a call that was not made counts against nobody")
	planned := make([]string, 0, 4)
	for _, pc := range p.Seen()[len(p.Seen())-4:] {
		planned = append(planned, pc.Planned)
	}
	assert.Equal(t, []string{"", "addSubscribers", "addSubscribers", "addSubscribers"}, planned)

	res = p.run("sr_2", "sr_1")
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	made := p.Made()[1:]
	require.Len(t, made, 3)
	for i, raw := range made {
		want := fmt.Sprintf(`{"connection":"billing-api","method":"POST","path":"/lists/7","body":{"members":["p%d@example.com","p%d@example.com"]}}`, 2*i, 2*i+1)
		assert.JSONEq(t, want, raw)
	}
	assert.Equal(t, approval.PlanResult{RunID: "sr_2", Sent: 3, Of: 3}, p.queue.Results[in.ID])
	assert.JSONEq(t, `"done"`, string(res.Result))
	last := p.Seen()[len(p.Seen())-1]
	assert.Empty(t, last.Planned)
	require.Len(t, last.Handlers, 1, "the policy was asked again as the call was made")
}

// TestAPlannedRunUnderTheLimit is asked once and sent in the same run.
func TestAPlannedRunUnderTheLimit(t *testing.T) {
	p := newPlanned(t, nil, "def decide(_call):\n    return platform.allow()\n")
	res := p.run("sr_1", "")
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, p.Made(), 4)
	assert.Empty(t, p.queue.Filed)
}

// TestAPlannedRunIsDenied ends at a call a policy denies, whatever the others
// say of it, with nothing sent.
func TestAPlannedRunIsDenied(t *testing.T) {
	p := newPlanned(t, nil, itemsSrc, closedSrc)
	res := p.run("sr_1", "")
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "closed today")
	assert.Len(t, p.Made(), 1)
	assert.Empty(t, p.queue.Filed)
}

// TestAPlannedRunsBodiesAreNotStored: a policy that fails is held, and the
// record of its failure has none of what the call would have sent.
func TestAPlannedRunsBodiesAreNotStored(t *testing.T) {
	p := newPlanned(t, nil, brokenSrc)
	res := p.run("sr_1", "")
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	require.NotEmpty(t, p.Failures())
	kept, err := json.Marshal(p.Failures())
	require.NoError(t, err)
	filed, err := json.Marshal(p.queue.Filed)
	require.NoError(t, err)
	assert.NotRegexp(t, `p\d@`, string(kept)+string(filed))
}

// TestAConnectionThatKeepsNothingIsRunAgain: what the calls hold is not
// stored, so the approval runs the script up to what was approved, a policy's
// margin past it.
func TestAConnectionThatKeepsNothingIsRunAgain(t *testing.T) {
	p := newPlanned(t, func(h *callhandler.Handler) { h.PlanMargin = 50 }, itemsSrc)
	p.NotKept()
	res := p.run("sr_1", "")
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	plan := p.queue.Filed[0].Plan
	assert.Equal(t, approval.PlanRerun, plan.Mode)
	assert.False(t, plan.Kept)
	assert.Equal(t, []int{4, 9}, []int{plan.MaxCalls, plan.MaxItems})
	assert.Empty(t, p.store.Plans[p.queue.Filed[0].ID].Sealed)
	made := len(p.Made())
	res = p.run("sr_2", "sr_1")
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, p.Made(), made+4, "the read and the three writes, made again by the script")
}

// TestAPlannersWords are what a run is told of a write it may not make, and who
// may allow it, each once whatever its case.
func TestAPlannersWords(t *testing.T) {
	res := callrun.PlanError("plan_held", "it waits", "")
	assert.True(t, res.IsError)
	raw, err := json.Marshal(res)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "plan_held")
	assert.Contains(t, string(raw), "it waits")
	assert.Equal(t, []string{"ops-leads"}, callrun.MergeApprovers([]string{"ops-leads"}, nil))
	assert.Equal(t, []string{"ops-leads", "kim@example.com"}, callrun.MergeApprovers([]string{"ops-leads"}, []string{"OPS-Leads", "kim@example.com"}))
}

// TestAnOperationThePolicySaysOnlyReads is made as the script asks, planned
// run or not.
func TestAnOperationThePolicySaysOnlyReads(t *testing.T) {
	p := newPlanned(t, func(h *callhandler.Handler) { h.Writes = map[string]bool{"addSubscribers": false} }, itemsSrc)
	res := p.run("sr_1", "")
	assert.Equal(t, script.RunStatusFailed, res.Status, "each is decided on its own, and the second passes the limit")
	assert.Contains(t, res.Error, "4 items")
	assert.Empty(t, p.queue.Filed)
	assert.Len(t, p.Made(), 2)
}
