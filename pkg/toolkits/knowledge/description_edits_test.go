package knowledge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// TestUpdateDescription_AnchoredEdits holds #2984: edits change one part of the
// current description, a rollback restores it, an anchor that matches nothing
// writes nothing, and a stale base_version is refused.
func TestUpdateDescription_AnchoredEdits(t *testing.T) {
	csStore := &spyChangesetStore{}
	cat := testCatalog()
	tk := newApplyToolkit(t, &fullSpyStore{}, csStore, cat)
	applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Detail: "Orders, refreshed daily from the shop."})
	applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Target: "column:amount", Detail: "In cents, daily"})

	_, cs := applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Edits: []textpatch.Edit{{Find: "daily", Replace: "hourly"}}})
	assert.Equal(t, "Orders, refreshed hourly from the shop.", cat.Aspects(testDataset).Description)
	assert.Equal(t, "In cents, daily", cat.Aspects(catalog.ColumnRef(testDataset, "amount")).Description, "only the target changed")

	rollbackOK(t, tk, cs.ID)
	assert.Equal(t, "Orders, refreshed daily from the shop.", cat.Aspects(testDataset).Description)

	applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Target: "column:amount", Edits: []textpatch.Edit{{Find: "daily", Replace: "hourly"}}})
	assert.Equal(t, "In cents, hourly", cat.Aspects(catalog.ColumnRef(testDataset, "amount")).Description)

	for name, ch := range map[string]ApplyChange{
		"anchor matches nothing": {ChangeType: "update_description", Edits: []textpatch.Edit{{Find: "weekly", Replace: "x"}}},
		"stale base_version":     {ChangeType: "update_description", BaseVersion: 1, Edits: []textpatch.Edit{{Find: "daily", Replace: "x"}}},
		"detail and edits":       {ChangeType: "update_description", Detail: "x", Edits: []textpatch.Edit{{Find: "daily", Replace: "x"}}},
		"edits on another type":  {ChangeType: "add_tag", Detail: "x", Edits: []textpatch.Edit{{Find: "daily", Replace: "x"}}},
		"negative base_version":  {ChangeType: "update_description", BaseVersion: -1, Edits: []textpatch.Edit{{Find: "daily", Replace: "x"}}},
	} {
		before := len(csStore.Changesets)
		res, _, err := tk.handleApplyKnowledge(ctxWithUser("u", "s", "admin"), nil, applyKnowledgeInput{
			Action: "apply", EntityURN: testEntityURN, Changes: []ApplyChange{ch},
		})
		require.NoError(t, err, name)
		assert.True(t, res.IsError, name)
		assert.Len(t, csStore.Changesets, before, name+": nothing recorded")
		assert.Equal(t, "Orders, refreshed daily from the shop.", cat.Aspects(testDataset).Description, name+": nothing written")
	}

	hist, err := cat.History(t.Context(), testDataset, catalog.AspectDescription)
	require.NoError(t, err)
	require.NotEmpty(t, hist)
	applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", BaseVersion: hist[0].Version, Edits: []textpatch.Edit{{Find: "daily", Replace: "weekly"}}})
	assert.Equal(t, "Orders, refreshed weekly from the shop.", cat.Aspects(testDataset).Description)
}
