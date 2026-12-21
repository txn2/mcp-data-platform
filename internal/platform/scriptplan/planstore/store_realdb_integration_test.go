//go:build integration

package planstore_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/plantest"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// planned is a script with one run waiting on a filed plan.
type planned struct {
	db      *sql.DB
	runs    *scriptstore.Store
	queue   *approval.Service
	plans   *planstore.Keeper
	sc      *script.Script
	version *script.Version
}

func newPlanned(t *testing.T) *planned {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	runs := scriptstore.New(db)
	author := script.Author{Email: "owner@example.com"}
	sc := &script.Script{Name: "add-members", Source: "def main():\n    pass\n", OwnerEmail: "owner@example.com", Enabled: true}
	require.NoError(t, runs.Create(ctx, sc, author))
	v, err := runs.GetVersion(ctx, sc.ID, sc.Version)
	require.NoError(t, err)
	queue := &approval.Service{Store: approval.NewPostgresStore(db), Scripts: runs}
	plans := planstore.New(db, queue, plantest.Lock{})
	queue.Runs = plans
	return &planned{db: db, runs: runs, queue: queue, plans: plans, sc: sc, version: v}
}

// wait runs a run up to the plan it waits on, as the worker records it.
func (p *planned) wait(t *testing.T, id string) (request string) {
	t.Helper()
	ctx := context.Background()
	run := &script.Run{
		ID: id, ScriptID: p.sc.ID, VersionID: p.version.ID, Version: p.sc.Version, Trigger: script.TriggerTool,
		RequestedBy: "owner@example.com", Params: map[string]any{"list": "main"},
	}
	require.NoError(t, p.runs.Enqueue(ctx, run))
	claimed, err := p.runs.Claim(ctx, "worker-a", time.Minute, 3)
	require.NoError(t, err)
	require.Equal(t, id, claimed.ID)
	body := &planbody.Payload{Effects: []planbody.Effect{
		{Kind: planbody.KindCall, Tool: "api_invoke_endpoint", Operation: "addMembers", Connection: "acme-mailing", Items: 500, Args: []byte(`{"n":1}`)},
		{Kind: planbody.KindCall, Tool: "api_invoke_endpoint", Operation: "addMembers", Connection: "acme-mailing", Items: 600, Args: []byte(`{"n":2}`)},
	}}
	plan := approval.Plan{Mode: approval.PlanExact, Kept: true, Groups: body.Tally()}
	plan.Calls, plan.Items = body.Tally().Calls()
	request, err = p.plans.Submit(ctx, planbody.Limits{Groups: body.Tally()}, body, approval.SubmitPlan{
		ScriptID: p.sc.ID, Script: p.sc.Name, Version: claimed.Version, RunID: id, Connection: "acme-mailing", Plan: plan,
		Handlers:  []approval.HandlerAsk{{ID: "h1", Script: "list-limit", Summary: "1,100 items"}},
		Approvers: []string{"lead@example.com"}, RequesterEmail: p.sc.OwnerEmail,
	})
	require.NoError(t, err)
	res := script.RunResult{Status: runwait.StatusWaiting, RequestID: request}
	require.NoError(t, p.runs.Finish(ctx, claimed.Lease(), res))
	return request
}

func (p *planned) status(t *testing.T, id string) string {
	t.Helper()
	r, err := p.runs.GetRun(context.Background(), id)
	require.NoError(t, err)
	return r.Status
}

func (p *planned) kept(t *testing.T, request string) (kept, over bool) {
	t.Helper()
	require.NoError(t, p.db.QueryRow(`SELECT effects IS NOT NULL, ended_at IS NOT NULL FROM script_plans WHERE request_id = $1`, request).Scan(&kept, &over))
	return kept, over
}

var lead = approval.Actor{Email: "lead@example.com"}

// TestRealDB_AnApprovedPlanStartsOneRun moves a waiting run on once, whoever
// settles it, and the run it starts opens what was approved.
func TestRealDB_AnApprovedPlanStartsOneRun(t *testing.T) {
	p := newPlanned(t)
	ctx := context.Background()
	id := p.wait(t, "sr_one")
	req, err := p.queue.Get(ctx, lead, id)
	require.NoError(t, err, "an approver the policy named reads the request")
	assert.Equal(t, 2, req.Plan.Calls)
	assert.Equal(t, 1100, req.Plan.Items)
	call, err := p.plans.Call(ctx, id, 2)
	require.NoError(t, err)
	assert.Equal(t, 600, call.Items)

	_, err = p.queue.Decide(ctx, lead, id, approval.DecisionApprove, "fine")
	require.NoError(t, err)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { p.plans.Settle(ctx, id) })
	}
	wg.Wait()
	assert.Equal(t, runwait.StatusApproved, p.status(t, "sr_one"))
	next, err := p.runs.Claim(ctx, "worker-b", time.Minute, 3)
	require.NoError(t, err)
	require.NotNil(t, next)
	assert.Equal(t, runwait.TriggerApproval, next.Trigger)
	assert.Equal(t, "sr_one", next.ContinuesRunID)
	assert.Equal(t, map[string]any{"list": "main"}, next.Params)
	var n int
	require.NoError(t, p.db.QueryRow(`SELECT COUNT(*) FROM script_runs WHERE continues_run_id = 'sr_one'`).Scan(&n))
	assert.Equal(t, 1, n)

	a, err := p.plans.Open(ctx, next)
	require.NoError(t, err)
	assert.JSONEq(t, `{"n":2}`, string(a.Payload.Effects[1].Args))
	require.NoError(t, p.plans.Mark(ctx, id, 2, 1))
	a, err = p.plans.Open(ctx, next)
	require.NoError(t, err)
	assert.Contains(t, a.Interrupted(), "may or may not have gone out")

	// The run ends without saying what it sent: the sweep says it.
	require.NoError(t, p.runs.Finish(ctx, next.Lease(), script.RunResult{Status: script.RunStatusFailed, Error: "the worker stopped"}))
	require.NoError(t, p.plans.Sweep(ctx))
	kept, over := p.kept(t, id)
	assert.False(t, kept)
	assert.True(t, over)
	req, err = p.queue.Get(ctx, lead, id)
	require.NoError(t, err)
	require.NotNil(t, req.Plan.Result)
	assert.Equal(t, approval.PlanResult{RunID: next.ID, Sent: 1, Of: 2, Error: "the worker stopped"}, *req.Plan.Result)
	require.ErrorIs(t, p.plans.Mark(ctx, id, 2, 2), planstore.ErrNoPlan, "nothing is sent from a plan that has ended")
}

