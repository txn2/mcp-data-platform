package project

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
)

// byRole is the project rule attributes follow.
type byRole struct{ svc *Service }

func (r byRole) Levels(ctx context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	return r.svc.AttributeLevels(ctx, Actor(who), ids)
}

func (r byRole) Every(ctx context.Context, _ string) ([]string, error) { return r.svc.EveryID(ctx) }

func withAttributes(t *testing.T, svc *Service) *attributetest.Memory {
	t.Helper()
	var held *attributetest.Memory
	svc.Attributes, held = attributetest.Service(t, byRole{svc})
	return held
}

// TestProjects_Attributes: a project carries the groups on every project and
// the ones a Lead adds; a Member sets what readers see and is shown no
// managers-only attribute; a change that is refused changes nothing else.
func TestProjects_Attributes(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	withAttributes(t, svc)
	raw := func(s string) attribute.Edit { return attribute.Edit{Attributes: json.RawMessage(s)} }
	p, err := svc.Create(ctx, priya, CreateInput{Name: "P", Attributes: attribute.Edit{
		AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"rate": "185 USD"}, "project-details": {"goal": "Ship it"}}`),
	}})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "victor@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)

	keys := func(a Actor) []string {
		v, err := svc.Get(ctx, a, p.ID)
		require.NoError(t, err)
		out := []string{}
		for _, g := range v.Attributes.Groups {
			for _, at := range g.Attributes {
				out = append(out, g.Key+"."+at.Key)
			}
		}
		return out
	}
	assert.Contains(t, keys(priya), "client-project.rate")
	assert.NotContains(t, keys(sam), "client-project.rate")
	assert.Contains(t, keys(victor), "project-details.goal")

	desc := "changed"
	_, err = svc.Update(ctx, sam, p.ID, Patch{Description: &desc, Attributes: raw(`{"client-project": {"rate": "1 USD"}}`)})
	require.ErrorContains(t, err, "no attribute")
	got, err := svc.Get(ctx, sam, p.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Description, "the refused change changed nothing")
	_, err = svc.Update(ctx, sam, p.ID, Patch{Attributes: raw(`{"client-project": {"billing-code": "ACME-2041"}}`)})
	require.NoError(t, err)
	_, err = svc.Update(ctx, victor, p.ID, Patch{Attributes: raw(`{"client-project": {"billing-code": "X"}}`)})
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = svc.Create(ctx, priya, CreateInput{Name: "Q", Attributes: raw(`{"nothing": {"x": "1"}}`)})
	require.Error(t, err)
	list, err := svc.List(ctx, priya, ListFilter{})
	require.NoError(t, err)
	assert.Len(t, list, 1, "no project is made when its attributes are refused")

	terms, err := svc.AttributeFilter(ctx, sam, json.RawMessage(`{"client-project.billing-code": "acme-2041"}`))
	require.NoError(t, err)
	_, err = svc.Create(ctx, sam, CreateInput{Name: "Holds nothing"})
	require.NoError(t, err)
	list, err = svc.ListWithAttributes(ctx, sam, ListFilter{Query: "Holds nothing"})
	require.NoError(t, err)
	answer, err := json.Marshal(list)
	require.NoError(t, err)
	assert.Contains(t, string(answer), `"attributes":[]`)
	list, err = svc.ListWithAttributes(ctx, sam, ListFilter{Attributes: terms})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "client-project", list[0].Attributes[0].Key)
	groups, err := svc.AttributeGroups(ctx, sam, attribute.KindProject)
	require.NoError(t, err)
	assert.Len(t, groups, 2)
}

// TestAttributeLevels: each role's level, for one project and for several.
func TestAttributeLevels(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "P"})
	require.NoError(t, err)
	q, err := svc.Create(ctx, admin, CreateInput{Name: "Q"})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "victor@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)
	for _, tc := range []struct {
		who  Actor
		want attribute.Level
	}{{priya, attribute.Manage}, {sam, attribute.Write}, {victor, attribute.Read}, {admin, attribute.Manage}, {out, attribute.None}} {
		one, err := svc.AttributeLevels(ctx, tc.who, []string{p.ID})
		require.NoError(t, err)
		assert.Equal(t, tc.want, one[p.ID], tc.who.Email)
		both, err := svc.AttributeLevels(ctx, tc.who, []string{p.ID, q.ID, "prj_none"})
		require.NoError(t, err)
		assert.Equal(t, tc.want, both[p.ID], tc.who.Email)
		assert.Equal(t, tc.who.Admin, both[q.ID] == attribute.Manage, tc.who.Email)
		assert.NotContains(t, both, "prj_none")
	}
}

// TestProjects_WithoutAttributes: a deployment with none answers empty lists
// and refuses a value.
func TestProjects_WithoutAttributes(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "P"})
	require.NoError(t, err)
	v, err := svc.Get(ctx, priya, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []attribute.GroupView{}, v.Attributes.Groups)
	raw := json.RawMessage(`{"a": {"b": "c"}}`)
	_, err = svc.Update(ctx, priya, p.ID, Patch{Attributes: attribute.Edit{Attributes: raw}})
	require.ErrorContains(t, err, "no attributes")
	_, err = svc.Create(ctx, priya, CreateInput{Name: "Q", Attributes: attribute.Edit{Attributes: raw}})
	require.ErrorContains(t, err, "no attributes")
	_, err = svc.AttributeFilter(ctx, priya, raw)
	require.ErrorContains(t, err, "no attributes")
	terms, err := svc.AttributeFilter(ctx, priya, nil)
	require.NoError(t, err)
	assert.Empty(t, terms)
	groups, err := svc.AttributeGroups(ctx, priya, "")
	require.NoError(t, err)
	assert.Equal(t, []attribute.Group{}, groups)
	list, err := svc.ListWithAttributes(ctx, priya, ListFilter{})
	require.NoError(t, err)
	assert.Len(t, list, 1)
}
