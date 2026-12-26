package promptedit

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// kept is a step as it is read back.
func kept(t *testing.T, s step) json.RawMessage {
	t.Helper()
	out, err := json.Marshal(s)
	require.NoError(t, err)
	return out
}

func TestWhoTakesAChangeOfPromptsBack(t *testing.T) {
	d, ctx := newDesk(t), context.Background()
	hers := kept(t, step{Prompts: []state{{ID: theirs}, {ID: "deleted"}}})
	require.NoError(t, d.mayRestore(ctx, "Lena@Example.com", "", hers))
	require.ErrorIs(t, d.mayRestore(ctx, sam, "", hers), undo.ErrNotAllowed, "they are not his")
	d.store.fail["GetByID"] = errDown
	require.ErrorIs(t, d.mayRestore(ctx, lena, "", hers), errDown)

	byAdmin := kept(t, step{Admin: true})
	require.NoError(t, d.mayRestore(ctx, admin.Email, "", byAdmin))
	d.IsAdmin = func(context.Context) bool { return false }
	require.ErrorIs(t, d.mayRestore(ctx, admin.Email, "", byAdmin), undo.ErrNotAllowed, "they are no administrator any more")
	d.IsAdmin = nil
	require.ErrorIs(t, d.mayRestore(ctx, admin.Email, "", byAdmin), undo.ErrNotAllowed)
	require.Error(t, d.mayRestore(ctx, lena, "", json.RawMessage(`[`)))
	require.Error(t, d.restore(ctx, lena, "", json.RawMessage(`[`)))
}

func TestPromptsGetBackWhatTheyHad(t *testing.T) {
	d, ctx := newDesk(t), context.Background()
	was := stateOf(d.store.prompts[shared])
	was.After, was.ShareID = day, "share-1"
	// Since the change it is off, and assistants do not find it.
	delete(d.served.names, "monthly")
	d.db.ExpectBegin()
	d.db.ExpectExec("UPDATE prompts SET owner_email").
		WithArgs(shared, day, lena, prompt.ScopeGlobal, sqlmock.AnyArg(), true, prompt.StatusApproved, "", nil, nil, "", "", "", false, "", sqlmock.AnyArg(), "", "", nil, 0).
		WillReturnResult(sqlmock.NewResult(0, 1))
	d.db.ExpectCommit()
	require.NoError(t, d.restore(ctx, admin.Email, "", kept(t, step{Admin: true, Prompts: []state{*was}})))
	assert.Equal(t, []string{"share-1"}, d.shares.revoked, "the share the change made ends")
	assert.True(t, d.served.names["monthly"])
	require.NoError(t, d.db.ExpectationsWereMet())
}

func TestAChangeIsTakenBackForAllOrNone(t *testing.T) {
	both := step{Admin: true, Prompts: []state{{ID: shared}, {ID: forStaff, ShareID: "share-1"}}}
	for name, tc := range map[string]struct {
		second func(e *sqlmock.ExpectedExec)
		want   error
	}{
		"changed since":           {func(e *sqlmock.ExpectedExec) { e.WillReturnResult(sqlmock.NewResult(0, 0)) }, undo.ErrChanged},
		"its name is taken":       {func(e *sqlmock.ExpectedExec) { e.WillReturnError(&pq.Error{Code: "23505"}) }, undo.ErrChanged},
		"the database is failing": {func(e *sqlmock.ExpectedExec) { e.WillReturnError(errDown) }, errDown},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDesk(t)
			d.db.ExpectBegin()
			d.db.ExpectExec("UPDATE prompts").WillReturnResult(sqlmock.NewResult(0, 1))
			tc.second(d.db.ExpectExec("UPDATE prompts"))
			d.db.ExpectRollback()
			require.ErrorIs(t, d.restore(context.Background(), admin.Email, "", kept(t, both)), tc.want)
			assert.Empty(t, d.shares.revoked)
			require.NoError(t, d.db.ExpectationsWereMet())
		})
	}
}

func TestAPromptThatIsGoneStaysGone(t *testing.T) {
	d, ctx := newDesk(t), context.Background()
	require.ErrorIs(t, d.restore(ctx, admin.Email, "", kept(t, step{Admin: true, Prompts: []state{{ID: "deleted"}}})), undo.ErrChanged)
	require.ErrorIs(t, d.restore(ctx, sam, "", kept(t, step{Prompts: []state{{ID: theirs}}})), undo.ErrChanged, "it went to somebody else since")
	d.db.ExpectBegin().WillReturnError(errDown)
	require.ErrorIs(t, d.restore(ctx, admin.Email, "", kept(t, step{Admin: true, Prompts: []state{{ID: shared}}})), errDown)
	d.db.ExpectBegin()
	d.db.ExpectExec("UPDATE prompts").WillReturnResult(sqlmock.NewResult(0, 1))
	d.db.ExpectCommit().WillReturnError(errDown)
	require.ErrorIs(t, d.restore(ctx, admin.Email, "", kept(t, step{Admin: true, Prompts: []state{{ID: shared}}})), errDown)
	d.store.fail["GetByID"] = errDown
	require.ErrorIs(t, d.restore(ctx, admin.Email, "", kept(t, step{Prompts: []state{{ID: shared}}})), errDown)
}

func TestAStepHoldsNothingOfTheText(t *testing.T) {
	d := newDesk(t)
	d.store.prompts[theirs].Content = "a text nobody else reads"
	raw := string(kept(t, step{Prompts: []state{*stateOf(d.store.prompts[theirs])}}))
	assert.NotContains(t, raw, "nobody else reads")
	assert.Contains(t, raw, prompt.StatusDraft)
}
