package appschema

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// kit is a fake toolkit holding a ledger.
type kit struct {
	applied   []int
	drift     bool
	planErr   error
	failAt    int // version Apply fails at; 0 never
	revertErr error
	statusErr error
	// confined is what ran held to its schema.
	confined []string
}

func (k *kit) Status(_ context.Context, _, _ string, ms []postgreskit.Migration) (*postgreskit.LedgerStatus, error) {
	if k.statusErr != nil {
		return nil, k.statusErr
	}
	st := &postgreskit.LedgerStatus{}
	for _, v := range k.applied {
		st.Applied = append(st.Applied, postgreskit.Applied{Version: v})
	}
	for _, m := range ms {
		if !slices.Contains(k.applied, m.Version) {
			st.Pending = append(st.Pending, m)
		}
	}
	if k.drift {
		st.Drift = []postgreskit.Drift{{Version: 1, Reason: "edited after it was applied"}}
	}
	return st, nil
}

func (k *kit) PlanMigrations(context.Context, string, string, []postgreskit.Migration) (*postgreskit.Plan, error) {
	return &postgreskit.Plan{}, k.planErr
}

func (k *kit) PlanConfined(context.Context, string, string, []postgreskit.Migration) (*postgreskit.Plan, error) {
	k.confined = append(k.confined, "plan")
	return &postgreskit.Plan{}, k.planErr
}

func (k *kit) held(o postgreskit.ApplyOptions, what string) {
	if o.Confined {
		k.confined = append(k.confined, what)
	}
}

func (k *kit) Apply(_ context.Context, o postgreskit.ApplyOptions, ms []postgreskit.Migration) ([]postgreskit.Migration, error) {
	k.held(o, "apply")
	done := []postgreskit.Migration{}
	for _, m := range ms {
		if slices.Contains(k.applied, m.Version) {
			continue
		}
		if m.Version == k.failAt {
			o.OnDone(m, 0, errors.New("relation missing"))
			return done, errors.New("relation missing")
		}
		k.applied = append(k.applied, m.Version)
		o.OnDone(m, 0, nil)
		done = append(done, m)
	}
	return done, nil
}

func (k *kit) Revert(_ context.Context, o postgreskit.ApplyOptions, ms []postgreskit.Migration, to int) ([]postgreskit.Migration, error) {
	k.held(o, "revert")
	if k.revertErr != nil {
		return nil, k.revertErr
	}
	done := []postgreskit.Migration{}
	for _, m := range slices.Backward(ms) {
		if m.Version > to && slices.Contains(k.applied, m.Version) {
			k.applied = slices.DeleteFunc(k.applied, func(v int) bool { return v == m.Version })
			o.OnDone(m, 0, nil)
			done = append(done, m)
		}
	}
	return done, nil
}

type store struct {
	ms     []postgreskit.Migration
	events []postgreskit.MigrationEvent
}

func (s *store) List(context.Context, string, string) ([]postgreskit.Migration, error) {
	return s.ms, nil
}

func (s *store) Record(_ context.Context, e postgreskit.MigrationEvent) error {
	s.events = append(s.events, e)
	return nil
}

func migs(withDown bool, versions ...int) []postgreskit.Migration {
	out := make([]postgreskit.Migration, 0, len(versions))
	for _, v := range versions {
		m := postgreskit.Migration{Version: v, Up: "CREATE TABLE t" + strconv.Itoa(v) + " ()", Transactional: true}
		if withDown {
			m.Down = "DROP TABLE x"
		}
		out = append(out, m)
	}
	return out
}

func TestNoKit(t *testing.T) {
	for _, s := range []*Schema{{}, {Kit: func() Kit { return nil }}} {
		_, err := s.State(context.Background(), "c", "s")
		require.ErrorIs(t, err, ErrNoKit)
		_, err = s.Release(context.Background(), "c", "s", "a")
		require.ErrorIs(t, err, ErrNoKit)
		_, err = s.Rollback(context.Background(), "c", "s", "a", Back{To: 0, From: 3})
		require.ErrorIs(t, err, ErrNoKit)
	}
}

func TestReleaseAndState(t *testing.T) {
	k, st := &kit{applied: []int{1}}, &store{ms: migs(true, 1, 2, 3)}
	s := &Schema{Kit: func() Kit { return k }, Store: st}
	ctx := context.Background()
	state, err := s.State(ctx, "c", "s")
	require.NoError(t, err)
	assert.Equal(t, 1, state.Applied)
	assert.Equal(t, []int{2, 3}, state.Pending)

	applied, err := s.Release(ctx, "c", "s", "admin")
	require.NoError(t, err)
	assert.Equal(t, []int{2, 3}, applied.Versions)
	assert.Equal(t, 3, applied.Head)
	require.Len(t, st.events, 2)
	assert.Equal(t, postgreskit.EventApplied, st.events[0].Event)
	assert.Equal(t, "application release", st.events[0].Detail)

	applied, err = s.Release(ctx, "c", "s", "admin")
	require.NoError(t, err)
	assert.Empty(t, applied.Versions, "nothing pending applies nothing")
	assert.Equal(t, 3, applied.Head)

	k.drift = true
	_, err = s.Release(ctx, "c", "s", "admin")
	require.ErrorContains(t, err, "resolve it with manage_schema")
	k.drift, k.statusErr = false, errors.New("down")
	_, err = s.State(ctx, "c", "s")
	require.ErrorContains(t, err, "ledger")
}

