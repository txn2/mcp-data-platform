//go:build integration

package memory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A write that says which version it began from is refused when somebody
// changed the record since, and changes nothing.
func TestMemoryStore_Update_RealDB_FromAnOlderVersion(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	store := NewPostgresStore(db)
	require.NoError(t, store.Insert(ctx, Record{ID: "m1", CreatedBy: "ana@example.com", Persona: "analyst", Dimension: "knowledge", Content: "Sales are nét.", Category: "business_context", Confidence: "medium", Source: "user", Status: StatusActive}))
	read, err := store.Get(ctx, "m1")
	require.NoError(t, err)
	var sum string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT "+TextSumSQL("content")+" FROM memory_records WHERE id = 'm1'").Scan(&sum))
	assert.Equal(t, read.Version(), read.VersionOf(sum), "a list that does not read the text knows the same version")

	from := WithVersion(ctx, read.Version())
	require.NoError(t, store.Update(from, "m1", RecordUpdate{Content: "Sales are gross.", Based: true}))
	var newer *basedon.StaleError
	require.ErrorAs(t, store.Update(from, "m1", RecordUpdate{Content: "Sales are net.", Based: true}), &newer)
	assert.Equal(t, "ana@example.com", newer.By)
	now, err := store.Get(ctx, "m1")
	require.NoError(t, err)
	assert.Equal(t, "Sales are gross.", now.Content)
	require.NoError(t, store.Update(from, "m1", RecordUpdate{Content: "Sales are net."}), "a write of the platform's own begins from none")
	assert.Error(t, store.Update(from, "gone", RecordUpdate{Content: "x", Based: true}))
}
