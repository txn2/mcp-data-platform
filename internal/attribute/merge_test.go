package attribute_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// TestSavingMergesOptions: options become others in the same step as the rest
// of the save, and a merge that names no two options changes nothing.
func TestSavingMergesOptions(t *testing.T) {
	s := filled(t)
	level := attribute.Attribute{Key: "service-level", Label: "Level", Type: "choice", Options: []attribute.Option{
		{Key: "standard", Label: "Usual"}, {Key: "priority", Label: "Priority", Aliases: []string{"Prio"}},
	}}
	for _, wrong := range []attribute.Merging{{From: "priority", Into: "priority"}, {From: "none", Into: "standard"}, {From: "priority"}} {
		_, err := s.SaveAttribute(ctx, admin, "client-project", level, []attribute.Merging{wrong})
		var refused *attribute.RefusedError
		require.ErrorAs(t, err, &refused, "%+v", wrong)
	}
	assert.Equal(t, []string{"Priority"}, shown(t, s, member, "a")["service-level"])

	got, err := s.SaveAttribute(ctx, admin, "client-project", level, []attribute.Merging{{From: "priority", Into: "standard"}})
	require.NoError(t, err)
	require.Len(t, got.Options, 1)
	assert.Equal(t, "Usual", got.Options[0].Label)
	assert.Equal(t, []string{"Priority", "Prio"}, got.Options[0].Aliases)
	assert.Equal(t, []string{"Usual"}, shown(t, s, member, "a")["service-level"])
}

// TestAChangedNameIsComparedToo: a group's or an attribute's new name that
// looks like another's is named, its own old name is not.
func TestAChangedNameIsComparedToo(t *testing.T) {
	s := filled(t)
	var alike *attribute.AlikeError
	_, err := s.SaveAttribute(ctx, admin, "client-project", attribute.Attribute{Key: "email", Label: "Billing codes", Type: "email", Multiple: true}, nil)
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, "Billing code", alike.Names[0].Attribute)
	_, err = s.SaveAttribute(ctx, admin, "client-project", attribute.Attribute{Key: "billing-code", Label: "Billing codes", Type: "text"}, nil)
	require.NoError(t, err, "only its own old name is near")

	g, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Launch checks", Kinds: []string{"site"}}, false)
	require.NoError(t, err)
	renamed := attribute.Group{Key: g.Key, Label: "Client projects", Kinds: []string{"site"}}
	_, err = s.SaveGroup(ctx, admin, renamed, false)
	require.ErrorAs(t, err, &alike)
	assert.Equal(t, "Client project", alike.Names[0].Group)
	_, err = s.SaveGroup(ctx, admin, renamed, true)
	require.NoError(t, err)
}

// TestHelpAndUnitHaveALimit: in characters, not bytes.
func TestHelpAndUnitHaveALimit(t *testing.T) {
	s := filled(t)
	save := func(help, unit string) error {
		_, err := s.SaveConfirmed(ctx, admin, "client-project", attribute.Attribute{Label: "Floor area", Type: "number", Help: help, Unit: unit}, nil)
		return err
	}
	require.NoError(t, save(strings.Repeat("ä", 300), strings.Repeat("ä", 20)))
	require.ErrorContains(t, save(strings.Repeat("a", 301), ""), "Help is at most 300 characters.")
	require.ErrorContains(t, save("", strings.Repeat("a", 21)), "Unit is at most 20 characters.")
}
