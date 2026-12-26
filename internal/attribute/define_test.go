package attribute_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/attribute/usecount"
)

var admin = attributetest.Admin

// TestDefinitionsTakeAnAdministrator: nobody else defines, orders, merges or
// counts.
func TestDefinitionsTakeAnAdministrator(t *testing.T) {
	s, _ := service(t)
	for what, call := range map[string]func() error{
		"group": func() error { _, err := s.SaveGroup(ctx, lead, attribute.Group{}, true); return err },
		"attribute": func() error {
			_, err := s.SaveConfirmed(ctx, lead, "client-project", attribute.Attribute{}, nil)
			return err
		},
		"merge": func() error {
			_, err := s.Merge(ctx, lead, "client-project.service-level", "standard", "priority")
			return err
		},
		"delete":                       func() error { return s.DeleteGroup(ctx, lead, "client-project") },
		"delete one that is not there": func() error { return s.DeleteGroup(ctx, lead, "none") },
		"groups":                       func() error { return s.OrderGroups(ctx, lead, nil) },
		"attributes":                   func() error { return s.OrderAttributes(ctx, lead, "client-project", nil) },
		"catalog":                      func() error { _, err := s.Catalog(ctx, lead); return err },
	} {
		require.ErrorIs(t, call(), attribute.ErrNotAllowed, what)
	}
}

// TestDeleteGroup: a group items use is refused with how many and how, and
// one none uses goes with its attributes, recorded by name.
func TestDeleteGroup(t *testing.T) {
	s := filled(t)
	recorded := []map[string]any{}
	s.Record = func(_ context.Context, _ attribute.Who, action string, detail map[string]any) {
		if action == "delete_attribute_group" {
			recorded = append(recorded, detail)
		}
	}
	var inUse *attribute.InUseError
	require.ErrorAs(t, s.DeleteGroup(ctx, admin, "client-project"), &inUse)
	assert.Contains(t, inUse.Error(), "use")
	assert.Empty(t, recorded)
	require.ErrorIs(t, s.DeleteGroup(ctx, admin, "none"), attribute.ErrNotFound)

	g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Launch checks", Kinds: []string{"site"}}, true)
	require.NoError(t, err)
	_, err = s.SaveConfirmed(ctx, admin, g.Key, attribute.Attribute{Label: "Reviewer", Type: attribute.TypePerson}, nil)
	require.NoError(t, err)
	require.NoError(t, s.DeleteGroup(ctx, admin, g.Key))
	assert.Equal(t, []map[string]any{{"group": "launch-checks", "label": "Launch checks"}}, recorded)
	groups, err := s.Catalog(ctx, admin)
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(groups, func(g attribute.Group) bool { return g.Key == "launch-checks" }))
	require.ErrorIs(t, s.DeleteGroup(ctx, admin, g.Key), attribute.ErrNotFound)

	s, held := service(t)
	held.Err = errors.New("down")
	require.ErrorIs(t, s.DeleteGroup(ctx, admin, "client-project"), held.Err)
}

// used is a store whose delete finds the group used, or fails.
type used struct {
	attribute.Repo
	usage usecount.Usage
	err   error
}

func (u used) DeleteGroup(context.Context, string) (usecount.Usage, error) { return u.usage, u.err }

// TestDeleteGroupSaysWhatUsesIt: the refusal counts the items that have the
// group, the projects a group on every project has a value on, and the items it
// was removed from that keep one.
func TestDeleteGroupSaysWhatUsesIt(t *testing.T) {
	const clearFirst = " Clear them first, or retire its attributes to stop them being offered."
	for _, tc := range []struct {
		everywhere     bool
		added, holding map[string]int
		says           string
	}{
		{false, map[string]int{"project": 14}, map[string]int{"site": 1}, "15 items use it: 14 projects have the group, and 1 site it was removed from still holds a value."},
		{false, map[string]int{"knowledge_page": 1}, nil, "1 item uses it: 1 knowledge page has the group."},
		{false, map[string]int{"site": 2, "project": 1}, map[string]int{"asset": 3}, "6 items use it: 1 project and 2 sites have the group, and 3 assets it was removed from still hold a value."},
		{true, nil, map[string]int{"project": 2, "site": 1}, "3 items use it: 2 projects hold a value, and 1 site it was removed from still holds a value."},
		{true, nil, map[string]int{"project": 1}, "1 item uses it: 1 project holds a value."},
		{false, map[string]int{"elsewhere": 1}, nil, "1 item uses it: 1 elsewhere has the group."},
	} {
		s, _ := service(t)
		g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Billing", Kinds: []string{"project", "site"}, EveryProject: tc.everywhere}, true)
		require.NoError(t, err)
		s.Repo = used{Repo: s.Repo, usage: usecount.Usage{Added: tc.added, Holding: tc.holding}}
		err = s.DeleteGroup(ctx, admin, g.Key)
		var inUse *attribute.InUseError
		require.ErrorAs(t, err, &inUse)
		assert.Equal(t, tc.says+clearFirst, inUse.Msg)
	}
	s, _ := service(t)
	s.Repo = used{Repo: s.Repo, err: errors.New("down")}
	require.EqualError(t, s.DeleteGroup(ctx, admin, "client-project"), "down")
}

