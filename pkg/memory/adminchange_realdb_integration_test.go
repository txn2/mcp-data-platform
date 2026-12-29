//go:build integration

package memory

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Every change of a record that an administrator makes keeps who it was, with
// and without metadata of its own, and leaves its author. A record written
// without metadata holds JSON null, which a plain merge turns into an array.
func TestAdministratorsChangesKeepWhoMadeThem_RealDB(t *testing.T) {
	store := NewPostgresStore(testdb.New(t))
	admin := ByAdministrator(t.Context(), adminAddress)
	for change, do := range map[string]func(id string) error{
		"update":    func(id string) error { return store.Update(admin, id, RecordUpdate{Content: "Stores close at ten."}) },
		"delete":    func(id string) error { return store.Delete(admin, id) },
		"supersede": func(id string) error { return store.Supersede(admin, id, "another") },
	} {
		for name, meta := range map[string]map[string]any{"bare": nil, "noted": {"topic": "stores"}} {
			id := change + "-" + name
			require.NoError(t, store.Insert(t.Context(), Record{
				ID: id, CreatedBy: "ann@example.com", Persona: "analyst", Dimension: DimensionPreference, Content: "Stores close at nine.",
				Category: "general", Confidence: "high", Source: "user", Status: StatusActive, Metadata: meta,
			}))
			require.NoError(t, do(id), id)
			got, err := store.Get(t.Context(), id)
			require.NoError(t, err, id)
			by, at, ok := got.AdminChange()
			require.True(t, ok, id)
			assert.Equal(t, adminAddress, by, id)
			assert.WithinDuration(t, got.UpdatedAt, at, lastWithin, id)
			assert.Equal(t, "ann@example.com", got.CreatedBy, id)
			assert.Equal(t, meta["topic"], got.Metadata["topic"], id)
			last, _ := got.LastChange()
			assert.Equal(t, adminAddress, last, id)
		}
	}
}

// Its author's own changes name no administrator, and metadata merges into a
// record that has none.
func TestUpdateOfARecordWithoutMetadata_RealDB(t *testing.T) {
	store := NewPostgresStore(testdb.New(t))
	require.NoError(t, store.Insert(t.Context(), Record{
		ID: "m1", CreatedBy: "ann@example.com", Dimension: DimensionPreference, Content: "Stores close at nine.", Source: "user", Status: StatusActive,
	}))
	require.NoError(t, store.Update(t.Context(), "m1", RecordUpdate{Metadata: map[string]any{"topic": "stores"}}))
	got, err := store.Get(t.Context(), "m1")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"topic": "stores"}, got.Metadata)
}

// An administrator's update of nothing writes nothing, not even who sent it.
func TestAdministratorsUpdateOfNothing_RealDB(t *testing.T) {
	store := NewPostgresStore(testdb.New(t))
	require.NoError(t, store.Insert(t.Context(), Record{
		ID: "m1", CreatedBy: "ann@example.com", Dimension: DimensionPreference, Content: "Stores close at nine.", Source: "user", Status: StatusActive,
	}))
	before, err := store.Get(t.Context(), "m1")
	require.NoError(t, err)
	require.ErrorContains(t, store.Update(ByAdministrator(t.Context(), adminAddress), "m1", RecordUpdate{}), "no fields to update")
	after, err := store.Get(t.Context(), "m1")
	require.NoError(t, err)
	assert.Equal(t, before, after)
}
