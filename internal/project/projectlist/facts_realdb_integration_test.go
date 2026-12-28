//go:build integration

package projectlist

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestTheWorkOfProjectsIsCountedRealDB (#3315, #3316): open and late work of the
// projects asked for, without what is closed, archived or deleted; the project
// above is named and its work is not counted.
func TestTheWorkOfProjectsIsCountedRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	run := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	run(`INSERT INTO projects (id, name, created_by, parent_id) VALUES ('prj_up', 'Store openings', 'priya@example.com', NULL), ('prj_a', 'Harbor Street', 'priya@example.com', 'prj_up')`)
	item := func(id, projectID, state, due string) {
		t.Helper()
		run(`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_by, project_id, work_kind) VALUES ($1, $1, $1, '', 'priya@example.com', $2, 'work_item')`, id, projectID)
		run(`INSERT INTO project_work (page_id, project_id, kind, number) VALUES ($1, $2, 'work_item', (SELECT COUNT(*) + 1 FROM project_work))`, id, projectID)
		for attr, v := range map[string]string{"atr_work_state": state, "atr_work_due": due} {
			if v != "" {
				run(`INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, position, text_value, match_text, set_by) VALUES ($1, 'knowledge_page', $2, $3, 0, $4, $4, 'priya@example.com')`, id+attr, id, attr, v)
			}
		}
	}
	item("kp_late", "prj_a", "ato_work_todo", "2026-12-23")
	item("kp_today", "prj_a", "", "2026-12-24")
	item("kp_closed", "prj_a", "ato_work_closed", "2026-12-01")
	item("kp_archived", "prj_a", "ato_work_todo", "2026-12-01")
	item("kp_deleted", "prj_a", "ato_work_todo", "2026-12-01")
	item("kp_above", "prj_up", "ato_work_todo", "2026-12-01")
	run(`UPDATE project_work SET archived_at = NOW() WHERE page_id = 'kp_archived'`)
	run(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'kp_deleted'`)

	got, err := Facts(ctx, db, []string{"prj_a"}, "2026-12-24")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "prj_up", got["prj_a"].Parent)
	assert.NotEmpty(t, got["prj_a"].Key)
	assert.Equal(t, []int{2, 1}, []int{got["prj_a"].Open, got["prj_a"].Late})
	assert.Equal(t, []int{0, 0}, []int{got["prj_up"].Open, got["prj_up"].Late}, "the work above is not the reader's to count")
}

// TestOpenedProjectsAreTheReadersOwnRealDB (#3663): when one person opened
// projects, without the opens of others and of other kinds.
func TestOpenedProjectsAreTheReadersOwnRealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	for _, open := range [][]any{{"sub-priya", "project", "prj_a", at}, {"sub-priya", "asset", "asset_1", at}, {"sub-sam", "project", "prj_b", at}} {
		_, err := db.ExecContext(ctx, `INSERT INTO portal_opens (user_id, target_type, target_id, last_opened_at) VALUES ($1, $2, $3, $4)`, open...)
		require.NoError(t, err)
	}
	got, err := Opened(ctx, db, "sub-priya")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.True(t, got["prj_a"].Equal(at))
}
