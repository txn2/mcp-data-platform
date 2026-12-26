package team

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

const (
	priya = "priya@example.com"
	sam   = "sam@example.com"
	zoe   = "zoe@example.com"
	alex  = "alex@example.com"
	lena  = "lena@example.com"
)

// place is one project of the fake tree.
type place struct {
	name, parent string
	team         []project.Member
}

// tree is Projects over places, by the rule that opens a project.
type tree map[string]place

func (t tree) chain(id string) []string {
	out := []string{}
	for ; id != ""; id = t[id].parent {
		out = append(out, id)
	}
	return out
}

func (t tree) Open(_ context.Context, actor project.Actor, id, role, _ string) (*project.Opened, error) {
	p, ok := t[id]
	if !ok {
		return nil, project.ErrNotFound
	}
	out := &project.Opened{Project: project.Project{ID: id, Name: p.name, ParentID: p.parent}, Chain: t.chain(id), Members: map[string][]project.Member{}}
	for _, up := range out.Chain {
		for _, m := range t[up].team {
			m.ProjectID = up
			out.Members[up] = append(out.Members[up], m)
		}
	}
	out.Role = project.RoleIn(actor, out.Chain, out.Members)
	if out.Role == "" && !actor.Admin {
		return nil, project.ErrNotFound
	}
	if !actor.Admin && !project.AtLeast(out.Role, role) {
		return nil, project.ErrNotAllowed
	}
	return out, nil
}

func (t tree) CheckMove(ctx context.Context, actor project.Actor, id, _ string) error {
	_, err := t.Open(ctx, actor, id, project.RoleLead, "")
	return err
}

func named(email, role string) project.Member  { return project.Member{Email: email, Role: role} }
func persona(name, role string) project.Member { return project.Member{Persona: name, Role: role} }

func people(context.Context) ([]roster.Person, error) {
	return []roster.Person{
		{Email: "Priya@example.com", Name: "Priya Shah"},
		{Email: sam, Name: "Sam Ortiz", Personas: []string{"engineer"}},
		{Email: zoe, Name: "Zoe Lund", Personas: []string{"analyst"}},
		{Email: alex, Name: "Alex Rivera", Personas: []string{"analyst"}},
		{Email: "guest@example.com", Personas: []string{"analyst"}, Out: true},
	}, nil
}

func world() (tree, *Service) {
	t := tree{
		"up": {name: "Store openings", team: []project.Member{named(alex, project.RoleLead), persona("analyst", project.RoleMember)}},
		"a": {name: "Harbor Street", parent: "up", team: []project.Member{
			named(priya, project.RoleLead), named(sam, project.RoleViewer), persona("engineer", project.RoleMember), named(lena, project.RoleViewer), persona("night", project.RoleMember),
		}},
		"b":    {name: "Website", team: []project.Member{named(priya, project.RoleMember), persona("engineer", project.RoleViewer), named(lena, project.RoleLead)}},
		"top":  {name: "Head office", team: []project.Member{named(zoe, project.RoleLead)}},
		"down": {name: "Signs", parent: "top", team: []project.Member{named(priya, project.RoleLead)}},
	}
	exists := func(name string) (bool, bool) { return name != "night", false }
	return t, &Service{Projects: t, People: people, Persona: exists}
}

func actor(email string, personas ...string) project.Actor {
	return project.Actor{Email: email, Personas: personas}
}

