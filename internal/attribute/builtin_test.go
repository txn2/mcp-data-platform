package attribute_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// builtinRepo is a store that holds client-project as a built-in group, as
// migration 000335 holds what an epic and a work item carry.
type builtinRepo struct{ attribute.Repo }

func (b builtinRepo) Groups(ctx context.Context) ([]attribute.Group, error) {
	groups, err := b.Repo.Groups(ctx)
	for i := range groups {
		groups[i].Builtin = groups[i].Key == "client-project"
	}
	return groups, err
}

// TestBuiltinGroupsAreLocked (#3259): no administrator renames, changes,
// reorders, merges or deletes a built-in group or its attributes, and nobody
// sets its values, adds it or removes it through the attribute API: they change
// through the epic or work item, which keeps their rules and history.
func TestBuiltinGroupsAreLocked(t *testing.T) {
	s := filled(t)
	s.Repo = builtinRepo{Repo: s.Repo}
	var r *attribute.RefusedError

	_, err := s.SaveGroup(ctx, admin, attribute.Group{Key: "client-project", Label: "Renamed", Kinds: []string{project}}, false)
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "is built in")
	_, err = s.SaveAttribute(ctx, admin, "client-project", attribute.Attribute{Label: "Another", Type: attribute.TypeText}, true)
	require.ErrorAs(t, err, &r)
	_, err = s.Merge(ctx, admin, "client-project.service-level", "priority", "standard")
	require.ErrorAs(t, err, &r)
	groups, err := s.Catalog(ctx, admin)
	require.NoError(t, err)
	keys := make([]string, 0, len(groups))
	for _, g := range groups {
		keys = append(keys, g.Key)
	}
	require.GreaterOrEqual(t, len(keys), 2)
	require.NoError(t, s.OrderGroups(ctx, admin, keys), "an order that leaves the built-in group in place goes through")
	at := slices.Index(keys, "client-project")
	moved := slices.Delete(slices.Clone(keys), at, at+1)
	moved = slices.Insert(moved, (at+1)%len(keys), "client-project")
	require.ErrorAs(t, s.OrderGroups(ctx, admin, moved), &r, "an order that moves it is refused")
	require.ErrorAs(t, s.OrderAttributes(ctx, admin, "client-project", []string{"billing-code"}), &r)
	require.ErrorAs(t, s.DeleteGroup(ctx, admin, "client-project"), &r)

	require.ErrorAs(t, s.Set(ctx, lead, project, "a", raw(`{"client-project": {"billing-code": "X-1"}}`)), &r)
	assert.Contains(t, r.Msg, "set on the epic or work item itself")
	require.ErrorAs(t, s.Set(ctx, lead, project, "a", attribute.Edit{RemoveGroup: "client-project"}), &r)
	require.ErrorAs(t, s.Set(ctx, lead, project, "b", attribute.Edit{AddGroup: "client-project"}), &r)

	groups, err = s.Catalog(ctx, admin)
	require.NoError(t, err)
	for _, g := range groups {
		assert.Equal(t, g.Key == "client-project", g.Builtin, g.Key)
	}
}
