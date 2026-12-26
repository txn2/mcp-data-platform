//go:build integration

package personaapi_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/personaapi"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// numbered gives a persona a number, as an older version or the file did.
func (s *site) numbered(name string, priority int) {
	s.t.Helper()
	p, ok := s.reg.Get(name)
	require.True(s.t, ok, name)
	o := *p
	o.Priority = priority
	require.NoError(s.t, s.reg.Register(&o))
}

// TestTheListIsSorted_RealDB: by each column, both ways, and each filter says
// in words what its values are.
func TestTheListIsSorted_RealDB(t *testing.T) {
	s := newSite(t)
	require.Equal(t, 200, s.call("PATCH", "/courier", `{"about":{"display_name":"Zed courier","description":"","for":"external"}}`, "", nil))
	ends := func(sort string) [2]string {
		var got personaapi.List
		require.Equal(t, 200, s.call("GET", "/list?sort="+sort, "", "", &got), sort)
		require.Len(t, got.Personas, 6, sort)
		return [2]string{got.Personas[0].Name, got.Personas[5].Name}
	}
	assert.Equal(t, [2]string{"admin", "courier"}, ends("name"), "Administrator, Zed courier")
	assert.Equal(t, [2]string{"courier", "admin"}, ends("-name"))
	assert.Equal(t, "admin", ends("tools")[1], "all three tools")
	assert.Equal(t, "admin", ends("-connections")[0])
	assert.Equal(t, [2]string{"finance", "courier"}, ends("changed"), "never changed, changed last")
	var got personaapi.List
	require.Equal(t, 200, s.call("GET", "/list?sort=people", "", "", &got))
	for i, r := range got.Personas[1:] {
		assert.LessOrEqual(t, got.Personas[i].People, r.People)
	}

	labels := map[string]string{}
	for filter, values := range got.Filters {
		for _, v := range values {
			labels[filter+" "+v.Value] = v.Label
		}
	}
	for value, label := range map[string]string{
		"for external": "External people", "for program": "A program", "set_in file": "The configuration file", "set_in portal": "The portal",
		"people nobody": "Nobody has it", "people somebody": "Someone has it", "tool none": "No tool", "connection none": "No connection",
	} {
		assert.Equal(t, label, labels[value], value)
	}
}

// TestARoleOnlyAutomationsHave_RealDB: a role that automations are shared with
// is listed also when no persona and no person has it.
func TestARoleOnlyAutomationsHave_RealDB(t *testing.T) {
	s := newSite(t)
	var got personaapi.Roles
	require.Equal(t, 200, s.call("GET", "/roles", "", "", &got))
	by := map[string]personaapi.Role{}
	for _, r := range got.Roles {
		by[r.Role] = r
	}
	assert.Equal(t, 2, by["analysts"].Automations)
	assert.Zero(t, by["engineers"].Automations)
	assert.Equal(t, personaapi.Role{Role: "drivers", Gives: []personaapi.Ref{}, Automations: 1}, by["drivers"])
}

// TestAPlaceWithoutANumber_RealDB: where no number is free the ones before it
// rise, which is said first, the ones that then leave the file by name. Where
// they cannot rise it is refused and nothing changes.
func TestAPlaceWithoutANumber_RealDB(t *testing.T) {
	s := newSite(t)
	s.numbered("engineer", 49)
	require.Equal(t, []string{"admin", "finance", "engineer", "analyst", "courier", "sync"}, s.order())
	var would personaapi.Effect
	require.Equal(t, 200, s.call("POST", "/analyst/check", `{"order":{"after":"finance"}}`, "", &would))
	require.Len(t, would.Renumbered, 1)
	assert.Equal(t, "finance", would.Renumbered[0].Name)
	assert.Equal(t, would.Renumbered, would.FromFile, "it is saved in the portal then")
	assert.Equal(t, personaapi.SetFile, s.page("finance").SetIn, "looking changes nothing")

	s.numbered("admin", math.MaxInt32)
	was := s.order()
	var said problem
	require.Equal(t, 400, s.call("PATCH", "/analyst", `{"order":{"after":""}}`, "", &said))
	assert.Contains(t, said.Detail, "numbered too high")
	assert.Equal(t, was, s.order())
}

// TestAPersonaTheFileLost_RealDB: the first change of a persona of the file
// cannot be taken back once the file does not name it any more: there is
// nothing to go back to.
func TestAPersonaTheFileLost_RealDB(t *testing.T) {
	s := newSite(t)
	var changed personaapi.Changed
	require.Equal(t, 200, s.call("PATCH", "/finance", `{"roles":["interns"]}`, "", &changed))
	require.NotNil(t, changed.Undo)
	s.unfiled = true
	require.ErrorIs(t, undotest.Take(s.steps, changed.Undo.ID, boss), undo.ErrChanged)
	assert.Equal(t, []string{"interns"}, s.page("finance").Roles)
}
