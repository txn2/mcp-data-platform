//go:build integration

package integration

// Real-Postgres tests for the integrations (#2659): the store's statements on
// the real schema, the run an integration queues, the change announcements
// the triggers send, and the script_handlers view's integration arm.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestStore_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "ingress-routes", Source: "INTEGRATION = \"site_routing\"\n\ndef route(req):\n    return {}\n", OwnerEmail: "ops@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "ops@example.com", Roles: []string{"admin"}}))
	v, err := scripts.GetVersion(ctx, sc.ID, sc.Version)
	require.NoError(t, err)

	s := &Store{DB: db}
	b, err := s.Bind(ctx, OpSiteRouting, sc.ID, 900, "ops@example.com")
	require.NoError(t, err)
	assert.True(t, b.RetryRequested)
	got, err := s.Binding(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.Equal(t, sc.ID, got.ScriptID)

	var kind, target string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT kind, target FROM script_handlers WHERE script_id = $1`, sc.ID).Scan(&kind, &target))
	assert.Equal(t, "integration", kind)
	assert.Equal(t, OpSiteRouting, target, "the script's page lists the operation among its handlers")

	spec, _ := SpecOf(OpSiteRouting)
	req := Request{Reason: ReasonChange, Added: []map[string]any{{"hostname": "a.example.com"}}, Items: []map[string]any{{"hostname": "a.example.com"}}}
	require.NoError(t, s.StartRun(ctx, OpSiteRouting, NewRun{
		ID: "run-1", ScriptID: sc.ID, VersionID: v.ID, Version: v.Version, Approver: "ops@example.com", Roles: []string{"admin"},
		Call: RunCall(spec, req), Reason: ReasonChange, Added: []Item{{Key: "a.example.com", Entry: map[string]any{"hostname": "a.example.com"}}},
	}))
	var trigger, status string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT trigger_kind, status FROM script_runs WHERE id = 'run-1'`).Scan(&trigger, &status))
	assert.Equal(t, "integration", trigger)
	assert.Equal(t, "pending", status)
	got, err = s.Binding(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.Equal(t, "run-1", got.CurrentRunID)
	assert.False(t, got.RetryRequested)

	out, err := s.RunOutcome(ctx, "run-1")
	require.NoError(t, err)
	assert.False(t, out.Finished)
	assert.Equal(t, OpSiteRouting, out.Call["integration"])

	_, err = db.ExecContext(ctx, `UPDATE script_runs SET status = 'succeeded', result = '{"a.example.com":{"status":"ready","message":"ok"}}', finished_at = NOW() WHERE id = 'run-1'`)
	require.NoError(t, err)
	out, err = s.RunOutcome(ctx, "run-1")
	require.NoError(t, err)
	assert.True(t, out.Finished)

	ready, err := s.Apply(ctx, OpSiteRouting, Applied{
		RunID: "run-1", Status: "succeeded",
		Results: map[string]ItemResult{"a.example.com": {Status: StatusReady, Message: "ok"}},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"a.example.com"}, ready, "ready at its first answer")
	items, err := s.ItemsByKey(ctx, OpSiteRouting, []string{"a.example.com"})
	require.NoError(t, err)
	assert.Equal(t, StatusReady, items["a.example.com"].Status)
	got, err = s.Binding(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.Empty(t, got.CurrentRunID)
	assert.Equal(t, "run-1", got.LastRunID)

	// A run made for a changed entry keeps the entry now, and the item its
	// status (#3178); the entry then reads as unchanged.
	changed := Item{Key: "a.example.com", Entry: map[string]any{"hostname": "a.example.com", "primary": true, "mode": "serve"}}
	require.NoError(t, s.StartRun(ctx, OpSiteRouting, NewRun{
		ID: "run-2", ScriptID: sc.ID, VersionID: v.ID, Version: v.Version, Approver: "ops@example.com", Roles: []string{"admin"},
		Call: RunCall(spec, req), Reason: ReasonChange, Changed: []Item{changed},
	}))
	stored, err := s.Items(ctx, OpSiteRouting)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, changed.Entry, stored[0].Entry)
	assert.Equal(t, StatusReady, stored[0].Status)
	assert.Empty(t, diff([]Item{changed}, stored).changed)

	release, ok, err := s.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	release()

	require.NoError(t, s.RequestRetry(ctx, OpSiteRouting))
	require.NoError(t, s.RecordRefusal(ctx, OpSiteRouting, "no version"))
	cleared, err := s.Clear(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.True(t, cleared)
	var logged string
	require.NoError(t, db.QueryRow(`SELECT string_agg(kind || ' ' || key || ' ' || action || ' ' || fields::text, '; ' ORDER BY id) FROM config_changelog`).Scan(&logged))
	assert.Equal(t, "setting integration/"+OpSiteRouting+" create {interval_seconds,script_id}; setting integration/"+OpSiteRouting+" delete {interval_seconds,script_id}", logged)
	all, err := s.Items(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.Empty(t, all, "clearing drops every status")
}

// TestTriggers_RealDB: a change to a site, an environment, a domain, an
// application, the sites settings and the end of an integration's run each
// announce on integration_changed.
func TestTriggers_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	ctx := context.Background()
	l := pq.NewListener(dsn, time.Second, time.Second, nil)
	t.Cleanup(func() { _ = l.Close() })
	require.NoError(t, l.Listen(Channel))

	expect := func(what string) {
		t.Helper()
		select {
		case n := <-l.Notify:
			require.NotNil(t, n)
		case <-time.After(5 * time.Second):
			t.Fatalf("no announcement after %s", what)
		}
	}
	_, err := db.ExecContext(ctx, `INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st1', 'handbook', 'a@example.com', 'a@example.com')`)
	require.NoError(t, err)
	expect("a site was added")
	_, err = db.ExecContext(ctx, `INSERT INTO site_environments (site_id, name) VALUES ('st1', 'qa')`)
	require.NoError(t, err)
	expect("an environment was added")
	_, err = db.ExecContext(ctx, `INSERT INTO platform_settings (section, value) VALUES ('sites', '{}') ON CONFLICT (section) DO UPDATE SET value = '{}'`)
	require.NoError(t, err)
	expect("the sites settings changed")
	_, err = db.ExecContext(ctx, `INSERT INTO platform_settings (section, value) VALUES ('storage', '{}') ON CONFLICT (section) DO UPDATE SET value = '{}'`)
	require.NoError(t, err)
	select {
	case n := <-l.Notify:
		t.Fatalf("another settings section announced a change: %+v", n)
	case <-time.After(500 * time.Millisecond):
	}
}

// TestStore_ApplyAndClearDoNotDeadlock_RealDB pins #2691: a Clear that holds
// the binding row while a run's Apply arrives deletes the items without
// deadlocking, because Apply takes the binding first, as Clear does. Before
// the fix Apply locked the item rows first and the two waited on each other.
func TestStore_ApplyAndClearDoNotDeadlock_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "ingress-routes", Source: "INTEGRATION = \"site_routing\"\n\ndef route(req):\n    return {}\n", OwnerEmail: "ops@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "ops@example.com", Roles: []string{"admin"}}))
	v, err := scripts.GetVersion(ctx, sc.ID, sc.Version)
	require.NoError(t, err)
	s := &Store{DB: db}
	_, err = s.Bind(ctx, OpSiteRouting, sc.ID, 900, "ops@example.com")
	require.NoError(t, err)
	spec, _ := SpecOf(OpSiteRouting)
	item := Item{Key: "a.example.com", Entry: map[string]any{"hostname": "a.example.com"}}
	req := Request{Reason: ReasonChange, Added: []map[string]any{item.Entry}, Items: []map[string]any{item.Entry}}
	require.NoError(t, s.StartRun(ctx, OpSiteRouting, NewRun{
		ID: "run-dl", ScriptID: sc.ID, VersionID: v.ID, Version: v.Version, Approver: "ops@example.com", Roles: []string{"admin"},
		Call: RunCall(spec, req), Reason: ReasonChange, Added: []Item{item},
	}))

	// Clear's first step, held open: the binding is locked.
	clear, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = clear.Rollback() }()
	_, err = clear.ExecContext(ctx, `DELETE FROM integration_bindings WHERE operation = $1`, OpSiteRouting)
	require.NoError(t, err)

	applied := make(chan error, 1)
	go func() {
		_, err := s.Apply(ctx, OpSiteRouting, Applied{RunID: "run-dl", Results: map[string]ItemResult{item.Key: {Status: StatusReady}}, Status: "succeeded"})
		applied <- err
	}()
	// Wait until Apply is blocked on a lock, then take Clear's second step.
	require.Eventually(t, func() bool {
		var waiting int
		_ = db.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks WHERE NOT granted`).Scan(&waiting)
		return waiting > 0
	}, 10*time.Second, 20*time.Millisecond, "Apply never waited on the binding")
	_, err = clear.ExecContext(ctx, `DELETE FROM integration_items WHERE operation = $1`, OpSiteRouting)
	require.NoError(t, err, "Clear deadlocked with Apply")
	require.NoError(t, clear.Commit())
	require.NoError(t, <-applied, "Apply after the Clear")
	var left int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM integration_items WHERE operation = $1`, OpSiteRouting).Scan(&left))
	assert.Zero(t, left, "the cleared items stay cleared")
}

