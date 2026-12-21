package planstore_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/plantest"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestNew needs a database to keep a plan in and a queue to ask in.
func TestNew(t *testing.T) {
	q := plantest.NewQueue()
	assert.Nil(t, planstore.New(nil, q, plantest.Lock{}))
	assert.Nil(t, planstore.New(&sql.DB{}, nil, plantest.Lock{}))
	assert.True(t, planstore.New(&sql.DB{}, q, plantest.Lock{}).Seals())
	assert.False(t, planstore.New(&sql.DB{}, q, nil).Seals())
	var none *planstore.Keeper
	_, err := none.Call(t.Context(), "apr_1", 1)
	require.ErrorIs(t, err, approval.ErrPlanNotKept)
	none.Settle(t.Context(), "apr_1")
	none.Start(t.Context())
	none.Stop()
}

// TestSweep moves on what nothing else did.
func TestSweep(t *testing.T) {
	k, store, queue := plantest.NewKeeper(plantest.Lock{})
	store.Open, store.Orphans = []string{"apr_1"}, []string{"apr_2"}
	store.Over = []planstore.Swept{{RequestID: "apr_3", RunID: "sr_9", Sent: 2, Calls: 5, Err: "the version was withdrawn"}}
	require.NoError(t, k.Sweep(context.Background()))
	assert.Equal(t, 1, queue.Expired)
	assert.Equal(t, []string{"apr_1"}, store.Settled)
	assert.Equal(t, []string{"apr_2"}, queue.Withdrawn)
	assert.Equal(t, approval.PlanResult{RunID: "sr_9", Sent: 2, Of: 5, Error: "the version was withdrawn"}, queue.Results["apr_3"])

	store.Down = errors.New("the database is away")
	require.ErrorIs(t, k.Sweep(context.Background()), store.Down)
	queue.Err = errors.New("the queue is away")
	k.Conclude(context.Background(), "apr_3", approval.PlanResult{})
	k.Start(context.Background())
	k.Start(context.Background())
	k.Stop()
	k.Stop()
}

// filedPlan is a plan filed with a keeper, and the id of its request.
type filedPlan struct {
	keeper *planstore.Keeper
	store  *plantest.Store
	queue  *plantest.Queue
	id     string
}

// filed is one plan of two calls.
func filed(t *testing.T, kept bool) filedPlan {
	t.Helper()
	k, store, queue := plantest.NewKeeper(plantest.Lock{})
	body := &planbody.Payload{Effects: []planbody.Effect{
		{Kind: planbody.KindCall, Operation: "addMembers", Connection: "acme-mailing", Items: 500, Args: []byte(`{"n":1}`)},
		{Kind: planbody.KindCall, Operation: "addMembers", Connection: "acme-mailing", Items: 600, Args: []byte(`{"n":2}`)},
	}}
	plan := approval.Plan{Mode: approval.PlanExact, Kept: kept, Calls: 2, Items: 1100}
	if !kept {
		plan.Mode = approval.PlanRerun
	}
	id, err := k.Submit(t.Context(), planbody.Limits{Groups: body.Tally()}, body, approval.SubmitPlan{
		RunID: "sr_1", Plan: plan, Handlers: []approval.HandlerAsk{{ID: "h1"}},
	})
	require.NoError(t, err)
	return filedPlan{keeper: k, store: store, queue: queue, id: id}
}

var sends = &script.Run{ID: "sr_2", ContinuesRunID: "sr_1"}

// TestAPlanIsOpenedOnce the request it was filed under is approved, and shown
// a call at a time to whoever may read that request.
func TestAPlanIsOpenedOnce(t *testing.T) {
	f := filed(t, true)
	k, store, queue, id := f.keeper, f.store, f.queue, f.id
	call, err := k.Call(t.Context(), id, 2)
	require.NoError(t, err)
	assert.Equal(t, 600, call.Items)
	assert.Equal(t, 2, call.Of)
	assert.JSONEq(t, `{"n":2}`, call.Arguments)
	for _, n := range []int{0, 3} {
		_, err = k.Call(t.Context(), id, n)
		require.ErrorIs(t, err, approval.ErrNoPlanCall)
	}
	_, err = k.Call(t.Context(), "apr_other", 1)
	require.ErrorIs(t, err, approval.ErrPlanNotKept)

	a, err := k.Open(t.Context(), sends)
	require.NoError(t, err)
	assert.Len(t, a.Payload.Effects, 2)
	assert.True(t, a.Covers([]approval.HandlerAsk{{ID: "h1"}}))
	assert.False(t, a.Covers([]approval.HandlerAsk{{ID: "h1"}, {ID: "h2"}}))
	assert.False(t, (*planstore.Approved)(nil).Covers(nil))
	assert.Empty(t, a.Interrupted())

	require.NoError(t, k.Mark(t.Context(), id, 2, 1))
	a, err = k.Open(t.Context(), sends)
	require.NoError(t, err)
	assert.Contains(t, a.Interrupted(), "call 2 of the plan's 2, addMembers on acme-mailing: it may or may not have gone out")
	require.NoError(t, k.Mark(t.Context(), id, 1, 1))
	a, err = k.Open(t.Context(), sends)
	require.NoError(t, err)
	assert.Empty(t, a.Interrupted(), "what is left can be sent")
	n, err := k.StateRevision(t.Context(), "script_1")
	require.NoError(t, err)
	assert.Zero(t, n)

	k.Conclude(t.Context(), id, approval.PlanResult{RunID: "sr_2", Sent: 2, Of: 2})
	assert.Empty(t, store.Plans[id].Sealed)
	assert.Equal(t, 2, queue.Results[id].Sent)
	_, err = k.Open(t.Context(), sends)
	require.ErrorIs(t, err, planstore.ErrNoPlan)
	_, err = k.Call(t.Context(), id, 1)
	require.ErrorIs(t, err, approval.ErrPlanNotKept)
}

