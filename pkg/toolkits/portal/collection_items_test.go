package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// summarizingCollectionStore adds the one-query section counts the
// PostgreSQL store answers a listing with.
type summarizingCollectionStore struct {
	*inMemoryCollectionStore
	err   error
	calls int
}

func (s *summarizingCollectionStore) SectionSummaries(_ context.Context, ids []string, _ string) (map[string][]portaldomain.SectionSummary, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	out := map[string][]portaldomain.SectionSummary{}
	for _, id := range ids {
		for _, sec := range s.sections[id] {
			out[id] = append(out[id], portaldomain.SectionSummary{ID: sec.ID, Title: sec.Title, ItemCount: len(sec.Items)})
		}
	}
	return out, nil
}

// collectionWithSections is a store holding c1, owned by user1, with a
// "Findings" section of a1 and a2 and a "Notes" section of a3.
func collectionWithSections() *inMemoryCollectionStore {
	cs := newInMemoryCollectionStore()
	cs.collections["c1"] = portal.Collection{ID: "c1", OwnerID: "user1", OwnerEmail: "user1@example.com", Name: "Mine"}
	cs.sections["c1"] = []portal.CollectionSection{
		{ID: "s1", Title: "Findings", Items: []portal.CollectionItem{{ID: "i1", SectionID: "s1", AssetID: "a1"}, {ID: "i2", SectionID: "s1", AssetID: "a2"}}},
		{ID: "s2", Title: "Notes", Items: []portal.CollectionItem{{ID: "i3", SectionID: "s2", AssetID: "a3"}}},
	}
	return cs
}

func TestListCollections_ReportsSectionsAndItemCounts(t *testing.T) {
	ctx := collCtx("user1", "user1@example.com")
	for _, summarize := range []bool{true, false} {
		cs := collectionWithSections()
		cs.collections["c2"] = portal.Collection{ID: "c2", OwnerID: "user1", Name: "Empty"}
		var store portal.CollectionStore = cs
		sum := &summarizingCollectionStore{inMemoryCollectionStore: cs}
		if summarize {
			store = sum
		}
		tk := toolkitWithCollections(cs)
		tk.collectionStore = store
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{Action: "list_collections"})
		require.NoError(t, err)
		require.False(t, res.IsError)
		byID := map[string]map[string]any{}
		for _, c := range extractJSON(t, res)["collections"].([]any) { //nolint:errcheck // test assertion
			m := c.(map[string]any) //nolint:errcheck // test assertion
			id, ok := m["id"].(string)
			require.True(t, ok, "every collection has an id")
			byID[id] = m
		}
		assert.InDelta(t, 3, byID["c1"]["item_count"], 0)
		sections := byID["c1"]["sections"].([]any) //nolint:errcheck // test assertion
		require.Len(t, sections, 2)
		assert.Equal(t, map[string]any{"id": "s1", "title": "Findings", "item_count": float64(2)}, sections[0])
		assert.InDelta(t, 0, byID["c2"]["item_count"], 0)
		assert.Equal(t, []any{}, byID["c2"]["sections"], "an empty collection lists [] sections, never null")
		if summarize {
			assert.Equal(t, 1, sum.calls, "one query for the page")
		}
	}

	t.Run("a summary failure is reported", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		tk.collectionStore = &summarizingCollectionStore{inMemoryCollectionStore: cs, err: errors.New("db down")}
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{Action: "list_collections"})
		require.NoError(t, err)
		assert.True(t, res.IsError)
	})
}
