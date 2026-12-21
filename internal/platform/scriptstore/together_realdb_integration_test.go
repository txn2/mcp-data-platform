//go:build integration

package scriptstore

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/savedtogether"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// saved is n scripts of one owner, as they are stored.
func saved(t *testing.T, s *Store, n int) []*script.Script {
	t.Helper()
	out := make([]*script.Script, 0, n)
	for i := range n {
		sc := newScript(fmt.Sprintf("orders-%d", i), "jane@example.com")
		require.NoError(t, s.Create(context.Background(), sc, testAuthor))
		out = append(out, reread(t, s, sc.ID))
	}
	return out
}

func reread(t *testing.T, s *Store, id string) *script.Script {
	t.Helper()
	sc, err := s.GetByID(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, sc)
	return sc
}

// editsOf changes each script's source, with one summary.
func editsOf(scripts []*script.Script, source string) []script.Edit {
	out := make([]script.Edit, 0, len(scripts))
	for _, sc := range scripts {
		after := *sc
		after.Source, after.ChangeSummary, after.ChangeAgreedBy = source, "Reads the new table.", "jane@example.com"
		out = append(out, script.Edit{Before: sc, After: &after, Author: testAuthor})
	}
	return out
}

// TestRealDB_UpdateTogetherSavesEveryScriptAsOneChange (#3200): each script
// gets its version, each version names the others, and one deleted later is
// counted in the others' history.
func TestRealDB_UpdateTogetherSavesEveryScriptAsOneChange(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	scripts := saved(t, s, 3)
	agent := mcpcontext.WithSource(ctx, mcpcontext.SourceMCP)
	require.NoError(t, s.UpdateTogether(agent, editsOf(scripts, "def main():\n    print(2)\n")))

	for i, sc := range scripts {
		assert.Equal(t, 2, reread(t, s, sc.ID).Version)
		history, err := s.ListVersions(ctx, sc.ID)
		require.NoError(t, err)
		require.Len(t, history, 2)
		assert.Equal(t, "Reads the new table.", history[0].ChangeSummary)
		assert.NotNil(t, history[0].ChangeAgreedAt)
		assert.Nil(t, history[1].SavedTogether, "a version saved alone")
		assert.Equal(t, []bool{true, false}, []bool{history[0].ByAgent, history[1].ByAgent})
		together := history[0].SavedTogether
		require.NotNil(t, together)
		assert.Zero(t, together.Others)
		require.Len(t, together.Scripts, 3)
		assert.Equal(t, savedtogether.Script{ID: sc.ID, Name: sc.Name, Version: 2}, together.Scripts[0], "script %d reads its own first", i)
	}

	_, err := s.Delete(ctx, scripts[2].ID)
	require.NoError(t, err)
	history, err := s.ListVersions(ctx, scripts[0].ID)
	require.NoError(t, err)
	assert.Equal(t, 1, history[0].SavedTogether.Others)
	assert.Len(t, history[0].SavedTogether.Scripts, 2)
}

// TestRealDB_UpdateTogetherSavesAllOrNone: one script changed since it was
// read, or an edit the database refuses, leaves every script where it was.
func TestRealDB_UpdateTogetherSavesAllOrNone(t *testing.T) {
	db := testdb.New(t)
	s, ctx := New(db), context.Background()
	scripts := saved(t, s, 3)
	at := func(when string, versions ...int) {
		t.Helper()
		for i, sc := range scripts {
			assert.Equal(t, versions[i], reread(t, s, sc.ID).Version, "%s: script %d", when, i)
		}
	}

	// A change that writes no version, a script turned off, still refuses it.
	off := *scripts[1]
	off.Enabled = false
	require.NoError(t, s.Update(ctx, &off))
	err := s.UpdateTogether(ctx, editsOf(scripts, "def main():\n    print(2)\n"))
	require.ErrorIs(t, err, script.ErrVersionConflict)
	require.ErrorContains(t, err, "orders-1")
	at("a script changed since it was read", 1, 1, 1)

	scripts[1] = reread(t, s, scripts[1].ID)
	refused := editsOf(scripts, "def main():\n    print(2)\n")
	refused[2].After.Name = refused[0].After.Name
	require.Error(t, s.UpdateTogether(ctx, refused))
	at("an edit the database refuses", 1, 1, 1)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM script_versions WHERE change_id IS NOT NULL`).Scan(&rows))
	assert.Zero(t, rows)

	// A change of one script alone is not a change of several.
	require.NoError(t, s.UpdateTogether(ctx, editsOf(scripts[:1], "def main():\n    print(3)\n")))
	at("one script", 2, 1, 1)
	var id sql.NullString
	require.NoError(t, db.QueryRowContext(ctx, `SELECT change_id FROM script_versions WHERE script_id = $1 AND version = 2`, scripts[0].ID).Scan(&id))
	assert.False(t, id.Valid)
}

// TestRealDB_UpdateTogetherOverlapping: calls over a script in common, sent at
// once in opposite orders, do not deadlock, and of each pair exactly one saves.
func TestRealDB_UpdateTogetherOverlapping(t *testing.T) {
	s, ctx := New(testdb.New(t)), context.Background()
	scripts := saved(t, s, 3)
	for round := range 10 {
		for i := range scripts {
			scripts[i] = reread(t, s, scripts[i].ID)
		}
		sets := [][]*script.Script{{scripts[0], scripts[1], scripts[2]}, {scripts[2], scripts[1], scripts[0]}}
		errs := make([]error, len(sets))
		var both sync.WaitGroup
		for i, set := range sets {
			both.Go(func() {
				errs[i] = s.UpdateTogether(ctx, editsOf(set, fmt.Sprintf("def main():\n    print(%d)\n", 100*(round+1)+i)))
			})
		}
		both.Wait()
		won, lost := 0, 1
		if errs[0] != nil {
			won, lost = 1, 0
		}
		require.NoError(t, errs[won])
		require.ErrorIs(t, errs[lost], script.ErrVersionConflict)
		for _, sc := range scripts {
			got := reread(t, s, sc.ID)
			assert.Equal(t, round+2, got.Version)
			assert.Contains(t, got.Source, fmt.Sprintf("print(%d)", 100*(round+1)+won))
		}
	}
}