func TestRelease_FailureChangesNothing(t *testing.T) {
	ctx := context.Background()
	k, st := &kit{planErr: errors.New("syntax error")}, &store{ms: migs(true, 1)}
	s := &Schema{Kit: func() Kit { return k }, Store: st}
	_, err := s.Release(ctx, "c", "s", "admin")
	var failed *FailedError
	require.ErrorAs(t, err, &failed)
	assert.Empty(t, k.applied, "a plan that fails applies nothing")

	k = &kit{failAt: 2}
	s.Kit = func() Kit { return k }
	st.ms = migs(true, 1, 2)
	_, err = s.Release(ctx, "c", "s", "admin")
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, []int{1}, failed.Undone, "what the release applied before the failure is reverted")
	assert.Empty(t, failed.Left)
	assert.Empty(t, k.applied)
	assert.NotContains(t, failed.Error(), "stay applied")

	k = &kit{failAt: 2}
	s.Kit = func() Kit { return k }
	st.ms = migs(false, 1, 2)
	_, err = s.Release(ctx, "c", "s", "admin")
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, []int{1}, failed.Left, "a migration with no down migration stays applied, and the error says so")
	assert.Contains(t, failed.Error(), "stay applied")
	require.ErrorContains(t, errors.Unwrap(failed), "relation missing")

	k = &kit{failAt: 2, revertErr: errors.New("revert broke")}
	s.Kit = func() Kit { return k }
	st.ms = migs(true, 1, 2)
	_, err = s.Release(ctx, "c", "s", "admin")
	require.ErrorAs(t, err, &failed)
	assert.ErrorContains(t, failed, "revert broke")

	k = &kit{failAt: 1}
	s.Kit = func() Kit { return k }
	_, err = s.Release(ctx, "c", "s", "admin")
	require.ErrorAs(t, err, &failed)
	assert.Empty(t, failed.Left, "a first migration that fails leaves nothing applied")
}

func TestRollback(t *testing.T) {
	ctx := context.Background()
	k, st := &kit{applied: []int{1, 2, 3}}, &store{ms: migs(true, 1, 2, 3)}
	s := &Schema{Kit: func() Kit { return k }, Store: st}
	r, err := s.Rollback(ctx, "c", "s", "admin", Back{To: 3, From: 3})
	require.NoError(t, err)
	assert.Empty(t, r.Versions, "nothing above the target")

	r, err = s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 3})
	require.NoError(t, err)
	assert.Equal(t, []int{3, 2}, r.Versions)
	assert.Equal(t, 1, r.Head)

	k.applied = []int{1, 2, 3}
	st.ms = migs(false, 1, 2, 3)
	r, err = s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 3})
	require.NoError(t, err)
	assert.Empty(t, r.Versions)
	assert.Equal(t, "migrations 2, 3 have no down migration, so no migration was reverted", r.Kept)

	st.ms = migs(true, 1, 2, 3)
	k.revertErr = errors.New("locked")
	_, err = s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 3})
	require.ErrorContains(t, err, "locked")
	k.revertErr, k.drift = nil, true
	_, err = s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 3})
	require.Error(t, err)
}

