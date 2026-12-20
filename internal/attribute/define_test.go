package attribute_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
)

var admin = attributetest.Admin

// TestDefinitionsTakeAnAdministrator: nobody else defines, orders, merges or
// counts.
func TestDefinitionsTakeAnAdministrator(t *testing.T) {
	s, _ := service(t)
	for what, call := range map[string]func() error{
		"group": func() error { _, err := s.SaveGroup(ctx, lead, attribute.Group{}, true); return err },
		"attribute": func() error {
			_, err := s.SaveAttribute(ctx, lead, "client-project", attribute.Attribute{}, true)
			return err
		},
		"merge": func() error {
			_, err := s.Merge(ctx, lead, "client-project.service-level", "standard", "priority")
			return err
		},
		"groups":     func() error { return s.OrderGroups(ctx, lead, nil) },
		"attributes": func() error { return s.OrderAttributes(ctx, lead, "client-project", nil) },
		"catalog":    func() error { _, err := s.Catalog(ctx, lead); return err },
	} {
		require.ErrorIs(t, call(), attribute.ErrNotAllowed, what)
	}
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
		return s.SaveAttribute(ctx, admin, "client-project", a, isNew)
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
	_, err = s.SaveAttribute(ctx, admin, "none", attribute.Attribute{Label: "X", Type: "text"}, true)
	require.ErrorContains(t, err, "no attribute group")
}

// TestRetiredAttribute: it leaves the items that hold nothing for it, stays on
// the ones that do, and takes no new value.
func TestRetiredAttribute(t *testing.T) {
	s := filled(t)
	require.NoError(t, s.Set(ctx, lead, project, "b", attribute.Edit{AddGroup: "client-project"}))
	_, err := s.SaveAttribute(ctx, admin, "client-project", attribute.Attribute{Key: "billing-code", Label: "Billing code", Type: "text", Retired: true}, true)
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