// A Clear holding the binding row while a pass starts a run deletes the items
// without deadlocking, because StartRun takes the binding first, as Apply and
// Clear do; the run then finds the binding gone and starts nothing. Before the
// fix StartRun marked the item rows first and the two waited on each other.
func TestStore_StartRunAndClearDoNotDeadlock_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "ingress-routes", Source: "INTEGRATION = \"site_routing\"\n\ndef route(req):\n    return {}\n", OwnerEmail: "ops@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "ops@example.com", Roles: []string{"admin"}}))
	v, err := scripts.GetVersion(ctx, sc.ID, sc.Version)
	require.NoError(t, err)
	s := &Store{DB: db}
	_, err = s.Bind(ctx, OpSiteRouting, sc.ID, 900, "ops@example.com")
	require.NoError(t, err)
	spec, _ := SpecOf(OpSiteRouting)
	item := Item{Key: "a.example.com", Entry: map[string]any{"hostname": "a.example.com"}}
	run := func(id string, r NewRun) NewRun {
		r.ID, r.ScriptID, r.VersionID, r.Version, r.Approver, r.Roles = id, sc.ID, v.ID, v.Version, "ops@example.com", []string{"admin"}
		r.Call = RunCall(spec, Request{Reason: ReasonChange})
		r.Reason = ReasonChange
		return r
	}
	require.NoError(t, s.StartRun(ctx, OpSiteRouting, run("run-1", NewRun{Added: []Item{item}})))

	// Clear's first step, held open: the binding is locked.
	clear, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = clear.Rollback() }()
	_, err = clear.ExecContext(ctx, `DELETE FROM integration_bindings WHERE operation = $1`, OpSiteRouting)
	require.NoError(t, err)

	started := make(chan error, 1)
	go func() { started <- s.StartRun(ctx, OpSiteRouting, run("run-2", NewRun{Removed: []string{item.Key}})) }()
	require.Eventually(t, func() bool {
		var waiting int
		_ = db.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks WHERE NOT granted`).Scan(&waiting)
		return waiting > 0
	}, 10*time.Second, 20*time.Millisecond, "StartRun never waited on the binding")
	_, err = clear.ExecContext(ctx, `DELETE FROM integration_items WHERE operation = $1`, OpSiteRouting)
	require.NoError(t, err, "Clear deadlocked with StartRun")
	require.NoError(t, clear.Commit())
	require.ErrorIs(t, <-started, ErrNotBound, "a run for a cleared binding")
	var left, queued int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM integration_items WHERE operation = $1`, OpSiteRouting).Scan(&left))
	assert.Zero(t, left, "the cleared items stay cleared")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM script_runs WHERE id = 'run-2'`).Scan(&queued))
	assert.Zero(t, queued, "no run is queued for a cleared binding")
}

// savedMeanwhile saves another version of the script right after it is read.
type savedMeanwhile struct {
	*scriptstore.Store
	save func()
}

func (s savedMeanwhile) GetByID(ctx context.Context, id string) (*script.Script, error) {
	sc, err := s.Store.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", id, err)
	}
	s.save()
	return sc, nil
}

// An administrator approves the version whose code they read (#3522). One saved
// between reading and approving refuses the approval with both numbers, and one
// saved while the approval is made is not approved with it.
func TestBind_AVersionSavedSinceItWasRead_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	const source = "INTEGRATION = \"site_routing\"\n\ndef route(req):\n    return {}\n"
	sc := &script.Script{Name: "ingress-routes", Source: source, OwnerEmail: "sam@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "sam@example.com"}))
	read := sc.Version
	saveAnother := func() {
		cur, err := scripts.GetByID(ctx, sc.ID)
		require.NoError(t, err)
		cur.Source += "# changed\n"
		require.NoError(t, scripts.UpdateWithVersion(ctx, cur, script.Author{Email: "sam@example.com"}))
	}
	approvals := &approval.Service{Store: approval.NewPostgresStore(db), Scripts: scripts}
	svc := &Service{Store: &Store{DB: db}, Scripts: scripts, Approvals: approvals}
	bind := func(version int) error {
		_, err := svc.Bind(ctx, admin, BindRequest{Operation: OpSiteRouting, ScriptID: sc.ID, Approve: true, Version: version})
		return err
	}

	saveAnother()
	err := bind(read)
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, []int{read, read + 1}, []int{newer.Asked, newer.Current})
	assert.Equal(t, "sam@example.com", newer.By)
	assert.False(t, newer.At.IsZero())
	require.ErrorIs(t, bind(0), ErrInvalid)
	_, approved := approvals.HandlerRunAs(ctx, sc.ID)
	assert.False(t, approved, "nothing was approved")
	b, err := svc.Store.Binding(ctx, OpSiteRouting)
	require.NoError(t, err)
	assert.Nil(t, b, "nothing was chosen")

	svc.Scripts = savedMeanwhile{scripts, saveAnother}
	require.NoError(t, bind(read+1))
	run, approved := approvals.HandlerRunAs(ctx, sc.ID)
	require.True(t, approved)
	assert.Equal(t, read+1, run.Version, "the version read, though a newer one was saved meanwhile")
}
