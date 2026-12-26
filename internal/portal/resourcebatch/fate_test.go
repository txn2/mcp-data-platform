package resourcebatch

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestForGood: the call decides, and a script that says nothing deletes for good.
func TestForGood(t *testing.T) {
	yes, no := true, false
	person, script := t.Context(), mcpcontext.WithSource(t.Context(), mcpcontext.SourceScript)
	assert.False(t, ForGood(person, nil))
	assert.True(t, ForGood(script, nil))
	assert.True(t, ForGood(person, &yes))
	assert.False(t, ForGood(script, &no))
}

func TestFate(t *testing.T) {
	f := FateOf(false, 48*time.Hour)
	require.NotNil(t, f.PurgeAt)
	assert.WithinDuration(t, time.Now().Add(48*time.Hour), *f.PurgeAt, time.Minute)
	assert.Contains(t, f.Says(RestoreFile, "its reference"), "In Trash until "+f.PurgeAt.Format("2 January 2006"))
	assert.Contains(t, FateOf(false, 0).Says(RestoreFile, "x"), "until somebody deletes it for good", "a deployment that never empties Trash")
	gone := FateOf(true, 48*time.Hour)
	assert.Nil(t, gone.PurgeAt)
	assert.NotContains(t, gone.Says(RestoreFile, "x"), "restore")
	assert.Equal(t, true, Item(gone, "asset_id", "Asset", "a1")["permanent"])
	assert.Contains(t, Item(f, "asset_id", "Asset", "a1"), "purge_at")
}

func TestWhatADeleteSays(t *testing.T) {
	uses := []string{"1 asset references it"}
	assert.Contains(t, Refusal("ref", Holds{Assets: 1}, nil), "Not deleted: 1 asset references this file.")
	assert.Contains(t, Refusal("ref", Holds{Assets: 1, More: true}, []string{"a.b"}), "the table a.b is registered over it")
	assert.Contains(t, Refusal("ref", Holds{}, []string{"a.b", "a.c"}), "2 tables are registered over it: a.b, a.c")
	assert.Contains(t, Deleted(FateOf(true, 0), "mcp://x", "r1", uses, []string{"a.b"}), "table registered over it was unregistered with it: a.b.")
	assert.Contains(t, Deleted(Fate{}, "mcp://x", "r1", nil, []string{"a.b", "a.c"}), "The 2 tables registered over it")
	assert.Contains(t, Message(FateOf(true, 0), 3, 2, 1, 1), "Deleted 2 of 3 files. Deleted for good")
	assert.NotContains(t, Message(FateOf(true, 0), 1, 0, 1, 0), "for good")
	require.Error(t, RequireAddress(" ", ""))
	require.NoError(t, RequireAddress("a", ""))
}