// An environment's schema applies the application's migrations (#2709): a
// promote through the version its release recorded, a new schema's baseline
// marked without running, and a rollback in its own schema.
func TestEnvironmentSchemas(t *testing.T) {
	k, st := &kit{}, &store{ms: migs(true, 1, 2, 3)}
	s := &Schema{Kit: func() Kit { return k }, Store: st}
	ctx := context.Background()
	at := Target{Connection: "c", Source: "orders", Schema: "orders_dev"}

	none, err := s.ApplyIn(ctx, at, "admin", 0)
	require.NoError(t, err)
	assert.Empty(t, none.Versions, "a release that recorded no migration applies none")
	applied, err := s.ApplyIn(ctx, at, "admin", 2)
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, applied.Versions, "through the version the promoted release recorded")
	assert.Equal(t, "orders_dev", st.events[0].Schema, "recorded in the environment's schema's history")
	state, err := s.StateIn(ctx, at)
	require.NoError(t, err)
	assert.Equal(t, []int{3}, state.Pending)

	k2 := &kit{}
	s2 := &Schema{Kit: func() Kit { return k2 }, Store: st}
	require.NoError(t, s2.Baseline(ctx, at, "admin", 0), "nothing to mark")
	assert.Empty(t, k2.applied)
	require.NoError(t, s2.Baseline(ctx, at, "admin", 2))
	assert.Equal(t, []int{1, 2}, k2.applied)

	back, err := s.RollbackIn(ctx, at, "admin", Back{To: 1, From: 3})
	require.NoError(t, err)
	assert.Equal(t, []int{2}, back.Versions)

	_, err = (&Schema{}).StateIn(ctx, at)
	require.ErrorIs(t, err, ErrNoKit)
	require.ErrorIs(t, (&Schema{}).Baseline(ctx, at, "a", 1), ErrNoKit)
	_, err = (&Schema{}).ApplyIn(ctx, at, "a", 1)
	require.ErrorIs(t, err, ErrNoKit)
	_, err = (&Schema{}).RollbackIn(ctx, at, "a", Back{To: 1})
	require.ErrorIs(t, err, ErrNoKit)
}

// A release whose migrations fail while they are tried together is in the
// schema's history (#3468), a release tells its steps, and what a move would
// apply or take back is what it does.
func TestPlannedMoves(t *testing.T) {
	ctx := context.Background()
	k, st := &kit{applied: []int{1}}, &store{ms: migs(true, 1, 2, 3)}
	s := &Schema{Kit: func() Kit { return k }, Store: st}
	at := Target{Connection: "orders", Source: "shop", Schema: "shop_dev"}

	would, err := s.WouldApply(ctx, at, 2)
	require.NoError(t, err)
	assert.Equal(t, []Named{{Version: 2, Name: st.ms[1].Name, Reversible: true}}, would)

	k.planErr = errors.New("relation missing")
	_, err = s.ApplyIn(ctx, at, "admin@example.com", AllVersions)
	require.Error(t, err)
	require.Len(t, st.events, 1)
	assert.Equal(t, postgreskit.EventFailed, st.events[0].Event)
	assert.Equal(t, 2, st.events[0].Version)
	assert.Equal(t, "shop_dev", st.events[0].Schema)

	k.planErr = nil
	var steps []application.Step
	_, err = s.ApplyIn(application.WithSteps(ctx, func(x application.Step) { steps = append(steps, x) }), at, "admin@example.com", AllVersions)
	require.NoError(t, err)
	assert.Equal(t, []application.Step{
		{Name: application.StepMigrations, Of: 2}, {Name: application.StepMigrations, Done: 1, Of: 2}, {Name: application.StepMigrations, Done: 2, Of: 2},
	}, steps)

	back, err := s.WouldRevert(ctx, at, Back{To: 1, From: 2})
	require.NoError(t, err)
	assert.Empty(t, back.Kept)
	assert.Len(t, back.Revert, 2)
	assert.Equal(t, 3, back.Others[0].Version, "what the release that runs did not apply")
	st.ms[2].Down = ""
	back, err = s.WouldRevert(ctx, at, Back{To: 1, From: 2})
	require.NoError(t, err)
	assert.Empty(t, back.Others)
	assert.Contains(t, back.Kept, "migration 3 has no down migration")

	none := &Schema{}
	_, err = none.WouldApply(ctx, at, 2)
	require.ErrorIs(t, err, ErrNoKit)
	_, err = none.WouldRevert(ctx, at, Back{To: 2})
	require.ErrorIs(t, err, ErrNoKit)
}

// trialKit records what was tried, and has its caller go during the first way
// back.
type trialKit struct {
	*kit
	tried []int
	leave func()
}

func (k *trialKit) PlanMigrations(_ context.Context, _, _ string, ms []postgreskit.Migration) (*postgreskit.Plan, error) {
	k.tried = append(k.tried, versions(ms)...)
	return &postgreskit.Plan{}, k.planErr
}

func (k *trialKit) Revert(ctx context.Context, o postgreskit.ApplyOptions, ms []postgreskit.Migration, to int) ([]postgreskit.Migration, error) {
	k.leave()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("reverting: %w", err)
	}
	return k.kit.Revert(ctx, o, ms, to)
}

