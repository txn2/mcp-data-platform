//go:build integration

package attrstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestChoicesOfProjectsRealDB (#3711): what is on for the work of a project is
// the nearest choice at it or above it, three levels deep, and a choice that
// says what the ones above say is not kept.
func TestChoicesOfProjectsRealDB(t *testing.T) {
	db := testdb.New(t)
	s := New(db)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by, parent_id) VALUES ('top', 'Top', 'o@example.com', NULL), ('mid', 'Mid', 'o@example.com', 'top'), ('low', 'Low', 'o@example.com', 'mid'), ('other', 'Other', 'o@example.com', NULL)`,
		`INSERT INTO attribute_groups (id, key, label, kinds) VALUES ('g', 'g', 'G', '{work_item,epic}'), ('h', 'h', 'H', '{work_item}')`,
		`INSERT INTO portal_knowledge_pages (id, title, project_id, work_kind) SELECT 'w_' || id, id, id, 'work_item' FROM projects`,
		`INSERT INTO project_work (page_id, project_id, kind, number, epic_id) SELECT 'w_' || p.id, p.id, 'work_item', 50, (SELECT page_id FROM project_work e WHERE e.project_id = p.id LIMIT 1) FROM projects p`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	turn := func(project string, on bool) {
		t.Helper()
		require.NoError(t, s.Turn(ctx, attribute.Switch{Project: project, GroupID: "g", Kind: "work_item", On: on}, "lead@example.com", nil))
	}
	rows := func() (n int) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_attribute_groups`).Scan(&n))
		return n
	}
	on := func() []string {
		in, err := s.OnIn(ctx, "g")
		require.NoError(t, err)
		assert.Empty(t, in["epic"])
		return in["work_item"]
	}
	turn("other", false)
	assert.Zero(t, rows(), "off is what it had")
	turn("top", true)
	assert.Equal(t, []string{"low", "mid", "top"}, on())
	turn("low", true)
	assert.Equal(t, 1, rows(), "low follows")
	turn("mid", false)
	assert.Equal(t, []string{"top"}, on(), "the nearest choice stands for low")
	turn("low", true)
	assert.Equal(t, []string{"low", "top"}, on())
	chosen, err := s.Switches(ctx, "low")
	require.NoError(t, err)
	assert.Equal(t, []attribute.Switch{{Project: "low", GroupID: "g", Kind: "work_item", On: true}}, chosen)
	work, err := s.Work(ctx, "work_item", "g")
	require.NoError(t, err)
	assert.Equal(t, []string{"w_low", "w_top"}, work)
	work, err = s.Work(ctx, "work_item", "")
	require.NoError(t, err)
	assert.Len(t, work, 4)
	carried, err := s.Carried(ctx, "work_item", []string{"w_low", "w_mid"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"w_low": {"g"}}, carried)

	// What goes with a choice fails with it.
	down := errors.New("no history")
	require.ErrorIs(t, s.Turn(ctx, attribute.Switch{Project: "mid", GroupID: "g", Kind: "work_item", On: true}, "", func(context.Context, *sql.Tx) error { return down }), down)
	assert.Equal(t, []string{"low", "top"}, on())
	require.Error(t, s.Turn(ctx, attribute.Switch{Project: "mid", GroupID: "gone", Kind: "work_item", On: true}, "", nil))

	// An archived item takes no value.
	_, err = db.ExecContext(ctx, `INSERT INTO attributes (id, group_id, key, label, type) VALUES ('a', 'g', 'a', 'A', 'text')`)
	require.NoError(t, err)
	set := func(item string) error {
		return s.Write(ctx, attribute.Change{Kind: "work_item", ItemID: item, By: "m@example.com", Set: map[string][]attribute.Entry{"a": {{Text: "x"}}}})
	}
	require.NoError(t, set("w_low"))
	var refused *attribute.RefusedError
	_, err = db.ExecContext(ctx, `UPDATE project_work SET archived_at = NOW() WHERE page_id = 'w_top'`)
	require.NoError(t, err)
	require.ErrorAs(t, set("w_top"), &refused)
	assert.Contains(t, refused.Msg, "archived")
}