// TestRealDB_APlanThatEnds ends its run by what came of the request, and
// deletes what it held.
func TestRealDB_APlanThatEnds(t *testing.T) {
	p := newPlanned(t)
	ctx := context.Background()
	owner := approval.Actor{Email: "owner@example.com"}
	for name, tt := range map[string]struct {
		end  func(id string)
		want string
	}{
		"sr_declined": {func(id string) {
			_, err := p.queue.Decide(ctx, lead, id, approval.DecisionDeny, "not this week")
			require.NoError(t, err)
		}, runwait.StatusDeclined},
		"sr_withdrawn": {func(id string) {
			_, err := p.queue.Decide(ctx, owner, id, approval.DecisionWithdraw, "")
			require.NoError(t, err)
		}, runwait.StatusWithdrawn},
		"sr_expired": {func(id string) {
			_, err := p.db.Exec(`UPDATE approval_requests SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, id)
			require.NoError(t, err)
			require.NoError(t, p.plans.Sweep(ctx))
		}, runwait.StatusExpired},
	} {
		t.Run(name, func(t *testing.T) {
			id := p.wait(t, name)
			kept, _ := p.kept(t, id)
			assert.True(t, kept)
			tt.end(id)
			assert.Equal(t, tt.want, p.status(t, name))
			kept, over := p.kept(t, id)
			assert.False(t, kept)
			assert.True(t, over)
			_, err := p.plans.Call(ctx, id, 1)
			require.ErrorIs(t, err, approval.ErrPlanNotKept)
		})
	}
}

// TestRealDB_TheSweep settles what a stopped replica left, and withdraws a
// request whose run was canceled.
func TestRealDB_TheSweep(t *testing.T) {
	p := newPlanned(t)
	ctx := context.Background()
	id := p.wait(t, "sr_left")
	p.queue.Runs = nil // the replica that took the decision stopped there
	_, err := p.queue.Decide(ctx, lead, id, approval.DecisionApprove, "")
	require.NoError(t, err)
	assert.Equal(t, runwait.StatusWaiting, p.status(t, "sr_left"))
	require.NoError(t, p.plans.Sweep(ctx))
	assert.Equal(t, runwait.StatusApproved, p.status(t, "sr_left"))
	next, err := p.runs.Claim(ctx, "worker-b", time.Minute, 3)
	require.NoError(t, err)
	require.NoError(t, p.runs.Finish(ctx, next.Lease(), script.RunResult{Status: script.RunStatusSucceeded}))

	p.queue.Runs = p.plans
	id = p.wait(t, "sr_canceled")
	_, _, err = p.runs.CancelRun(ctx, "sr_canceled", "owner@example.com")
	require.NoError(t, err)
	_, err = p.db.Exec(`UPDATE approval_requests SET created_at = NOW() - INTERVAL '5 minutes' WHERE id = $1`, id)
	require.NoError(t, err)
	require.NoError(t, p.plans.Sweep(ctx))
	req, err := p.queue.Get(ctx, lead, id)
	require.NoError(t, err)
	assert.Equal(t, approval.StatusWithdrawn, req.Status)
	require.NoError(t, p.plans.Sweep(ctx))
	kept, _ := p.kept(t, id)
	assert.False(t, kept)

	// A plan whose request was never filed is deleted once it is old.
	require.NoError(t, planstore.NewStore(p.db).Save(ctx, &planstore.Plan{RequestID: "apr_lost", RunID: "sr_left", Mode: approval.PlanExact, Sealed: "x"}))
	require.NoError(t, p.plans.Sweep(ctx))
	kept, _ = p.kept(t, "apr_lost")
	assert.True(t, kept, "its request may be about to be filed")
	_, err = p.db.Exec(`UPDATE script_plans SET created_at = NOW() - INTERVAL '1 hour' WHERE request_id = 'apr_lost'`)
	require.NoError(t, err)
	require.NoError(t, p.plans.Sweep(ctx))
	kept, _ = p.kept(t, "apr_lost")
	assert.False(t, kept)
	_, err = planstore.NewStore(p.db).ByRequest(ctx, "apr_none")
	require.ErrorIs(t, err, planstore.ErrNoPlan)
}
