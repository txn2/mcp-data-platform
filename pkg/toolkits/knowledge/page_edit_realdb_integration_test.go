//go:build integration

package knowledge

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// An edit of a stored page, its rollback, and the version the store holds the
// write to (#2917).
func TestPageEdit_RealDB(t *testing.T) {
	db := testdb.New(t)
	pages := knowledgepage.NewPostgresStoreSearcher(db)
	changesets := NewPostgresChangesetStore(db)
	tk, err := New("test", NewMemoryInsightAdapter(memory.NewPostgresStore(db)))
	require.NoError(t, err)
	tk.SetApplyConfig(ApplyConfig{Enabled: true}, changesets, nil)
	tk.SetPageWriter(pages)
	ctx := ctxWithUser("admin@example.com", "sess", "admin")

	for id, slug := range map[string]string{"page-1": "guide", "page-2": ""} {
		require.NoError(t, pages.Insert(ctx, knowledgepage.Page{
			ID: id, Slug: slug, Title: "Guide", Summary: "How", Body: "Call at noon.", Tags: []string{"ops"}, CreatedEmail: "admin@example.com",
		}))
		res, _, err := tk.handleApplyKnowledge(ctx, &mcp.CallToolRequest{}, applyKnowledgeInput{
			Action: actionApply, Sink: sinkKnowledgePage,
			Page: &pagePromotionInput{ID: id, BaseVersion: 1, Edits: []textpatch.Edit{{Find: "noon", Replace: "one"}}},
		})
		require.NoError(t, err)
		require.False(t, res.IsError, "%v", res.Content)
		page, err := pages.Get(context.Background(), id)
		require.NoError(t, err)
		assert.Equal(t, "Call at one.", page.Body)
		assert.Equal(t, []any{"Guide", "How", slug}, []any{page.Title, page.Summary, page.Slug})
		assert.Contains(t, page.Tags, "ops")

		target := "kp:" + slug
		if slug == "" {
			target = "kp:" + id
		}
		list, _, err := changesets.ListChangesets(ctx, ChangesetFilter{EntityURN: target})
		require.NoError(t, err)
		require.Len(t, list, 1)
		res, _, err = tk.handleApplyKnowledge(ctx, &mcp.CallToolRequest{}, applyKnowledgeInput{Action: actionRollback, ChangesetID: list[0].ID, Confirm: true})
		require.NoError(t, err)
		require.False(t, res.IsError, "%v", res.Content)
		page, err = pages.Get(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "Call at noon.", page.Body)

		body := "stale"
		require.ErrorIs(t, pages.Update(ctx, id, knowledgepage.Update{Body: &body, BaseVersion: 1}), knowledgepage.ErrVersionMoved)
	}
}
