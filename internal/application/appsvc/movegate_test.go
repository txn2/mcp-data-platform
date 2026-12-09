package appsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// fakeMoves is a queue that approves the stamps it was told to and files
// every move it is handed.
type fakeMoves struct {
	approved map[string]bool
	filed    []Move
	reasons  []string
	err      error
}

func (f *fakeMoves) MoveApproved(_ context.Context, _, stamp string) bool { return f.approved[stamp] }

func (f *fakeMoves) FileMove(_ context.Context, _ application.Actor, m Move, reason string) (string, error) {
	f.filed, f.reasons = append(f.filed, m), append(f.reasons, reason)
	return "req_1", f.err
}

func waitingMove(t *testing.T, err error) Move {
	t.Helper()
	var wait *MoveWaitingError
	require.ErrorAs(t, err, &wait)
	require.ErrorIs(t, err, application.ErrApprovalRequired, "a surface that cannot ask a person still reads the refusal")
	return wait.Move
}

// TestAgentPromote_WaitsOnPerson is #2968: an agent's promote into an
// environment only people release into waits on the person with the move
// named exactly, goes ahead when the person accepted that key, and is not
// carried out on an answer to another move.
func TestAgentPromote_WaitsOnPerson(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	svc.MoveApprovals = moves
	_, err := svc.SetEnvironmentRules(ctx, admin, "shop", "prod", onlyPeople())
	require.NoError(t, err)
	_, err = svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)

	agent := admin
	agent.Agent = true
	_, err = svc.Promote(ctx, agent, "shop", "dev")
	m := waitingMove(t, err)
	assert.Equal(t, MovePromote, m.Action)
	assert.Equal(t, "dev", m.From)
	assert.Equal(t, "prod", m.Environment)
	assert.Equal(t, 1, m.Release)
	assert.Contains(t, m.Question(), "promote release 1 of application shop from dev to prod")

	other := agent
	other.Decided = MoveKeyPrefix + "another-move"
	_, err = svc.Promote(ctx, other, "shop", "dev")
	waitingMove(t, err)

	_, err = svc.Release(ctx, admin, "shop", "second")
	require.NoError(t, err)
	stale := agent
	stale.Decided = m.Key()
	_, err = svc.Promote(ctx, stale, "shop", "dev")
	again := waitingMove(t, err)
	assert.Equal(t, 2, again.Release, "dev runs release 2 now: the answer to promoting release 1 does not promote 2")

	agent.Decided = again.Key()
	out, err := svc.Promote(ctx, agent, "shop", "dev")
	require.NoError(t, err, "the person accepted exactly this move")
	assert.Equal(t, "prod", out.To)
	assert.Equal(t, 2, out.Release)
	assert.Equal(t, DecidedByElicitation, out.DecidedBy)

	plain, err := svc.Release(ctx, admin, "shop", "third")
	require.NoError(t, err)
	assert.Empty(t, plain.Changes.DecidedBy, "a person's own release needs no decision")
}

// TestAgentRelease_ApprovedInApprovals: a request approved in the portal for
// exactly the release lets the agent make it; a save after the approval
// changes what the release would pin and asks again.
func TestAgentRelease_ApprovedInApprovals(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	svc.MoveApprovals = moves
	_, err := svc.SetEnvironmentRules(ctx, admin, "shop", "dev", onlyPeople())
	require.NoError(t, err)
	agent := admin
	agent.Agent = true

	_, err = svc.Release(ctx, agent, "shop", "")
	m := waitingMove(t, err)
	assert.Equal(t, MoveRelease, m.Action)
	assert.Equal(t, 1, m.Release)
	assert.Contains(t, m.Question(), "make release 1 of application shop")

	id, err := svc.RequestMove(ctx, agent, m, "the person asked for it")
	require.NoError(t, err)
	assert.Equal(t, "req_1", id)
	assert.Equal(t, []string{"the person asked for it"}, moves.reasons)

	moves.approved[m.Stamp] = true
	rel, err := svc.Release(ctx, agent, "shop", "")
	require.NoError(t, err)
	assert.Equal(t, 1, rel.Number)
	assert.Equal(t, DecidedByApproval, rel.Changes.DecidedBy, "the release records whose decision made it")
}

// TestAgentRollback_WaitsOnPerson: a rollback into such an environment waits
// too; a person's own rollback, and any move with no approvals configured,
// behave as before.
func TestAgentRollback_WaitsOnPerson(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	_, err := svc.Release(ctx, admin, "shop", "one")
	require.NoError(t, err)
	_, err = svc.Release(ctx, admin, "shop", "two")
	require.NoError(t, err)
	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "dev", onlyPeople())
	require.NoError(t, err)

	agent := admin
	agent.Agent = true
	_, err = svc.RollbackIn(ctx, agent, "shop", "dev", 1)
	var wait *MoveWaitingError
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	assert.False(t, errors.As(err, &wait), "no approvals configured: refused as before")

	svc.MoveApprovals = &fakeMoves{}
	_, err = svc.RollbackIn(ctx, agent, "shop", "dev", 1)
	m := waitingMove(t, err)
	assert.Equal(t, MoveRollback, m.Action)
	assert.Contains(t, m.Question(), "back from release 2 to release 1")

	agent.Decided = m.Key()
	back, err := svc.RollbackIn(ctx, agent, "shop", "dev", 1)
	require.NoError(t, err, "the person accepted exactly this rollback")
	assert.Equal(t, DecidedByElicitation, back.Changes.DecidedBy)
}

func TestRequestMove_NoQueue(t *testing.T) {
	_, err := (&Service{}).RequestMove(context.Background(), admin, Move{}, "")
	require.Error(t, err)
}

func TestMoveQuestion_Forms(t *testing.T) {
	assert.Contains(t, Move{Action: MoveRollback, App: "a", Environment: "prod", Running: 3}.Question(), "to the release before it")
	q := Move{Action: MoveRelease, App: "a", Environment: "prod", Release: 4, Running: 3, Detail: "script x at version 2", Migrations: 7}.Question()
	assert.Contains(t, q, "It pins script x at version 2.")
	assert.Contains(t, q, "migrations up to version 7")
	assert.NotEqual(t, Move{Release: 1}.stamp(), Move{Release: 2}.stamp())
}