// TestAPlanThatIsNotTheOneApproved is not opened.
func TestAPlanThatIsNotTheOneApproved(t *testing.T) {
	for want, change := range map[string]func(r *planstore.Plan, q *plantest.Queue){
		"is not approved":               func(_ *planstore.Plan, q *plantest.Queue) { q.Status = approval.StatusDenied },
		"changed after it was made":     func(r *planstore.Plan, _ *plantest.Queue) { r.Limits.Groups[0].Calls = 99 },
		"could not be opened with":      func(r *planstore.Plan, _ *plantest.Queue) { r.Sealed, _ = plantest.Lock{}.SealBound("apr_other", `{}`) },
		"not the one that was":          func(_ *planstore.Plan, q *plantest.Queue) { q.Filed[0].SHA256 = "other" },
		"reading the approval":          func(_ *planstore.Plan, q *plantest.Queue) { q.Filed[0].ID = "apr_other" },
		planstore.ErrNoPlan.Error():     func(r *planstore.Plan, _ *plantest.Queue) { r.Ended = true },
		"was changed after it was made": func(r *planstore.Plan, _ *plantest.Queue) { r.Sealed = "" },
	} {
		f := filed(t, true)
		change(f.store.Plans[f.id], f.queue)
		_, err := f.keeper.Open(t.Context(), sends)
		require.ErrorContains(t, err, want)
	}
	f := filed(t, true)
	store, queue, id := f.store, f.queue, f.id
	keyless := planstore.On(store, queue, plantest.Lock{Off: true})
	_, err := keyless.Call(t.Context(), id, 1)
	require.ErrorContains(t, err, planstore.NoKey)
	store.Down = errors.New("the database is away")
	_, err = keyless.Call(t.Context(), id, 1)
	require.ErrorIs(t, err, store.Down)
	_, err = keyless.Open(t.Context(), sends)
	require.ErrorIs(t, err, store.Down)
}

// TestAPlanThatIsNotKept holds counts and no call, and says what an earlier
// attempt had begun.
func TestAPlanThatIsNotKept(t *testing.T) {
	f := filed(t, false)
	k, store, id := f.keeper, f.store, f.id
	assert.Empty(t, store.Plans[id].Sealed)
	_, err := k.Call(t.Context(), id, 1)
	require.ErrorIs(t, err, approval.ErrPlanNotKept)
	require.NoError(t, k.Mark(t.Context(), id, 3, 2))
	a, err := k.Open(t.Context(), sends)
	require.NoError(t, err)
	assert.Empty(t, a.Payload.Effects)
	assert.Contains(t, a.Interrupted(), "after it had begun 3 writes, and is not run again")
}

// TestAPlanThatCannotBeFiled leaves nothing behind.
func TestAPlanThatCannotBeFiled(t *testing.T) {
	k, store, queue := plantest.NewKeeper(plantest.Lock{})
	in := approval.SubmitPlan{RunID: "sr_1", Plan: approval.Plan{Mode: approval.PlanExact, Kept: true}}
	queue.Err = errors.New("no owner")
	_, err := k.Submit(t.Context(), planbody.Limits{}, &planbody.Payload{}, in)
	require.ErrorIs(t, err, queue.Err)
	for _, r := range store.Plans {
		assert.Empty(t, r.Sealed)
		assert.True(t, r.Ended)
	}
	store.SaveErr = errors.New("the database is away")
	_, err = k.Submit(t.Context(), planbody.Limits{}, &planbody.Payload{}, in)
	require.ErrorIs(t, err, store.SaveErr)
	_, err = k.Submit(t.Context(), planbody.Limits{}, &planbody.Payload{Result: []byte("{")}, in)
	require.ErrorContains(t, err, "encoding the plan")
}

// TestWaitedOnPlan tells a run that goes on after its plan was approved from
// one that goes on after a file version was, which has nothing kept to send.
func TestWaitedOnPlan(t *testing.T) {
	k, store, _ := plantest.NewKeeper(plantest.Lock{})
	for subject, plan := range map[string]bool{approval.SubjectPlan: true, approval.SubjectFile: false} {
		store.Subject = subject
		got, err := k.WaitedOnPlan(t.Context(), sends)
		require.NoError(t, err)
		assert.Equal(t, plan, got, subject)
	}
	store.Down = errors.New("the database is away")
	_, err := k.WaitedOnPlan(t.Context(), sends)
	require.ErrorIs(t, err, store.Down)
}