// TestSaveGroup: a key made from the name that never changes, the names that
// look alike, and what is refused.
func TestSaveGroup(t *testing.T) {
	s, _ := service(t)
	kinds := []string{"site"}
	g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: " Equipment review ", Kinds: kinds}, false)
	require.NoError(t, err)
	assert.Equal(t, "equipment-review", g.Key)
	assert.Equal(t, attribute.Readers, g.Visibility)
	g.Label, g.Kinds = "Kit review", []string{"site", "project"}
	g, err = s.SaveGroup(ctx, admin, *g, false)
	require.NoError(t, err)
	assert.Equal(t, "equipment-review", g.Key)

	_, err = s.SaveGroup(ctx, admin, attribute.Group{Label: "client projects", Kinds: kinds}, false)
	var alike *attribute.AlikeError
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, "Client project", alike.Names[0].Group)
	g, err = s.SaveGroup(ctx, admin, attribute.Group{Label: "client project", Kinds: kinds}, true)
	require.NoError(t, err)
	assert.Equal(t, "client-project-2", g.Key)

	for _, bad := range []attribute.Group{
		{Label: "", Kinds: kinds},
		{Label: "--", Kinds: kinds},
		{Label: "X"},
		{Label: "X", Kinds: []string{"dataset"}},
		{Label: "X", Kinds: kinds, EveryProject: true},
		{Label: "X", Kinds: kinds, Visibility: "team"},
		{Key: "none", Label: "X", Kinds: kinds},
	} {
		_, err := s.SaveGroup(ctx, admin, bad, true)
		var r *attribute.RefusedError
		require.ErrorAs(t, err, &r, "%+v", bad)
	}
}

