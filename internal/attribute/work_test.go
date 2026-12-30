package attribute_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
)

const (
	epic = attribute.KindEpic
	item = attribute.KindWorkItem
)

// planning is a group for epics and work items, Effort for every reader and
// Margin for Leads only; project b is below a.
func planning(t *testing.T) (*attribute.Service, *attributetest.Memory) {
	t.Helper()
	s, m := attributetest.Service(t, people)
	m.In = map[[2]string]string{{item, "w1"}: "a", {item, "w2"}: "b", {epic, "e1"}: "a"}
	m.Under = map[string]string{"b": "a"}
	s.Access = ofProjects{people, m}
	admin := attribute.Who{Email: "admin@example.com", Admin: true}
	_, err := s.SaveGroup(ctx, admin, attribute.Group{Label: "Planning", Kinds: []string{epic, item}}, false)
	require.NoError(t, err)
	for _, a := range []attribute.Attribute{
		{Label: "Effort", Type: attribute.TypeDuration},
		{Label: "Margin", Type: attribute.TypeText, Visibility: attribute.Managers},
	} {
		_, err := s.SaveConfirmed(ctx, admin, "planning", a, nil)
		require.NoError(t, err)
	}
	return s, m
}

// ofProjects judges an epic or a work item by its project.
type ofProjects struct {
	table
	m *attributetest.Memory
}

func (o ofProjects) Levels(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string]attribute.Level, error) {
	if kind == project {
		return o.table.Levels(ctx, who, kind, ids)
	}
	out := map[string]attribute.Level{}
	for _, id := range ids {
		in := o.m.In[[2]string{kind, id}]
		levels, err := o.table.Levels(ctx, who, project, []string{in})
		if err != nil {
			return nil, err
		}
		if levels[in] != attribute.None {
			out[id] = levels[in]
		}
	}
	return out, nil
}

func turn(s *attribute.Service, who attribute.Who, project, kind string, on bool) error {
	return s.Turn(ctx, who, attribute.Switch{Project: project, GroupID: "planning", Kind: kind, On: on})
}

func TestSwitches(t *testing.T) {
	s, _ := planning(t)
	var history []attribute.Changed
	var audited []map[string]any
	s.History = func(_ attribute.Who, c attribute.Changed) func(context.Context, *sql.Tx) error {
		history = append(history, c)
		return nil
	}
	s.Record = func(_ context.Context, _ attribute.Who, action string, detail map[string]any) {
		if action == "turn_attribute_group" {
			audited = append(audited, detail)
		}
	}
	on := func(who attribute.Who, project string) []bool {
		list, err := s.Switches(ctx, who, project)
		require.NoError(t, err)
		require.Len(t, list, 2)
		assert.Equal(t, []string{item, epic}, []string{list[0].Kind, list[1].Kind})
		return []bool{list[0].On, list[1].On}
	}
	assert.Equal(t, []bool{false, false}, on(lead, "a"))
	require.ErrorIs(t, turn(s, member, "a", item, true), attribute.ErrNotAllowed)
	require.ErrorIs(t, turn(s, stranger, "a", item, true), attribute.ErrNotFound)
	require.NoError(t, turn(s, lead, "a", item, true))
	require.NoError(t, turn(s, lead, "a", item, true), "on already")
	require.NoError(t, turn(s, lead, "a", item, false))
	require.NoError(t, turn(s, lead, "a", item, true))
	require.Len(t, history, 3, "nothing is recorded when nothing changes")
	assert.Equal(t, []string{item, "Planning", "Planning"}, []string{history[0].For, history[0].GroupAdded.Label, history[1].GroupRemoved.Label})
	require.Len(t, audited, 3)
	assert.Equal(t, item, audited[0]["for"])
	assert.Equal(t, []bool{true, false}, on(viewer, "b"), "the project below follows")

	// A reader who is not a Lead is told of no attribute for Leads only.
	list, err := s.Switches(ctx, viewer, "a")
	require.NoError(t, err)
	assert.Len(t, list[0].Attributes, 1)
	list, err = s.Switches(ctx, lead, "a")
	require.NoError(t, err)
	assert.Len(t, list[0].Attributes, 2)
	_, err = s.Switches(ctx, stranger, "a")
	require.ErrorIs(t, err, attribute.ErrNotFound)

	for name, to := range map[string]attribute.Switch{
		"a kind that is not a project's": {Project: "a", GroupID: "planning", Kind: "asset"},
		"a group that is not there":      {Project: "a", GroupID: "nothing", Kind: item},
		"a group for another kind":       {Project: "a", GroupID: "client-project", Kind: item},
	} {
		var refused *attribute.RefusedError
		require.ErrorAs(t, s.Turn(ctx, lead, to), &refused, name)
	}
	admin := attribute.Who{Email: "admin@example.com", Admin: true}
	_, err = s.SaveGroup(ctx, admin, attribute.Group{Key: "planning", Label: "Planning", Kinds: []string{epic, item}, EveryEpic: true}, false)
	require.NoError(t, err)
	require.ErrorContains(t, turn(s, lead, "a", epic, false), "every project")
	list, err = s.Switches(ctx, lead, "b")
	require.NoError(t, err)
	assert.Equal(t, []bool{false, true}, []bool{list[0].Everywhere, list[1].Everywhere})
	_, err = s.SaveGroup(ctx, admin, attribute.Group{Key: "planning", Label: "Planning", Kinds: []string{item}, EveryEpic: true}, false)
	require.Error(t, err, "on every epic without applying to epics")
}

