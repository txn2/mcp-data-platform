package scriptplan

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestADeliveredFile holds a file whose delivery to a bucket is the call a
// policy plans, and delivers it once approved.
func TestADeliveredFile(t *testing.T) {
	const source = `def main():
    for i in range(3):
        f = platform.export("part-%d" % i, rows=[{"n": i}], format="csv", destination="drops")
        print(f["key"])
`
	w := newWorld(t)
	w.limit = 2
	res := w.run(first(), source)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Empty(t, w.made)
	assert.Empty(t, w.counted)
	require.Len(t, w.queue.Filed, 1)
	assert.Equal(t, "output", w.queue.Filed[0].Plan.Groups[0].Kind)
	assert.Zero(t, res.Metrics.Exports)

	res = w.run(approvedRun(), source)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.made, 3)
	assert.Equal(t, 3, res.Metrics.Exports)

	w = newWorld(t)
	res = w.run(first(), source)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.made, 3, "under the limit each is delivered in the same run")
	assert.Empty(t, w.queue.Filed)
}

const everyKind = `NEEDS_ANSWERS = True

def write(tx):
    tx.execute("INSERT INTO sent VALUES (1)")

def main():
    n = run.params["n"]
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
    for i in range(n):
        platform.export("report-%d" % i, rows=[{"n": i}], format="csv")
        platform.publish_data("latest-%d" % i, {"n": i})
        platform.export("shared-%d" % i, rows="hello", format="markdown", destination="resources", key="notes/shared-%d.md" % i, scope="global")
        platform.execute("INSERT INTO sent VALUES (2)", "acme-app")
    platform.save_state({"n": n})
`

// TestARunHeldToItsPlan makes files and statements up to what was planned, and
// holds the rest.
func TestARunHeldToItsPlan(t *testing.T) {
	withDatabase(t)
	w := newWorld(t)
	run := func(r *script.Run, n int) *script.Run {
		r.Params = map[string]any{"n": int64(n)}
		return r
	}
	res := w.run(run(first(), 1), everyKind)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Empty(t, w.files)
	kinds := map[string]int{}
	for _, g := range w.queue.Filed[0].Plan.Groups {
		kinds[g.Kind+" "+g.Operation] = g.Calls
	}
	assert.Equal(t, map[string]int{
		"call addMembers": 1, "output report-0": 1, "output latest-0": 1, "output shared-0": 1, "database execute": 1, "state save_state": 1,
	}, kinds)

	res = w.run(run(approvedRun(), 1), everyKind)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, []string{"report-0=n\n0\n", "latest-0<map[n:0]", "shared-0@global"}, w.files)
	assert.Equal(t, []string{"appdb.execute INSERT INTO sent VALUES (2)"}, w.statements)

	w = newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(run(first(), 1), everyKind).Status)
	res = w.run(run(approvedRun(), 2), everyKind)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.files, 3, "the second round is past what was planned")
	assert.Nil(t, res.State, "the state is saved by the run that sends the rest")
	require.Len(t, w.queue.Filed, 2)
	assert.Len(t, w.queue.Filed[1].Plan.Groups, 5, "three files, a statement and the state wait")

	// What waits is sent as it was recorded.
	r := run(approvedRun(), 9)
	r.ID, r.ContinuesRunID = "sr_3", "sr_2"
	res = w.run(r, everyKind)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Len(t, w.files, 6)
	assert.Len(t, w.statements, 2)
	require.NotNil(t, res.State)
}

// TestARunThatFailsPastItsPlan says how much it had sent.
func TestARunThatFailsPastItsPlan(t *testing.T) {
	const source = `NEEDS_ANSWERS = True

def main():
    for i in range(run.params["pages"]):
        platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(600))}})
    if run.params["pages"] > 2:
        fail("no more")
`
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(pages(first(), 2), source).Status)
	res := w.run(pages(approvedRun(), 3), source)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "no more")
	assert.Contains(t, res.Error, "after it had sent 2 calls, and planning what is left failed")
	assert.Len(t, w.made, 2)
}

// TestReadsOfOtherTools does not count a proxied tool that says it only reads
// as a write.
func TestReadsOfOtherTools(t *testing.T) {
	w := newWorld(t)
	w.readOnly = "vendor__lookup"
	res := w.run(first(), `def main():
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
    platform.call("vendor__lookup", {"q": "a"})
    platform.call("vendor__update", {"q": "a"})
    platform.call("graphql_query", {"connection": "acme-graph", "query": "mutation { a }"})
`)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.made, 1, "the lookup ran")
	assert.Len(t, w.queue.Filed[0].Plan.Groups, 3)
}

type plainCaller struct{}

func (plainCaller) CallTool(context.Context, string, map[string]any) (map[string]any, error) {
	return map[string]any{}, nil
}

type plainExporter struct{ scriptrun.Exporter }

// TestIn carries the pass to the calls the run's session makes.
func TestIn(t *testing.T) {
	w := newWorld(t)
	p := w.m.Begin(first(), nil, &script.Version{})
	assert.NotEqual(t, context.Background(), p.In(context.Background()))
	var _ callrun.Planner = p
}

// TestTheStoreIsDown fails a run whose plan cannot be read, and leaves the
// rest to the next sweep.
func TestTheStoreIsDown(t *testing.T) {
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(first(), addMembers(1500)).Status)
	w.store.Down = errors.New("the database is away")
	res := w.run(approvedRun(), addMembers(1500))
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "the database is away")
	assert.Empty(t, w.made)
	require.Error(t, w.keeper.Sweep(context.Background()))
	w.keeper.Settle(context.Background(), "apr_1")
	_, err := w.keeper.Call(context.Background(), "apr_1", 1)
	require.ErrorIs(t, err, w.store.Down)
	w.keeper.Conclude(context.Background(), "apr_1", approval.PlanResult{})
}

// TestWhatGoesPastAPass keeps what a stopped send was stopped by, and asks a
// session that says nothing of its tools nothing.
func TestWhatGoesPastAPass(t *testing.T) {
	cause := errors.New("cause")
	require.ErrorIs(t, &stoppedError{err: cause, msg: "stopped"}, cause)
	c := &caller{p: &Pass{reads: map[string]bool{}}, next: plainCaller{}}
	_, known := c.DeclaresReadOnly(context.Background(), "x")
	assert.False(t, known)
	x := &exporter{next: plainExporter{}}
	x.RecordToolOutput(context.Background(), script.RunOutput{})
}

// TestHowADatabaseCallWrites tells a statement of its own from one in a
// transaction.
func TestHowADatabaseCallWrites(t *testing.T) {
	op, inTx := databaseWrite(scriptsession.AppDBMaintain, nil)
	assert.Equal(t, "maintain", op)
	assert.False(t, inTx)
	op, inTx = databaseWrite(scriptsession.AppDBTxBatch, nil)
	assert.Equal(t, "batch", op)
	assert.True(t, inTx)
	op, inTx = databaseWrite(scriptsession.AppDBCopyIn, map[string]any{"transaction": "tx1"})
	assert.Equal(t, "copy_in", op)
	assert.True(t, inTx)
}

// TestACallThatCannotBeRead is refused rather than recorded or sent.
func TestACallThatCannotBeRead(t *testing.T) {
	_, err := (&Pass{}).statement(scriptsession.AppDBExecute, "execute", map[string]any{"f": func() {}})
	require.Error(t, err)
	p := &Pass{sent: sendState{names: planbody.Names{}}}
	_, err = p.make(t.Context(), &planbody.Effect{Kind: planbody.KindCall, Args: json.RawMessage("{")})
	require.Error(t, err)
}
