package workattr

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

const (
	item = attribute.KindWorkItem
	epic = attribute.KindEpic
)

var (
	ctx    = context.Background()
	admin  = attribute.Who{Email: "admin@example.com", Admin: true}
	lead   = project.Actor{Email: "lead@example.com"}
	member = project.Actor{Email: "member@example.com"}
)

// team is each person's level on everything.
type team struct{}

func (team) Levels(_ context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	level := map[string]attribute.Level{admin.Email: attribute.Manage, lead.Email: attribute.Manage, member.Email: attribute.Write}[who.Email]
	out := map[string]attribute.Level{}
	for _, id := range ids {
		if level != attribute.None {
			out[id] = level
		}
	}
	return out, nil
}

func (team) Every(context.Context, string) ([]string, error) { return []string{"prj_1"}, nil }

// service has Priority and Margin, the second for Leads only, on every work
// item, and Stage on every epic.
func service(t *testing.T) (*Service, *attributetest.Memory) {
	t.Helper()
	m := &attributetest.Memory{In: map[[2]string]string{{item, "kp_a"}: "prj_1", {item, "kp_b"}: "prj_1", {epic, "kp_e"}: "prj_1"}}
	s := &attribute.Service{Repo: m, Access: team{}}
	for _, g := range []attribute.Group{
		{Label: "Planning", Kinds: []string{item}, EveryWorkItem: true},
		{Label: "Contract", Kinds: []string{epic}, EveryEpic: true},
		{Label: "Filing", Kinds: []string{"knowledge_page"}},
	} {
		_, err := s.SaveGroup(ctx, admin, g, true)
		require.NoError(t, err)
	}
	for group, attrs := range map[string][]attribute.Attribute{
		"planning": {{Label: "Priority", Type: attribute.TypeText, ShowInLists: true}, {Label: "Margin", Type: attribute.TypeText, Visibility: attribute.Managers}},
		"contract": {{Label: "Stage", Type: attribute.TypeText}}, "filing": {{Label: "Shelf", Type: attribute.TypeText}},
	} {
		for _, a := range attrs {
			_, err := s.SaveConfirmed(ctx, admin, group, a, nil)
			require.NoError(t, err)
		}
	}
	require.NoError(t, s.Set(ctx, admin, item, "kp_a", attribute.Edit{Attributes: json.RawMessage(`{"planning":{"priority":"High","margin":"thin"}}`)}))
	require.NoError(t, s.Set(ctx, admin, epic, "kp_e", attribute.Edit{Attributes: json.RawMessage(`{"contract":{"stage":"Signed"}}`)}))
	return &Service{Attributes: s}, m
}

func TestADeploymentWithNoAttributes(t *testing.T) {
	for _, s := range []*Service{nil, {}} {
		of, err := s.Of(ctx, member, item, []string{"kp_a"})
		require.NoError(t, err)
		assert.Empty(t, of)
		shown, err := s.Shown(ctx, member, item, []string{"kp_a"})
		require.NoError(t, err)
		assert.Empty(t, shown)
		plan, err := s.Plan(ctx, member, item, "kp_a", nil)
		require.NoError(t, err)
		assert.Empty(t, plan.Sets())
		_, err = s.Plan(ctx, member, item, "kp_a", json.RawMessage(`{"planning":{"priority":"High"}}`))
		require.ErrorIs(t, err, errNone)
		_, err = s.PlanNew(ctx, member, attribute.NewWork{Kind: item, ID: "kp_a", Project: "prj_1"}, json.RawMessage(`{"planning":{"priority":"High"}}`))
		require.ErrorIs(t, err, errNone)
		held, err := s.Find(ctx, member, List{Kind: item}, Filter{})
		require.NoError(t, err)
		assert.Empty(t, held)
		_, err = s.Find(ctx, member, List{Kind: item}, Filter{Address: []string{"planning.priority:set:"}})
		require.ErrorIs(t, err, errNone)
	}
}

func TestReadAndPlan(t *testing.T) {
	s, _ := service(t)
	shown, err := s.Shown(ctx, member, item, []string{"kp_a", "kp_b"})
	require.NoError(t, err)
	require.Len(t, shown["kp_a"], 1)
	assert.Equal(t, "attr.planning.priority", shown["kp_a"][0].Filter)
	assert.Empty(t, shown["kp_b"])
	plan, err := s.PlanNew(ctx, member, attribute.NewWork{Kind: item, ID: "kp_n", Project: "prj_1"}, json.RawMessage(`{"planning":{"priority":"Low"}}`))
	require.NoError(t, err)
	assert.Len(t, plan.Sets(), 1)
	plan, err = s.Plan(ctx, member, item, "kp_a", json.RawMessage(`{"planning":{"priority":"High"}}`))
	require.NoError(t, err)
	assert.Empty(t, plan.Sets(), "it holds that already")
}