// TestTheTeamSaysWhichRoleCounts (#3327): a persona line on the project gives
// more than the person's own, the line above counts where nothing nearer names
// them, and a deleted persona lets nobody in.
func TestTheTeamSaysWhichRoleCounts(t *testing.T) {
	_, s := world()
	v, err := s.Of(context.Background(), actor(priya), "a")
	require.NoError(t, err)
	require.Len(t, v.Own, 5)
	assert.Equal(t, "Priya Shah", v.Own[0].Name)
	assert.Nil(t, v.Own[0].Counts)
	require.NotNil(t, v.Own[1].Counts)
	assert.Equal(t, Counted{Role: project.RoleMember, Persona: "engineer"}, *v.Own[1].Counts)
	assert.Equal(t, 1, v.Own[2].People)
	assert.True(t, v.Own[3].NeverSignedIn)
	assert.True(t, v.Own[4].UnknownPersona)

	require.Len(t, v.Above, 1)
	assert.False(t, v.Above[0].Open, "Priya is not on the project above")
	assert.Empty(t, v.Above[0].Name)
	assert.Empty(t, v.Above[0].ID)
	assert.Equal(t, 2, v.Above[0].Lines[1].People, "a person of an external persona is not counted")
	assert.Equal(t, 5, v.People)
	assert.Equal(t, You{Role: project.RoleLead, Named: true, OnlyLead: true}, v.You)

	v, err = s.Of(context.Background(), actor(alex, "analyst"), "a")
	require.NoError(t, err)
	assert.Equal(t, "Store openings", v.Above[0].Name)
	assert.Equal(t, You{Role: project.RoleLead, ProjectID: "up", ProjectName: "Store openings"}, v.You)

	_, err = s.Of(context.Background(), actor("other@example.com"), "a")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestThePeopleOfAProject (#3327): only the people of a persona that is on the
// team are named, each with the role that counts.
func TestThePeopleOfAProject(t *testing.T) {
	_, s := world()
	ctx := context.Background()
	all, err := s.On(ctx, actor(sam, "engineer"), "a", "", "")
	require.NoError(t, err)
	assert.Equal(t, 5, all.Total)
	assert.Equal(t, Named{Email: alex, Name: "Alex Rivera", Role: project.RoleLead}, all.People[0])
	some, err := s.On(ctx, actor(sam, "engineer"), "a", "analyst", "zoe")
	require.NoError(t, err)
	assert.Equal(t, []Named{{Email: zoe, Name: "Zoe Lund", Role: project.RoleMember}}, some.People)
	none, err := s.On(ctx, actor(priya), "b", "analyst", "")
	require.NoError(t, err)
	assert.Equal(t, &People{People: []Named{}}, none, "a persona that is not on the team is not opened")
	_, err = s.On(ctx, actor(sam), "top", "", "")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestAPreviewSaysWhoCouldDoLess (#3327): a persona added here counts before the
// project above, for everyone who has it and is not named here; the people it
// would newly let in are counted and never named.
func TestAPreviewSaysWhoCouldDoLess(t *testing.T) {
	_, s := world()
	ctx := context.Background()
	got, err := s.Preview(ctx, actor(priya), "a", Change{Set: []project.MemberInput{{Persona: "analyst", Role: project.RoleViewer}}})
	require.NoError(t, err)
	require.Equal(t, 2, got.Total)
	assert.Equal(t, alex, got.Shifts[0].Email)
	assert.True(t, got.Shifts[0].Less)
	assert.Equal(t, project.RoleLead, got.Shifts[0].Now.Role)
	assert.Equal(t, Counted{Role: project.RoleViewer, Persona: "analyst"}, got.Shifts[0].Then)
	assert.Zero(t, got.Adds)

	got, err = s.Preview(ctx, actor(priya), "down", Change{Set: []project.MemberInput{{Persona: "engineer", Role: project.RoleMember}}})
	require.NoError(t, err)
	assert.Equal(t, 1, got.Adds)
	assert.Empty(t, got.Shifts, "who is in a persona is not named before it is on the team")

	got, err = s.Preview(ctx, actor(sam, "engineer"), "a", Change{Remove: []project.MemberInput{{Email: sam}}})
	require.NoError(t, err)
	assert.Zero(t, got.Total, "Sam stays a Member through the persona")
	_, err = s.Preview(ctx, actor(sam, "engineer"), "a", Change{Remove: []project.MemberInput{{Email: lena}}})
	require.ErrorIs(t, err, project.ErrNotAllowed)
	_, err = s.Preview(ctx, actor(sam, "engineer"), "a", Change{Remove: []project.MemberInput{{Persona: "engineer"}}})
	require.ErrorIs(t, err, project.ErrNotAllowed)

	got, err = s.Preview(ctx, actor(priya), "a", Change{Set: []project.MemberInput{{Email: priya, Role: project.RoleMember}}})
	require.NoError(t, err)
	require.NotNil(t, got.You)
	assert.Equal(t, project.RoleMember, got.You.Then.Role)
}

// TestAMoveSaysWhoGetsIn (#3328): the lines of the new place that let people in,
// the lines of the old one that no longer do, and where the old one cannot be
// opened only that there may be some.
func TestAMoveSaysWhoGetsIn(t *testing.T) {
	places, s := world()
	ctx := context.Background()
	up := places["up"]
	up.team = append(up.team, named(priya, project.RoleMember))
	places["up"] = up
	got, err := s.PreviewMove(ctx, actor(priya), "a", "b")
	require.NoError(t, err)
	assert.Empty(t, got.In, "Sam and Lena are on the project itself")
	assert.Equal(t, []Way{{Email: alex, Name: "Alex Rivera", Project: "Store openings"}, {Persona: "analyst", People: 2, Project: "Store openings"}}, got.Out)
	assert.Equal(t, 2, got.Drops)
	assert.False(t, got.OutHidden)

	got, err = s.PreviewMove(ctx, actor(priya), "b", "up")
	require.ErrorIs(t, err, project.ErrNotAllowed, "a Member of a project does not move it")
	assert.Nil(t, got)

	got, err = s.PreviewMove(ctx, actor(priya), "down", "up")
	require.NoError(t, err)
	assert.True(t, got.OutHidden, "the project above today is one Priya cannot open")
	assert.Empty(t, got.Out)
	assert.Zero(t, got.Drops)
	for _, shift := range got.Shifts {
		assert.NotEqual(t, zoe, shift.Email, "nor may she learn who was there")
	}
	assert.Equal(t, []Way{{Email: alex, Name: "Alex Rivera", Project: "Store openings"}, {Persona: "analyst", People: 1, Project: "Store openings"}}, got.In)
}