// TestAttributesOfWork: an item carries what its project has on, before and
// after it is made, and each attribute is set and read by its own rule.
func TestAttributesOfWork(t *testing.T) {
	s, m := planning(t)
	m.In[[2]string{item, "new"}] = "a"
	made := attribute.NewWork{Kind: item, ID: "new", Project: "a"}
	values := raw(`{"planning":{"effort":"1.5h"}}`)
	_, err := s.PlanWork(ctx, member, made, values)
	require.Error(t, err, "the group is not on in this project")
	require.NoError(t, turn(s, lead, "a", item, true))

	nothing, err := s.PlanWork(ctx, stranger, made, attribute.Edit{})
	require.NoError(t, err)
	assert.Empty(t, nothing.Sets())
	require.NoError(t, nothing.WriteIn(ctx, nil))
	nothing.Written(ctx)
	_, err = s.PlanWork(ctx, viewer, made, values)
	require.ErrorIs(t, err, attribute.ErrNotAllowed)
	_, err = s.PlanWork(ctx, stranger, made, values)
	require.ErrorIs(t, err, attribute.ErrNotFound)
	_, err = s.PlanWork(ctx, member, made, raw(`{"planning":{"margin":"thin"}}`))
	require.Error(t, err, "a Member sets nothing for Leads only")

	plan, err := s.PlanWork(ctx, member, made, values)
	require.NoError(t, err)
	require.Len(t, plan.Sets(), 1)
	assert.Equal(t, "Effort", plan.Sets()[0].Label)
	require.NoError(t, plan.WriteIn(ctx, nil))
	plan.Written(ctx)
	card, err := s.Of(ctx, member, item, "new")
	require.NoError(t, err)
	assert.Equal(t, "1h 30m", card.Groups[0].Attributes[0].Values[0].Text)
	assert.Empty(t, card.Addable, "an item takes no group of its own")

	again, err := s.Plan(ctx, member, item, "new", raw(`{"planning":{"effort":"90m"}}`))
	require.NoError(t, err)
	assert.Empty(t, again.Sets(), "the same length of time is no change")
	_, err = s.Plan(ctx, member, item, "new", attribute.Edit{AddGroup: "planning"})
	require.ErrorContains(t, err, "for the whole project")
	for typed, says := range map[string]string{`"2"`: "write 2h for hours or 2m for minutes", `2`: "write 2h for hours or 2m for minutes", `"soon"`: "1h 30m", `true`: "Effort"} {
		_, err = s.Plan(ctx, member, item, "new", raw(`{"planning":{"effort":`+typed+`}}`))
		require.ErrorContains(t, err, says, typed)
	}
}

// TestFilterOfWork: what a term matches among work items, what it is on, and
// that a Leads-only one reads as one that is not there.
func TestFilterOfWork(t *testing.T) {
	s, _ := planning(t)
	require.NoError(t, turn(s, lead, "a", item, true))
	require.NoError(t, s.Set(ctx, lead, item, "w1", raw(`{"planning":{"effort":"2h","margin":"thin"}}`)))
	held := func(who attribute.Who, filter, kind string) []string {
		terms, err := s.Address(ctx, who, []string{filter})
		require.NoError(t, err, filter)
		got, err := s.Holding(ctx, who, terms[0], kind)
		require.NoError(t, err)
		out := make([]string, 0, len(got))
		for _, h := range got {
			out = append(out, h.ItemID)
		}
		return out
	}
	assert.Equal(t, []string{"w1"}, held(lead, "planning.effort:is:120m", item))
	assert.Equal(t, []string{"w1"}, held(lead, "planning.effort:after:1h", item))
	assert.Empty(t, held(lead, "planning.effort:before:1h", item))
	assert.Equal(t, []string{"w1"}, held(lead, "planning.margin:set:", item))

	terms, err := s.Address(ctx, lead, []string{"planning.margin:set:"})
	require.NoError(t, err)
	assert.True(t, terms[0].ManagersOnly())
	assert.Equal(t, []bool{true, true, false}, []bool{terms[0].On(item), terms[0].On(epic), terms[0].On("asset")})
	_, hidden := s.Address(ctx, attribute.Who{Email: "viewer@example.com"}, []string{"planning.margin:set:"})
	_, missing := s.Address(ctx, attribute.Who{Email: "viewer@example.com"}, []string{"planning.nothing:set:"})
	require.Error(t, hidden)
	assert.Equal(t, terms[0].Refused().Error(), hidden.Error())
	assert.Len(t, missing.Error(), len(hidden.Error())+len("nothing")-len("margin"))
}

