//go:build integration

package memory

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	memstore "github.com/txn2/mcp-data-platform/pkg/memory"
)

// An administrator updates, archives and consolidates what another person
// wrote, which stays that person's, and nobody else does any of it (#3703).
func TestAdministratorChangesAnothersMemory_RealDB(t *testing.T) {
	kept := memstore.NewPostgresStore(testdb.New(t))
	tk := newTestToolkit(kept, nil)
	notifier := &countingNotifier{}
	tk.SetIndexNotifier(notifier)
	note := func(id, author string) {
		require.NoError(t, kept.Insert(t.Context(), memstore.Record{
			ID: id, CreatedBy: author, Persona: "analyst", Dimension: memstore.DimensionPreference, Content: "Call the tool list_tables first.",
			Category: "general", Confidence: "high", Source: "user", Status: memstore.StatusActive,
		}))
	}
	for _, id := range []string{"fix", "drop", "keep", "copy"} {
		note(id, "ann@example.com")
	}
	note("bens", "ben@example.com")
	get := func(id string) *memstore.Record {
		r, err := kept.Get(t.Context(), id)
		require.NoError(t, err)
		return r
	}
	send := func(ctx context.Context, in manageInput) (string, bool) {
		result, _, err := tk.handleManage(ctx, nil, in)
		require.NoError(t, err)
		says, _ := extractJSON(t, result)["error"].(string)
		return says, !result.IsError
	}
	changes := []manageInput{
		{Command: "update", ID: "fix", Content: "Call the tool search first."},
		{Command: "forget", ID: "drop"},
		{Command: "consolidate", ID: "keep", DuplicateID: "copy"},
	}
	before := map[string]*memstore.Record{}
	for _, id := range []string{"fix", "drop", "keep", "copy"} {
		before[id] = get(id)
	}
	for _, in := range changes {
		says, done := send(ctxWithPC("ben@example.com", "analyst"), in)
		assert.False(t, done, in.Command)
		assert.Contains(t, says, "your own memories", in.Command)
	}
	for id, was := range before {
		assert.Equal(t, was, get(id), "a refused change writes nothing")
	}
	says, done := send(adminCtx(), manageInput{Command: "consolidate", ID: "bens", DuplicateID: "copy"})
	assert.False(t, done, "ann could not read what replaces hers")
	assert.Contains(t, says, "two people")
	assert.Equal(t, before["copy"], get("copy"))

	for _, in := range changes {
		says, done := send(adminCtx(), in)
		assert.True(t, done, "%s: %s", in.Command, says)
	}
	assert.Equal(t, "Call the tool search first.", get("fix").Content)
	assert.Equal(t, []string{"fix"}, notifier.ids, "the new text is indexed")
	assert.Equal(t, memstore.StatusArchived, get("drop").Status)
	assert.Equal(t, memstore.StatusSuperseded, get("copy").Status)
	for _, id := range []string{"fix", "drop", "copy"} {
		r := get(id)
		by, _, _ := r.AdminChange()
		assert.Equal(t, "dana@example.com", by, id)
		assert.Equal(t, "ann@example.com", r.CreatedBy, id)
	}
	assert.Equal(t, before["keep"], get("keep"), "the one that is kept stays as it was")
}
