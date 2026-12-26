//go:build integration

package feedbackapi

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// People who read the same message and write at the same time: one is stored,
// each other learns what was written, by a message, a status or a request to
// validate alike.
func TestRealDB_OneOfManyWritersIsStored(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	seedAsset(t, db, "asset_cmp", realdbThreadOwner)
	store := threads.NewPostgresThreadStore(db)
	_, err := store.CreateThread(ctx, threads.Thread{
		ID: "thr_cmp", Kind: threads.ThreadKindQuestion, TargetType: portaldomain.TargetTypeAsset, AssetID: "asset_cmp",
		AuthorID: "a", AuthorEmail: "a@example.com",
	}, threads.ThreadEvent{ID: "evt_first", ThreadID: "thr_cmp", EventType: threads.EventTypeComment, AuthorID: "a", AuthorEmail: "a@example.com", Body: "why?"})
	require.NoError(t, err)

	const writers = 6
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		who := string(rune('p' + i))
		wg.Go(func() {
			_, errs[i] = store.(threads.Comparing).ReadUpTo(threads.Reader{After: "evt_first", ID: who}).AppendEvent(ctx, threads.ThreadEvent{
				ID: "evt_" + who, ThreadID: "thr_cmp", EventType: threads.EventTypeComment, AuthorID: who, AuthorEmail: who + "@example.com", Body: "from " + who,
			})
		})
	}
	wg.Wait()
	events, err := store.ListEvents(ctx, "thr_cmp")
	require.NoError(t, err)
	require.Len(t, events, 2, "one of them is stored")
	won := events[1]
	stored := 0
	for _, err := range errs {
		if err == nil {
			stored++
			continue
		}
		var o *threads.OvertakenError
		require.ErrorAs(t, err, &o)
		assert.Equal(t, won.ID, o.Last.ID)
		assert.Equal(t, won.ID, o.Newest)
		assert.Equal(t, won.Body, o.Last.Body)
		assert.NotEmpty(t, o.Status)
	}
	assert.Equal(t, 1, stored)

	resolved := threads.ThreadStatusResolved
	late := store.(threads.Comparing).ReadUpTo(threads.Reader{After: "evt_first", ID: "z"})
	var o *threads.OvertakenError
	require.ErrorAs(t, late.UpdateThread(ctx, "thr_cmp", threads.ThreadUpdate{Status: &resolved}, "z", "z@example.com"), &o)
	require.ErrorAs(t, late.RequestValidation(ctx, "thr_cmp", "z", "z@example.com"), &o)
	got, err := store.GetThread(ctx, "thr_cmp")
	require.NoError(t, err)
	assert.NotEqual(t, resolved, got.Status)
	assert.NotEqual(t, threads.ValidationStatePending, got.ValidationState)

	// Whoever wrote last, has read it all, or names nothing is not in their own way.
	for _, r := range []threads.Reader{{After: "evt_first", ID: won.AuthorID}, {After: won.ID, ID: "z"}, {ID: "z"}, {After: "evt_unknown", ID: "z"}} {
		assert.NoError(t, store.(threads.Comparing).ReadUpTo(r).UpdateThread(ctx, "thr_cmp", threads.ThreadUpdate{}, r.ID, ""))
	}
}