// TestWorkWithoutAValue: not filled in is said of the items that carry the
// attribute, in every project or in the ones it is on in; and an attribute for
// Leads only is defined for whoever leads one of those.
func TestWorkWithoutAValue(t *testing.T) {
	s, _ := planning(t)
	lacking := func(who attribute.Who) []string {
		terms, err := s.Address(ctx, who, []string{"planning.effort:not_set:"})
		require.NoError(t, err)
		got, err := s.Holding(ctx, who, terms[0], item)
		require.NoError(t, err)
		out := make([]string, 0, len(got))
		for _, h := range got {
			out = append(out, h.ItemID)
		}
		return out
	}
	defined := func(who attribute.Who) int {
		groups, err := s.Definitions(ctx, who, item)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		return len(groups[0].Attributes)
	}
	assert.Empty(t, lacking(lead), "it is on in no project")
	assert.Equal(t, 1, defined(lead), "and nobody manages an item that carries it")
	require.NoError(t, turn(s, lead, "a", item, true))
	assert.Equal(t, []string{"w1", "w2"}, lacking(lead))
	assert.Equal(t, []string{"w1"}, lacking(member), "of the projects they open")
	assert.Equal(t, []int{2, 1}, []int{defined(lead), defined(viewer)})
	require.NoError(t, turn(s, lead, "b", item, false))
	assert.Equal(t, []string{"w1"}, lacking(lead))

	admin := attribute.Who{Email: "admin@example.com", Admin: true}
	_, err := s.SaveGroup(ctx, admin, attribute.Group{Key: "planning", Label: "Planning", Kinds: []string{item}, EveryWorkItem: true}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"w1", "w2"}, lacking(lead), "on every work item")
	assert.Equal(t, 2, defined(lead))
}

// TestSwitchesReadErrors: a list that cannot be read is an error and changes
// nothing.
func TestSwitchesReadErrors(t *testing.T) {
	down := errors.New("db down")
	s, _ := planning(t)
	s.Repo = broken{s.Repo, down}
	require.ErrorIs(t, turn(s, lead, "a", item, true), down)
	_, err := s.Switches(ctx, lead, "a")
	require.ErrorIs(t, err, down)
	_, err = s.PlanWork(ctx, member, attribute.NewWork{Kind: item, ID: "new", Project: "a"}, raw(`{"planning":{"effort":"1h"}}`))
	require.ErrorIs(t, err, down)

	// Who manages an item that carries a group, and which items lack a value.
	s, m := planning(t)
	admin := attribute.Who{Email: "admin@example.com", Admin: true}
	unset := func(who attribute.Who) error {
		terms, err := s.Address(ctx, who, []string{"planning.effort:not_set:"})
		if err == nil {
			_, err = s.Holding(ctx, who, terms[0], item)
		}
		return err
	}
	s.Repo = noReach{m, down}
	_, err = s.Definitions(ctx, lead, item)
	require.ErrorIs(t, err, down)
	require.ErrorIs(t, unset(admin), down)
	s.Repo = m
	_, err = s.SaveGroup(ctx, admin, attribute.Group{Key: "planning", Label: "Planning", Kinds: []string{item}, EveryWorkItem: true}, false)
	require.NoError(t, err)
	s.Access = unlisted{ofProjects{people, m}, down}
	_, err = s.Definitions(ctx, lead, item)
	require.ErrorIs(t, err, down)
}

// noReach is a store that cannot say which projects a group is on in, nor
// which items are of them.
type noReach struct {
	*attributetest.Memory
	err error
}

func (n noReach) OnIn(context.Context, string) (map[string][]string, error) { return nil, n.err }

func (n noReach) Work(context.Context, string, string) ([]string, error) { return nil, n.err }

// unlisted is an access that cannot list every project.
type unlisted struct {
	ofProjects
	err error
}

func (u unlisted) Every(context.Context, string) ([]string, error) { return nil, u.err }

// broken is a store whose choices cannot be read.
type broken struct {
	attribute.Repo
	err error
}

func (b broken) Switches(context.Context, string) ([]attribute.Switch, error) { return nil, b.err }