// A way back is tried up to the first migration that cannot be tried, since
// those after it may need what it did, and once it has begun it goes on when
// its caller goes (#3584).
func TestRollback_TrialAndCaller(t *testing.T) {
	ms := migs(true, 1, 2, 3, 4)
	ms[2].Transactional = false
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	k := &trialKit{kit: &kit{applied: []int{1, 2, 3, 4}}, leave: leave}
	s := &Schema{Kit: func() Kit { return k }, Store: &store{ms: ms}}
	back, err := s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 4})
	require.NoError(t, err)
	assert.Equal(t, []int{4}, k.tried)
	assert.Equal(t, []int{4, 3, 2}, back.Versions)

	k.applied = []int{1, 2, 3, 4}
	_, err = s.Rollback(ctx, "c", "s", "admin", Back{To: 1, From: 4})
	require.ErrorIs(t, err, context.Canceled)
	assert.Len(t, k.applied, 4, "a caller that is gone before it begins changes nothing")

	k.revertErr = errors.New("relation missing")
	_, err = s.Rollback(context.Background(), "c", "s", "admin", Back{To: 1, From: 4})
	var stopped *BackError
	require.ErrorAs(t, err, &stopped)
	assert.Equal(t, []int{3, 2}, stopped.Untried)
	stopped.Reverted = []int{4}
	assert.ErrorContains(t, stopped, "migrations [3 2] could not be tried first")
}

// A rollback to a release that needs a migration the schema does not have is
// refused: it applies none (#3584).
func TestRollback_ToWhatTheSchemaDoesNotHave(t *testing.T) {
	k := &kit{applied: []int{1, 2}}
	s := &Schema{Kit: func() Kit { return k }, Store: &store{ms: migs(true, 1, 2, 3)}}
	back := Back{To: 3, Needs: 3, From: 2}
	_, err := s.Rollback(context.Background(), "c", "orders", "admin", back)
	var refused *application.RefusedError
	require.ErrorAs(t, err, &refused)
	assert.ErrorContains(t, err, "needs migration 3 (), which schema orders does not have")
	would, err := s.WouldRevert(context.Background(), Target{Connection: "c", Source: "orders", Schema: "orders"}, back)
	require.NoError(t, err)
	assert.Equal(t, []Named{{Version: 3, Reversible: true}}, would.Missing)
}

// What the owner of an application applies or takes back is held to the schema
// in the trial, the apply, the way back from an apply that failed, and a
// rollback; what an administrator does is not (#3753).
func TestAConfinedTargetHoldsEveryStep(t *testing.T) {
	ctx := context.Background()
	for _, confined := range []bool{false, true} {
		at := Target{Connection: "db", Source: "app", Schema: "app_dev", Confined: confined}
		want := func(steps ...string) []string {
			if !confined {
				return nil
			}
			return steps
		}
		k := &kit{failAt: 2}
		s := &Schema{Kit: func() Kit { return k }, Store: &store{ms: migs(true, 1, 2)}}
		_, err := s.ApplyIn(ctx, at, "a", AllVersions)
		require.Error(t, err)
		assert.Equal(t, want("plan", "apply", "revert"), k.confined)
		k = &kit{applied: []int{1, 2}}
		_, err = s.RollbackIn(ctx, at, "a", Back{To: 1, From: 2, Needs: 1})
		require.NoError(t, err)
		assert.Equal(t, want("plan", "revert"), k.confined)
	}
}

// The digest of a schema's migrations changes with the text of one a release
// holds, and with no other (#3753).
func TestDigestFollowsTheTextOfTheMigrations(t *testing.T) {
	ctx, at := context.Background(), Target{Connection: "db", Source: "app"}
	digest := func(ms []postgreskit.Migration, upTo int) string {
		d, err := (&Schema{Store: &store{ms: ms}}).Digest(ctx, at, upTo)
		require.NoError(t, err)
		return d
	}
	ms, later, edited := migs(true, 1, 2), migs(true, 1, 2, 3), migs(true, 1, 2)
	edited[1].Checksum = "another"
	assert.Equal(t, digest(ms, 2), digest(later, 2))
	assert.NotEqual(t, digest(ms, 2), digest(edited, 2))
	assert.Equal(t, digest(ms, 1), digest(edited, 1))
}

// What an administrator approved is what is applied: a migration saved over
// between the reading of the approval and the reading of the migrations is not
// run with their rights (#3753).
func TestApplyInRefusesAnotherTextThanTheApproved(t *testing.T) {
	ctx, at := context.Background(), Target{Connection: "db", Source: "app", Schema: "app"}
	stored := &store{ms: migs(true, 1, 2)}
	k := &kit{}
	s := &Schema{Kit: func() Kit { return k }, Store: stored}
	var err error
	at.Approved, err = s.Digest(ctx, at, 2)
	require.NoError(t, err)
	stored.ms = migs(true, 1, 2)
	stored.ms[1].Checksum = "another"
	_, err = s.ApplyIn(ctx, at, "a", 2)
	require.ErrorIs(t, err, application.ErrApprovalRequired)
	assert.Empty(t, k.applied)

	stored.ms = migs(true, 1, 2, 3)
	out, err := s.ApplyIn(ctx, at, "a", 2)
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, out.Versions, "a later migration is no part of what was approved")
}