// TestSaveAttribute: the type stays while a value is held, options are added
// and retired and never lost, and a name that looks like one in use is named.
func TestSaveAttribute(t *testing.T) {
	s := filled(t)
	save := func(a attribute.Attribute, isNew bool) (*attribute.Attribute, error) {
		if isNew {
			return s.SaveConfirmed(ctx, admin, "client-project", a, nil)
		}
		return s.SaveAttribute(ctx, admin, "client-project", a, nil)
	}
	_, err := save(attribute.Attribute{Label: "Biling codes", Type: "text"}, false)
	var alike *attribute.AlikeError
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, "Billing code", alike.Names[0].Attribute)
	a, err := save(attribute.Attribute{Label: "Biling codes", Type: "text"}, true)
	require.NoError(t, err)
	assert.Equal(t, "biling-codes", a.Key)

	_, err = save(attribute.Attribute{Key: "billing-code", Label: "Billing code", Type: "number"}, true)
	require.ErrorContains(t, err, "its type stays")
	require.NoError(t, s.Set(ctx, lead, project, "a", raw(`{"client-project": {"email": ["a@example.com", "b@example.com"]}}`)))
	_, err = save(attribute.Attribute{Key: "email", Label: "Email", Type: "email"}, true)
	require.ErrorContains(t, err, "keeps several")

	level := attribute.Attribute{Key: "service-level", Label: "Level", Type: "choice", Options: []attribute.Option{
		{Key: "priority", Label: "Priority", Aliases: []string{"Prio", "Prio", ""}, Retired: true}, {Label: "Gold"},
	}}
	_, err = save(level, false)
	require.NoError(t, err)
	level.Options = []attribute.Option{{Label: "Golds"}}
	_, err = save(level, false)
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, "Gold", alike.Names[0].Option)
	level.Options = []attribute.Option{{Label: "Rush", Aliases: []string{"prio"}}}
	_, err = save(level, true)
	require.ErrorContains(t, err, "two options are spelled")

	assert.Equal(t, []string{"Priority"}, shown(t, s, member, "a")["service-level"], "a retired option stays where it is held")
	card, err := s.Of(ctx, member, project, "a")
	require.NoError(t, err)
	for _, v := range card.Groups[0].Attributes {
		if v.Key == "service-level" {
			assert.Equal(t, []attribute.Choice{{Key: "gold", Label: "Gold"}, {Key: "standard", Label: "Standard"}}, v.Options)
			assert.True(t, v.Values[0].Retired)
		}
	}
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"service-level": "priority"}}`)), "the one it holds may stay")
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"service-level": "gold"}}`)))
	require.ErrorContains(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"service-level": "priority"}}`)), "Level")

	for _, bad := range []attribute.Attribute{
		{Label: "", Type: "text"},
		{Label: "X", Type: "blob"},
		{Label: "X", Type: "date", Multiple: true},
		{Label: "X", Type: "choice"},
		{Label: "X", Type: "money", Currency: "dollars"},
		{Label: "X", Type: "text", Visibility: "team"},
		{Key: "none", Label: "X", Type: "text"},
		{Label: "X", Type: "choice", Options: []attribute.Option{{Label: ""}}},
	} {
		_, err := save(bad, true)
		var r *attribute.RefusedError
		require.ErrorAs(t, err, &r, "%+v", bad)
	}
	_, err = s.SaveConfirmed(ctx, admin, "none", attribute.Attribute{Label: "X", Type: "text"}, nil)
	require.ErrorContains(t, err, "no attribute group")
}

// TestRetiredAttribute: it leaves the items that hold nothing for it, stays on
// the ones that do, and takes no new value.
func TestRetiredAttribute(t *testing.T) {
	s := filled(t)
	require.NoError(t, s.Set(ctx, lead, project, "b", attribute.Edit{AddGroup: "client-project"}))
	_, err := s.SaveConfirmed(ctx, admin, "client-project", attribute.Attribute{Key: "billing-code", Label: "Billing code", Type: "text", Retired: true}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"ACME-2041"}, shown(t, s, lead, "a")["billing-code"])
	assert.NotContains(t, shown(t, s, lead, "b"), "billing-code")
	require.ErrorContains(t, s.Set(ctx, lead, project, "a", raw(`{"client-project": {"billing-code": "X"}}`)), "no longer in use")
}

// TestMerge: every value moves, and every spelling of the option that went
// means the one that stayed.
func TestMerge(t *testing.T) {
	s := filled(t)
	a, err := s.Merge(ctx, admin, "client-project.service-level", "priority", "standard")
	require.NoError(t, err)
	require.Len(t, a.Options, 1)
	assert.Equal(t, []string{"Priority", "Prio"}, a.Options[0].Aliases)
	assert.Equal(t, []string{"Standard"}, shown(t, s, lead, "a")["service-level"])
	require.NoError(t, s.Set(ctx, lead, project, "a", raw(`{"client-project": {"service-level": "PRIORITY"}}`)))
	assert.Equal(t, []string{"Standard"}, shown(t, s, lead, "a")["service-level"])
	for _, bad := range [][3]string{
		{"client-project.none", "a", "b"},
		{"none.x", "a", "b"},
		{"client-project.service-level", "standard", "standard"},
		{"client-project.service-level", "none", "standard"},
	} {
		_, err := s.Merge(ctx, admin, bad[0], bad[1], bad[2])
		require.Error(t, err)
	}
}

// TestOrderAndCounts: the order an administrator sets, and how many items hold
// each group, attribute and option.
func TestOrderAndCounts(t *testing.T) {
	s := filled(t)
	require.NoError(t, s.OrderGroups(ctx, admin, []string{"project-details", "client-project"}))
	require.NoError(t, s.OrderAttributes(ctx, admin, "client-project", []string{
		"rate", "billing-code", "email", "phone-numbers", "start", "service-level", "warehouse", "sponsor",
	}))
	require.Error(t, s.OrderGroups(ctx, admin, []string{"none"}))
	require.Error(t, s.OrderAttributes(ctx, admin, "none", nil))
	require.Error(t, s.OrderAttributes(ctx, admin, "client-project", []string{"none"}))
	groups, err := s.Catalog(ctx, admin)
	require.NoError(t, err)
	require.Len(t, groups, 2)
	client := groups[1]
	assert.Equal(t, "client-project", client.Key)
	assert.Equal(t, map[string]int{"project": 1, "site": 0, "asset": 0}, client.Uses)
	assert.Equal(t, "rate", client.Attributes[0].Key)
	assert.Equal(t, 1, *client.Attributes[0].Uses)
	assert.Equal(t, 0, *client.Attributes[7].Uses)
	assert.Equal(t, 1, *client.Attributes[5].Options[1].Uses)

	open, err := s.Definitions(ctx, member, "")
	require.NoError(t, err)
	text, err := json.Marshal(open)
	require.NoError(t, err)
	assert.NotContains(t, string(text), `"uses"`)
}
