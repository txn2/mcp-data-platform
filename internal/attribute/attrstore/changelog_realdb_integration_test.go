//go:build integration

package attrstore

import (
	"context"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_DefinitionsAreInTheChangeLog: every save of a group, of what is
// in it and of the order is recorded with its author, and one based on an
// older version of the group changes nothing.
func TestRealDB_DefinitionsAreInTheChangeLog(t *testing.T) {
	ctx := configlog.WithAuthor(context.Background(), admin.Email)
	db := testdb.New(t)
	s := service(db)
	define(t, s)
	const key = groupKey + "client-project"
	newest := func(key string) (version, action, by string, fields []string) {
		t.Helper()
		require.NoError(t, db.QueryRowContext(ctx, `SELECT id::text, action, COALESCE(changed_by, ''), fields FROM config_changelog
			WHERE kind = 'setting' AND key = $1 ORDER BY id DESC LIMIT 1`, key).Scan(&version, &action, &by, pq.Array(&fields)))
		return version, action, by, fields
	}
	opened, action, by, fields := newest(key)
	assert.Equal(t, "update", action)
	assert.Equal(t, admin.Email, by)
	assert.Equal(t, []string{"attributes"}, fields)

	group := attribute.Group{Key: "client-project", Label: "Client project", Description: "Billed to", Kinds: []string{"project", "site"}}
	_, err := s.SaveGroup(basedon.With(ctx, opened), admin, group, false)
	require.NoError(t, err)
	_, _, _, fields = newest(key)
	assert.Equal(t, []string{"description"}, fields)

	stale := basedon.With(ctx, opened)
	var older *basedon.StaleError
	level := attribute.Attribute{Key: "service-level", Label: "Service level", Type: attribute.TypeChoice}
	_, err = s.SaveConfirmed(stale, admin, "client-project", level, nil)
	require.ErrorAs(t, err, &older)
	assert.Equal(t, admin.Email, older.By)
	_, err = s.Merge(stale, admin, "client-project.service-level", "priority", "standard")
	require.ErrorAs(t, err, &older)
	require.ErrorAs(t, s.OrderAttributes(stale, admin, "client-project", []string{"rate"}), &older)
	require.ErrorAs(t, s.DeleteGroup(stale, admin, "client-project"), &older)

	require.NoError(t, s.Set(ctx, lead, "project", "prj_a", attribute.Edit{AddGroup: "client-project", Attributes: edit(filled).Attributes}))
	now, _, _, _ := newest(key)
	got, err := s.SaveAttribute(basedon.With(ctx, now), admin, "client-project", level, []attribute.Merging{{From: "priority", Into: "standard"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"Priority", "Prio"}, got.Options[0].Aliases)
	assert.Equal(t, []string{"Standard"}, held(t, s, lead, "prj_a")["service-level"])

	groups, err := s.Catalog(ctx, admin)
	require.NoError(t, err)
	keys := make([]string, 0, len(groups))
	for _, g := range groups {
		keys = append(keys, g.Key)
	}
	require.NoError(t, s.OrderGroups(ctx, admin, keys))
	_, _, _, fields = newest(groupKey + orderKey)
	assert.Equal(t, []string{"position"}, fields)

	g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Empty", Kinds: []string{"site"}}, true)
	require.NoError(t, err)
	_, action, _, _ = newest(groupKey + g.Key)
	assert.Equal(t, "create", action)
	require.NoError(t, s.DeleteGroup(ctx, admin, g.Key))
	_, action, by, _ = newest(groupKey + g.Key)
	assert.Equal(t, "delete", action)
	assert.Equal(t, admin.Email, by)
}