func TestFind(t *testing.T) {
	s, m := service(t)
	find := func(who project.Actor, of List, address ...string) (Held, error) {
		return s.Find(ctx, who, of, Filter{Address: address})
	}
	held, err := find(lead, List{Kind: item, Project: "prj_1", Leads: true}, "planning.priority:is:high", "contract.stage:is:Signed", "planning.margin:set:")
	require.NoError(t, err)
	assert.Equal(t, Held{{itself, []string{"kp_a"}}, {itsEpic, []string{"kp_e"}}, {itself, []string{"kp_a"}}}, held)
	where, args := held.Where()
	assert.Equal(t, " AND w.page_id = ANY(?::text[]) AND w.epic_id = ANY(?::text[]) AND w.page_id = ANY(?::text[])", where)
	assert.Len(t, args, 3)
	st := &worksql.Statement{}
	held.Keep(st)
	assert.Equal(t, " AND w.page_id = ANY($1) AND w.epic_id = ANY($2) AND w.page_id = ANY($3)", st.And())

	held, err = s.Find(ctx, member, List{Kind: epic}, Filter{JSON: json.RawMessage(`"{\"contract.stage\": \"Signed\"}"`)})
	require.NoError(t, err)
	assert.Equal(t, Held{{itself, []string{"kp_e"}}}, held)

	_, missing := find(member, List{Kind: item}, "planning.nothing:set:")
	require.Error(t, missing)
	for name, ask := range map[string]func() (Held, error){
		"one for Leads only": func() (Held, error) { return find(member, List{Kind: item}, "planning.margin:set:") },
		"one for Leads only, where a Lead elsewhere is not": func() (Held, error) { return find(lead, List{Kind: item, Project: "prj_1"}, "planning.margin:set:") },
		"one no epic or work item holds":                    func() (Held, error) { return find(lead, List{Kind: item}, "filing.shelf:set:") },
		"one of work items in a list of epics":              func() (Held, error) { return find(lead, List{Kind: epic}, "planning.priority:set:") },
	} {
		_, err := ask()
		var refused *attribute.RefusedError
		require.ErrorAs(t, err, &refused, name)
		assert.Regexp(t, `" is not an attribute you can filter by`, refused.Msg, name)
	}
	m.Err = errors.New("db down")
	_, err = find(lead, List{Kind: item}, "planning.priority:set:")
	require.ErrorIs(t, err, m.Err)
}

// A change to an item's attributes alone names each in the history, with its
// value for one a log is compared with, and raises the item's version.
func TestHistory(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	some := sqlmock.AnyArg()
	write := func() error {
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		return History(attribute.Who(member), attribute.Changed{Kind: item, ItemID: "kp_a", Attributes: []attribute.Named{{ID: "a1", Before: "8h", After: "12h"}, {ID: "a2", ManagersOnly: true}}})(ctx, tx)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT project_id FROM project_work`).WithArgs("kp_a").WillReturnRows(sqlmock.NewRows([]string{"project_id"}).AddRow("prj_1"))
	mock.ExpectQuery(`UPDATE project_work`).WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(3))
	mock.ExpectExec("INSERT INTO project_events").
		WithArgs(`{"prj_1","prj_1"}`, `{"attribute_changed","attribute_changed"}`, some, false, `{"attribute","attribute"}`, `{"a1","a2"}`, `{"kp_a","kp_a"}`, `{"",""}`, "{f,t}", `{"8h",""}`, `{"12h",""}`, `{"attribute","attribute"}`, "", "").
		WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, write())
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT project_id FROM project_work`).WillReturnRows(sqlmock.NewRows([]string{"project_id"}))
	require.ErrorIs(t, write(), attribute.ErrNotFound, "the item was deleted meanwhile")
	down := errors.New("db down")
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT project_id FROM project_work`).WillReturnRows(sqlmock.NewRows([]string{"project_id"}).AddRow("prj_1"))
	mock.ExpectQuery(`UPDATE project_work`).WillReturnError(down)
	require.ErrorIs(t, write(), down)
	assert.Empty(t, Events(projectevent.Event{}, nil))
}
