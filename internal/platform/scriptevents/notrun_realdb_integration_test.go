//go:build integration

package scriptevents

import (
	"context"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// #3193 on the schema: events that started no run are one reason and one
// count on the handler's own row, a replica's map is not dropped for them,
// and the next run the handler starts clears them.
func TestRealDB_AHandlerKeepsTheLastEventItStartedNoRunFor(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	ctx := context.Background()
	g := rig{scripts: scriptstore.New(db), events: NewStore(db)}
	sc, v := g.savedScript(ctx, t, "on-sale")
	other, _ := g.savedScript(ctx, t, "on-sale-audit")
	shop, _, err := g.events.AddHandler(ctx, NewHandler{ScriptID: sc.ID, Source: "shop", Actor: "jane@example.com"})
	require.NoError(t, err)
	assert.Nil(t, shop.NotRun)
	for _, id := range []string{sc.ID, other.ID} {
		_, _, err = g.events.AddHandler(ctx, NewHandler{ScriptID: id, Source: "esp", Actor: "jane@example.com"})
		require.NoError(t, err)
	}

	l := pq.NewListener(dsn, time.Second, time.Minute, nil)
	t.Cleanup(func() { _ = l.Close() })
	require.NoError(t, l.Listen(BindingsChannel))

	at := time.Now().UTC().Truncate(time.Millisecond)
	for i, id := range []string{"ev1", "ev2", "ev3"} {
		require.NoError(t, g.events.RecordNotRun(ctx, "shop", Bound{ScriptID: sc.ID}, NotRun{Count: 1, EventID: id, ReceivedAt: at.Add(time.Duration(i) * time.Second), Reason: "the script is disabled"}))
	}
	kept, err := g.events.HandlerByID(ctx, shop.ID)
	require.NoError(t, err)
	require.NotNil(t, kept.NotRun)
	assert.Equal(t, 3, kept.NotRun.Count)
	assert.Equal(t, "ev3", kept.NotRun.EventID)
	assert.True(t, at.Add(2*time.Second).Equal(kept.NotRun.ReceivedAt))

	// Every handler of a source whose scripts could not be read keeps it.
	require.NoError(t, g.events.RecordNotRun(ctx, "esp", Bound{}, NotRun{Count: 2, EventID: "e2", ReceivedAt: at, Reason: reasonNotRead}))
	all, err := g.events.Handlers(ctx, HandlerFilter{Source: "esp"})
	require.NoError(t, err)
	require.Len(t, all, 2)
	for _, one := range all {
		require.NotNil(t, one.NotRun)
		assert.Equal(t, 2, one.NotRun.Count)
	}

	got, err := g.events.EnqueueEvents(ctx, eventRuns(sc, v, "shop", "ev4"), 100)
	require.NoError(t, err)
	assert.Equal(t, EventEnqueue{Enqueued: 1}, got)
	kept, err = g.events.HandlerByID(ctx, shop.ID)
	require.NoError(t, err)
	assert.Nil(t, kept.NotRun, "a run that starts clears it")
	esp, err := g.events.Handlers(ctx, HandlerFilter{ScriptIDs: []string{sc.ID}, Source: "esp"})
	require.NoError(t, err)
	require.Len(t, esp, 1)
	assert.NotNil(t, esp[0].NotRun, "the script's handler for another source keeps its own")

	// Nothing recorded above, and no clear, dropped a replica's map: the first
	// thing heard is what this test says itself.
	_, err = db.ExecContext(ctx, `SELECT pg_notify($1, 'end')`, BindingsChannel)
	require.NoError(t, err)
	select {
	case n := <-l.Notify:
		require.NotNil(t, n)
		assert.Equal(t, "end", n.Extra)
	case <-time.After(10 * time.Second):
		t.Fatal("no NOTIFY was heard")
	}
}
