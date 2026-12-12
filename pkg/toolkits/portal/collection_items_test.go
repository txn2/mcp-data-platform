package portal

import (
	"context"
	"errors"
	"fmt"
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

func sectionAssets(sec portal.CollectionSection) []string {
	ids := make([]string, 0, len(sec.Items))
	for _, it := range sec.Items {
		ids = append(ids, it.AssetID)
	}
	return ids
}

func TestAddToCollection(t *testing.T) {
	ctx := collCtx("user1", "user1@example.com")

	t.Run("adds into an existing section and keeps every other item", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "findings",
			AssetIDs: []string{"asset-a", "a1", "victim", "asset-a", " "},
		})
		require.NoError(t, err)
		require.False(t, res.IsError, extractError(t, res))
		out := extractJSON(t, res)
		assert.Equal(t, []any{"asset-a"}, out["applied"])
		skipped := out["skipped"].([]any) //nolint:errcheck // test assertion
		require.Len(t, skipped, 2)
		assert.Equal(t, map[string]any{"asset_id": "a1", "reason": skipAlreadyInSection}, skipped[0])
		assert.Equal(t, map[string]any{"asset_id": "victim", "reason": skipNoAccess}, skipped[1])

		got := cs.sections["c1"]
		require.Len(t, got, 2)
		assert.Equal(t, []string{"a1", "a2", "asset-a"}, sectionAssets(got[0]))
		assert.Equal(t, "i1", got[0].Items[0].ID, "existing item ids are kept")
		assert.Equal(t, []string{"a3"}, sectionAssets(got[1]))
	})

	t.Run("makes the section at the end when there is none by that title", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "Appendix", AssetIDs: []string{"asset-b"},
		})
		require.NoError(t, err)
		require.False(t, res.IsError)
		got := cs.sections["c1"]
		require.Len(t, got, 3)
		assert.Equal(t, "Appendix", got[2].Title)
		assert.NotEmpty(t, got[2].ID)
		assert.Equal(t, []string{"asset-b"}, sectionAssets(got[2]))
	})

	t.Run("writes nothing when every asset is skipped", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "Fresh", AssetIDs: []string{"victim"},
		})
		require.NoError(t, err)
		require.False(t, res.IsError)
		assert.Contains(t, extractJSON(t, res)["message"], "Nothing changed")
		assert.Len(t, cs.sections["c1"], 2, "the new section is not made for nothing")
	})

	t.Run("another person's collection is refused", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(collCtx("user2", "user2@example.com"), nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "Findings", AssetIDs: []string{"victim"},
		})
		require.NoError(t, err)
		assert.True(t, res.IsError)
		assert.Contains(t, extractError(t, res), "your own collections")
	})

	t.Run("a store failure is reported", func(t *testing.T) {
		cs := collectionWithSections()
		cs.setSectErr = errors.New("db down")
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "Findings", AssetIDs: []string{"asset-a"},
		})
		require.NoError(t, err)
		assert.True(t, res.IsError)
	})

	t.Run("a missing collection is refused", func(t *testing.T) {
		tk := toolkitWithCollections(newInMemoryCollectionStore())
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionAddToCollection, CollectionID: "nope", SectionTitle: "S", AssetIDs: []string{"a1"},
		})
		require.NoError(t, err)
		assert.True(t, res.IsError)
	})
}

func TestRemoveFromCollection(t *testing.T) {
	ctx := collCtx("user1", "user1@example.com")

	t.Run("takes assets out of one section and leaves the rest", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionRemoveFromCollection, CollectionID: "c1", SectionTitle: "Findings", AssetIDs: []string{"a1", "a3"},
		})
		require.NoError(t, err)
		require.False(t, res.IsError)
		out := extractJSON(t, res)
		assert.Equal(t, []any{"a1"}, out["applied"])
		assert.Equal(t, []any{map[string]any{"asset_id": "a3", "reason": skipNotInSection}}, out["skipped"])
		got := cs.sections["c1"]
		assert.Equal(t, []string{"a2"}, sectionAssets(got[0]))
		assert.Equal(t, []string{"a3"}, sectionAssets(got[1]))
	})

	t.Run("an unknown section is refused", func(t *testing.T) {
		cs := collectionWithSections()
		tk := toolkitWithCollections(cs)
		res, _, err := tk.handleManageAsset(ctx, nil, manageAssetInput{
			Action: actionRemoveFromCollection, CollectionID: "c1", SectionTitle: "Missing", AssetIDs: []string{"a1"},
		})
		require.NoError(t, err)
		assert.True(t, res.IsError)
		assert.Contains(t, extractError(t, res), "no section titled")
	})
}

func TestSectionEditRefusal(t *testing.T) {
	many := make([]string, maxCollectionAssets+1)
	cases := []struct {
		in   manageAssetInput
		want string
	}{
		{manageAssetInput{SectionTitle: "S", AssetIDs: []string{"a"}}, "collection_id is required"},
		{manageAssetInput{CollectionID: "c", AssetIDs: []string{"a"}}, "section_title is required"},
		{manageAssetInput{CollectionID: "c", SectionTitle: "S"}, "asset_ids is required"},
		{manageAssetInput{CollectionID: "c", SectionTitle: "S", AssetIDs: many}, "at most 500"},
		{manageAssetInput{CollectionID: "c", SectionTitle: "S", AssetIDs: []string{"a"}}, ""},
	}
	for _, tc := range cases {
		got := sectionEditRefusal(tc.in, actionAddToCollection)
		if tc.want == "" {
			assert.Empty(t, got)
			continue
		}
		assert.Contains(t, got, tc.want)
	}
}

func TestAddToCollection_RespectsSectionLimits(t *testing.T) {
	cs := collectionWithSections()
	tk := toolkitWithCollections(cs)
	assets := tk.assetStore.(*inMemoryAssetStore) //nolint:errcheck // test fixture
	ids := make([]string, 0, portaldomain.MaxItemsPerSection+1)
	for i := range portaldomain.MaxItemsPerSection + 1 {
		id := fmt.Sprintf("bulk-%03d", i)
		ids = append(ids, id)
		assets.assets[id] = portal.Asset{ID: id, OwnerID: "user1", OwnerEmail: "user1@example.com"}
	}
	res, _, err := tk.handleManageAsset(collCtx("user1", "user1@example.com"), nil, manageAssetInput{
		Action: actionAddToCollection, CollectionID: "c1", SectionTitle: "Big", AssetIDs: ids,
	})
	require.NoError(t, err)
	assert.True(t, res.IsError, "a section over the item limit is refused")
	assert.Contains(t, extractError(t, res), "Nothing was changed")
	assert.Len(t, cs.sections["c1"], 2, "nothing was written")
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

func TestUniqueIDs(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, uniqueIDs([]string{" a", "b", "a", "", "b "}))
	assert.Equal(t, []string{}, uniqueIDs(nil))
}
