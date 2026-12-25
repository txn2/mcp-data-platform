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

// betweenStore does something after a record was read and before it is written.
type betweenStore struct {
	memstore.Store
	then func()
}

func (s betweenStore) Get(ctx context.Context, id string) (*memstore.Record, error) {
	r, err := s.Store.Get(ctx, id)
	s.then()
	return r, err
}

// An insight that is approved while its author changes it stays as it was
// approved.
func TestUpdateWritesOnWhatItRead_RealDB(t *testing.T) {
	db := testdb.New(t)
	kept := memstore.NewPostgresStore(db)
	require.NoError(t, kept.Insert(t.Context(), memstore.Record{
		ID: "m1", CreatedBy: "user@example.com", Persona: "analyst", Dimension: memstore.DimensionKnowledge, Content: "Orders are counted when paid.",
		Category: "general", Confidence: "high", Source: "user", Status: memstore.StatusActive, Metadata: map[string]any{memstore.MetaKeyInsightStatus: memstore.InsightStatusPending},
	}))
	then := func() {}
	tk := newTestToolkit(betweenStore{Store: kept, then: func() { then() }}, nil)
	change := func(text string) bool {
		result, _, err := tk.handleManage(ctxWithPC("user@example.com", "analyst"), nil, manageInput{Command: "update", ID: "m1", Content: text})
		require.NoError(t, err)
		return !result.IsError
	}
	assert.True(t, change("Orders are counted when they are paid."))
	then = func() {
		_, err := db.Exec(`UPDATE memory_records SET metadata = metadata || '{"insight_status":"approved"}', updated_at = NOW() WHERE id = 'm1'`)
		require.NoError(t, err)
	}
	assert.False(t, change("Orders are never counted at all."))
	now, err := kept.Get(t.Context(), "m1")
	require.NoError(t, err)
	assert.Equal(t, "Orders are counted when they are paid.", now.Content)
}
