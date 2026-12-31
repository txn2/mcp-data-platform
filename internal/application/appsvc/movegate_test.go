package appsvc

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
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

func (f *fakeMoves) FileMove(_ context.Context, _ application.Actor, m Move, reason string) (*approval.Request, error) {
	f.filed, f.reasons = append(f.filed, m), append(f.reasons, reason)
	return &approval.Request{ID: "req_1"}, f.err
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
	_, err = svc.Promote(ctx, agent, "shop", "dev", 0)
	m := waitingMove(t, err)
	assert.Equal(t, MovePromote, m.Action)
	assert.Equal(t, "dev", m.From)
	assert.Equal(t, "prod", m.Environment)
	assert.Equal(t, 1, m.Release)
	assert.Contains(t, m.Question(), "promote release 1 of application shop from dev to prod")

	other := agent
	other.Decided = MoveKeyPrefix + "another-move"
	_, err = svc.Promote(ctx, other, "shop", "dev", 0)
	waitingMove(t, err)

	_, err = svc.Release(ctx, admin, "shop", "second")
	require.NoError(t, err)
	stale := agent
	stale.Decided = m.Key()
	_, err = svc.Promote(ctx, stale, "shop", "dev", 0)
	again := waitingMove(t, err)
	assert.Equal(t, 2, again.Release, "dev runs release 2 now: the answer to promoting release 1 does not promote 2")

	agent.Decided = again.Key()
	out, err := svc.Promote(ctx, agent, "shop", "dev", 0)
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

	filed, err := svc.RequestMove(ctx, agent, m, "the person asked for it")
	require.NoError(t, err)
	assert.Equal(t, "req_1", filed.ID)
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

// The person is asked about the release the rollback goes to, by number and
// name (#3584): after a rollback that is not the one numbered before it. An
// approval of it takes back nothing once the environment runs another release.
func TestAgentRollback_NamesTheReleaseItGoesTo(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	svc.MoveApprovals = moves
	for _, note := range []string{"first", "second", "third"} {
		_, err := svc.Release(ctx, admin, "shop", note)
		require.NoError(t, err)
		_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
		require.NoError(t, err)
	}
	_, err := svc.RollbackIn(ctx, admin, "shop", "prod", 2)
	require.NoError(t, err)
	require.Equal(t, 4, runs(t, svc, "prod"))
	_, err = svc.SetEnvironmentRules(ctx, admin, "shop", "prod", onlyPeople())
	require.NoError(t, err)
	agent := admin
	agent.Agent = true

	_, err = svc.RollbackShown(ctx, agent, "shop", "prod", application.Back{Running: 4})
	m := waitingMove(t, err)
	assert.Equal(t, 1, m.Release)
	assert.Contains(t, m.Question(), `back from release 4 to release 1 ("first").`)
	moves.approved[m.Stamp] = true

	_, err = svc.Release(ctx, admin, "shop", "fifth")
	require.NoError(t, err)
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	_, err = svc.RollbackIn(ctx, agent, "shop", "prod", 0)
	other := waitingMove(t, err)
	assert.Equal(t, 4, other.Release, "what was approved went to release 1")
	assert.Contains(t, other.Question(), "or the rollback would go to another one, nothing is rolled back and a new approval is needed")
	assert.Equal(t, 5, runs(t, svc, "prod"))

	moves.approved[other.Stamp] = true
	back, err := svc.RollbackIn(ctx, agent, "shop", "prod", 0)
	require.NoError(t, err)
	assert.Equal(t, other.Release, back.Restored)
	assert.Equal(t, DecidedByApproval, back.Changes.DecidedBy)
}

func TestRequestMove_NoQueue(t *testing.T) {
	_, err := (&Service{}).RequestMove(context.Background(), admin, Move{}, "")
	require.Error(t, err)
}

func TestMoveQuestion_Forms(t *testing.T) {
	back := Move{Action: MoveRollback, App: "a", Environment: "prod", Release: 1, Running: 3}
	assert.Contains(t, back.Question(), "back from release 3 to release 1. An approval is for this one move")
	back.Name = "first\nrelease " + strings.Repeat("x", 90)
	assert.Contains(t, back.Question(), `to release 1 ("first release `+strings.Repeat("x", 66)+`…").`)
	q := Move{Action: MoveRelease, App: "a", Environment: "prod", Release: 4, Running: 3, Detail: "script x at version 2", Migrations: 7}.Question()
	assert.Contains(t, q, "It pins script x at version 2.")
	assert.Contains(t, q, "migrations up to version 7")
	assert.NotEqual(t, Move{Release: 1}.stamp(), Move{Release: 2}.stamp())
}

// moving is a MoveLock one other holder has taken.
type moving struct{ held []string }

func (m *moving) Hold(ctx context.Context, id string) (context.Context, func(), error) {
	m.held = append(m.held, id)
	return ctx, func() {}, application.ErrMoving
}

func (*moving) StillHeld(context.Context) error { return application.ErrMoveLost }

// While another move of the application runs, every other one is refused and
// changes nothing (#3584).
func TestMoves_RefusedWhileAnotherRuns(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	for range 2 {
		_, err := svc.Release(ctx, admin, "shop", "")
		require.NoError(t, err)
	}
	before, err := svc.Find(ctx, "shop")
	require.NoError(t, err)
	lock := &moving{}
	svc.Moves = lock
	svc.Preparer = &countingPreparer{}
	for name, move := range map[string]func() error{
		"release":     func() error { _, err := svc.Release(ctx, admin, "shop", ""); return err },
		"promote":     func() error { _, err := svc.Promote(ctx, admin, "shop", "dev", 0); return err },
		"rollback":    func() error { _, err := svc.Rollback(ctx, admin, "shop", 0); return err },
		"rollback of": func() error { _, err := svc.RollbackIn(ctx, admin, "shop", "dev", 1); return err },
		"prepare":     func() error { _, err := svc.Prepare(ctx, admin, "shop", true); return err },
		"environment": func() error { _, err := svc.RemoveEnvironment(ctx, admin, "shop", "dev"); return err },
		"another's add": func() error {
			_, err := svc.AddPart(ctx, admin, "shop", application.KindSchema, "orders/other")
			return err
		},
		"delete": func() error { return svc.Delete(ctx, admin, "shop") },
	} {
		require.ErrorIs(t, move(), application.ErrMoving, name)
	}
	assert.Len(t, lock.held, 8)
	svc.Moves = nil
	after, err := svc.Find(ctx, "shop")
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

// A rollback of the application without naming an environment is one of its
// last environment, so it waits on a person where that one does, and an
// approval is of one move: the same rollback asked for again waits again
// (#3584).
func TestAgentRollback_OfTheApplicationWaitsAndCountsOnce(t *testing.T) {
	ctx := context.Background()
	svc, _ := envFixture(t)
	moves := &fakeMoves{approved: map[string]bool{}}
	svc.MoveApprovals = moves
	back2 := func() {
		_, err := svc.Release(ctx, admin, "shop", "")
		require.NoError(t, err)
		_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
		require.NoError(t, err)
	}
	back2()
	back2()
	_, err := svc.SetEnvironmentRules(ctx, admin, "shop", "prod", onlyPeople())
	require.NoError(t, err)
	agent := admin
	agent.Agent = true
	_, err = svc.Rollback(ctx, agent, "shop", 1)
	m := waitingMove(t, err)
	assert.Equal(t, "prod", m.Environment)
	moves.approved[m.Stamp] = true
	_, err = svc.Rollback(ctx, agent, "shop", 1)
	require.NoError(t, err)
	_, err = svc.Promote(ctx, admin, "shop", "dev", 0)
	require.NoError(t, err)
	_, err = svc.Rollback(ctx, agent, "shop", 1)
	assert.NotEqual(t, m.Stamp, waitingMove(t, err).Stamp)
}
