//go:build integration

package integration

// Real-Postgres tests for an item the script answers pending for (#3746).

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// bound is a database with a script chosen and approved for Site routing, and
// a replica of the platform over it that has two hostnames to route.
type bound struct {
	db      *sql.DB
	replica func() *Service
}

func bindReal(t *testing.T) bound {
	t.Helper()
	db := testdb.New(t)
	ctx := t.Context()
	scripts := scriptstore.New(db)
	sc := &script.Script{Name: "ingress-routes", Source: routeSource, OwnerEmail: "ops@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "ops@example.com", Roles: []string{"admin"}}))
	b := bound{db: db, replica: func() *Service {
		return &Service{
			Store: &Store{DB: db}, Scripts: scripts,
			Approvals: &approval.Service{Store: approval.NewPostgresStore(db), Scripts: scripts},
			Sources:   map[string]Source{OpSiteRouting: &fakeSource{items: []Item{host("a.example.com"), host("b.example.com")}}},
		}
	}}
	_, err := b.replica().Bind(ctx, admin, BindRequest{Operation: OpSiteRouting, ScriptID: sc.ID, Approve: true, Version: sc.Version})
	require.NoError(t, err)
	return b
}

// finish ends the run in flight as the worker does, with what the script
// returned, or failed when it returned nothing.
func (b bound) finish(t *testing.T, result map[string]any) {
	t.Helper()
	status, raw := "succeeded", []byte("null")
	if result == nil {
		status = "failed"
	} else {
		raw, _ = json.Marshal(result)
	}
	res, err := b.db.ExecContext(t.Context(), `UPDATE script_runs SET status = $1, result = $2::jsonb, finished_at = NOW()
		WHERE id = (SELECT current_run_id FROM integration_bindings WHERE operation = 'site_routing')`, status, string(raw))
	require.NoError(t, err)
	n, _ := res.RowsAffected()
	require.EqualValues(t, 1, n, "a run is in flight")
}

// later moves everything the platform recorded into the past, as if that much
// time had gone by.
func (b bound) later(t *testing.T, d time.Duration) {
	t.Helper()
	for _, stmt := range []string{
		`UPDATE integration_bindings SET last_started_at = last_started_at - $1 * interval '1 second', last_finished_at = last_finished_at - $1 * interval '1 second'`,
		`UPDATE integration_items SET checked_at = checked_at - $1 * interval '1 second', pending_since = pending_since - $1 * interval '1 second'`,
	} {
		_, err := b.db.ExecContext(t.Context(), stmt, d.Seconds())
		require.NoError(t, err)
	}
}

func (b bound) runs(t *testing.T) (n int) {
	t.Helper()
	require.NoError(t, b.db.QueryRowContext(t.Context(), `SELECT count(*) FROM script_runs WHERE trigger_kind = 'integration'`).Scan(&n))
	return n
}

// TestWaiting_RealDB: pending is recorded with the time it began, which a
// second pending and a run that failed in between keep; ready ends it, tells
// the host, and nothing asks again before the timer.
func TestWaiting_RealDB(t *testing.T) {
	b := bindReal(t)
	ctx := t.Context()
	svc := b.replica()
	var told []string
	svc.Ready = func(_, key string) { told = append(told, key) }
	read := func() ItemStatus {
		got, err := svc.Statuses(ctx, OpSiteRouting, []string{"a.example.com"}, false)
		require.NoError(t, err)
		return got["a.example.com"]
	}
	waits := map[string]any{"a.example.com": said(StatusPending, "Waiting for the certificate"), "b.example.com": said(StatusReady, "")}

	require.NoError(t, svc.Pass(ctx))
	assert.Nil(t, read().PendingSince, "the script has not answered yet")
	b.finish(t, waits)
	require.NoError(t, svc.Pass(ctx))
	assert.Equal(t, []string{"b.example.com"}, told, "ready at its first answer")
	told = nil
	first := read()
	assert.Equal(t, StatusPending, first.Status)
	assert.Equal(t, "Waiting for the certificate", first.Message)
	require.NotNil(t, first.PendingSince)
	assert.WithinDuration(t, time.Now(), *first.PendingSince, time.Minute)
	assert.Equal(t, 1, b.runs(t), "not asked again at once")

	b.later(t, 61*time.Second)
	began := *read().PendingSince
	require.NoError(t, svc.Pass(ctx))
	require.Equal(t, 2, b.runs(t), "asked again after a minute")
	b.finish(t, nil)
	require.NoError(t, svc.Pass(ctx))
	assert.Equal(t, StatusFailed, read().Status)
	assert.Nil(t, read().PendingSince)

	b.later(t, 15*time.Minute)
	require.NoError(t, svc.Pass(ctx))
	b.finish(t, waits)
	require.NoError(t, svc.Pass(ctx))
	assert.Equal(t, began.Add(-15*time.Minute), *read().PendingSince, "the failed run did not begin the wait again")

	b.later(t, 45*time.Minute)
	assert.True(t, read().Overdue)
	assert.Empty(t, told, "one that was ready before the script failed is ready again, which is no news")
	require.NoError(t, svc.Pass(ctx))
	b.finish(t, map[string]any{"a.example.com": said(StatusReady, "routed"), "b.example.com": said(StatusReady, "")})
	require.NoError(t, svc.Pass(ctx))
	assert.Equal(t, []string{"a.example.com"}, told)
	assert.Equal(t, StatusReady, read().Status)
	assert.Nil(t, read().PendingSince)
	assert.False(t, read().Overdue)

	n := b.runs(t)
	b.later(t, 14*time.Minute)
	require.NoError(t, svc.Pass(ctx))
	assert.Equal(t, n, b.runs(t), "nothing waits, so only the timer asks")
}

// TestWaiting_TwoReplicasAskOncePerTurn_RealDB: two replicas that pass at the
// same moments ask the script once each time it is due, never twice.
func TestWaiting_TwoReplicasAskOncePerTurn_RealDB(t *testing.T) {
	b := bindReal(t)
	one, two := b.replica(), b.replica()
	both := func() {
		var wg sync.WaitGroup
		for _, svc := range []*Service{one, two, one, two} {
			wg.Go(func() { assert.NoError(t, svc.Pass(context.WithoutCancel(t.Context()))) })
		}
		wg.Wait()
		// One that found the other passing left; what is due is asked by then
		// or by the next.
		require.NoError(t, two.Pass(t.Context()))
	}
	both()
	require.Equal(t, 1, b.runs(t))
	waits := map[string]any{"a.example.com": said(StatusPending, ""), "b.example.com": said(StatusPending, "")}
	// Each just over what the items have waited by then, all well under the
	// timer's fifteen minutes.
	for i, wait := range []time.Duration{61 * time.Second, 65 * time.Second, 130 * time.Second, 270 * time.Second} {
		b.finish(t, waits)
		both()
		require.Equal(t, i+1, b.runs(t), "nothing is due just after an answer")
		b.later(t, wait)
		both()
		require.Equal(t, i+2, b.runs(t), "one run for this turn")
	}
}
