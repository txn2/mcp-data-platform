//go:build integration

package apprmoves

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestMoveApprovalIsUsedOnce_RealDB is #3753: an approval is used by the
// transaction that makes the move. A second one that runs at the same time
// waits for it and finds the approval used, and one that is rolled back leaves
// it as it was.
func TestMoveApprovalIsUsedOnce_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	svc, moves := &approval.Service{Store: approval.NewPostgresStore(db)}, Store{DB: db}
	_, err := db.ExecContext(ctx, `INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'shop', 'jane@example.com', 'jane@example.com')`)
	require.NoError(t, err)
	r, err := svc.SubmitApplicationIdentity(ctx, approval.Actor{Email: "jane@example.com"}, approval.SubmitApplicationIdentity{
		Purpose: approval.PurposeApplicationRelease, ApplicationID: "app_1", Application: "shop", Environment: "prod", Release: 5,
		Stamp: "m5", Rendering: "The owner of the application asks to promote release 5 of application shop from dev to prod.",
	})
	require.NoError(t, err)
	begin := func() (use func() error, commit, undo func()) {
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		return func() error { return moves.Use(ctx, tx, r.ID) }, func() { assert.NoError(t, tx.Commit()) }, func() { assert.NoError(t, tx.Rollback()) }
	}
	use, _, undo := begin()
	require.ErrorIs(t, use(), ErrUsed, "a request that waits is no approval")
	undo()
	assert.Empty(t, moves.Unused(ctx, "app_1", "prod"))

	_, err = svc.Decide(ctx, approval.Actor{Email: admin, Admin: true}, r.ID, approval.DecisionApprove, "")
	require.NoError(t, err)
	got := moves.Unused(ctx, "app_1", "prod")
	require.Len(t, got, 1)
	assert.Equal(t, []any{r.ID, "m5", 5, admin}, []any{got[0].ID, got[0].Stamp, got[0].Release, got[0].By})
	assert.False(t, got[0].At.IsZero())

	use, _, undo = begin()
	require.NoError(t, use())
	undo()
	assert.Len(t, moves.Unused(ctx, "app_1", "prod"), 1, "a move that failed did not use it")

	use, commit, _ := begin()
	require.NoError(t, use())
	second := make(chan error, 1)
	go func() {
		again, _, undo := begin()
		defer undo()
		second <- again()
	}()
	commit()
	require.ErrorIs(t, <-second, ErrUsed)
	assert.Empty(t, moves.Unused(ctx, "app_1", "prod"))
}
