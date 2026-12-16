package project

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	priya  = Actor{Email: "priya@example.com", Personas: []string{"strategist"}}
	sam    = Actor{Email: "sam@example.com", Personas: []string{"web-team"}}
	victor = Actor{Email: "victor@example.com", Personas: []string{"analyst"}}
	out    = Actor{Email: "olive@example.com", Personas: []string{"analyst"}}
	admin  = Actor{Email: "admin@example.com", Admin: true}
)

type recorded struct {
	action, project string
	detail          map[string]any
}

func fixture() (*Service, *memRepo, *[]recorded) {
	repo := newMem()
	rec := &[]recorded{}
	svc := &Service{
		Repo: repo, Pages: &memPages{},
		Items: memItems{open: map[string][]string{
			"sam@example.com":   {"site/acme-web", "automation/sync"},
			"priya@example.com": {"site/acme-web", "automation/sync", "asset/logo"},
		}},
		Record: func(_ context.Context, _ Actor, action, project string, detail map[string]any) {
			*rec = append(*rec, recorded{action, project, detail})
		},
	}
	return svc, repo, rec
}

// TestProjects_TeamAndInheritance is #2892's first criteria: the creator is
// Lead with a brief; a persona added to the parent reaches the child; a
// child's own role for an inherited member wins; removing someone from the
// parent removes them below; anyone else gets no project at all.
func TestProjects_TeamAndInheritance(t *testing.T) {
	ctx := context.Background()
	svc, _, rec := fixture()
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID})
	require.NoError(t, err)
	assert.NotEmpty(t, web.BriefPageID, "the brief exists at once")

	v, err := svc.Get(ctx, priya, web.ID)
	require.NoError(t, err)
	assert.Equal(t, RoleLead, v.Role)
	require.NotNil(t, v.Brief)
	assert.Equal(t, "Brief", v.Brief.Title)
	assert.Equal(t, "Acme", v.Parent.Name)

	_, err = svc.Get(ctx, sam, web.ID)
	require.ErrorIs(t, err, ErrNotFound, "not on any team: as for a missing id")
	list, err := svc.List(ctx, out, ListFilter{})
	require.NoError(t, err)
	assert.Empty(t, list)

	_, err = svc.SetMember(ctx, priya, acme.ID, MemberInput{Persona: "web-team", Role: RoleMember}, nil)
	require.NoError(t, err)
	v, err = svc.Get(ctx, sam, web.ID)
	require.NoError(t, err, "a web-team member, never named on the child, sees it")
	assert.Equal(t, RoleMember, v.Role)
	require.Len(t, v.Team.Inherited, 1)
	assert.Equal(t, "web-team", v.Team.Inherited[0].Persona)
	assert.Equal(t, "Acme", v.Team.Inherited[0].FromName, "a reader on the parent sees its name")

	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: "sam@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)
	v, err = svc.Get(ctx, sam, web.ID)
	require.NoError(t, err)
	assert.Equal(t, RoleViewer, v.Role, "the child's own role wins")
	require.ErrorIs(t, svc.Link(ctx, sam, web.ID, KindSite, "acme-web"), ErrNotAllowed, "a Viewer links nothing")

	require.NoError(t, svc.RemoveMember(ctx, priya, web.ID, "sam@example.com", ""))
	require.NoError(t, svc.RemoveMember(ctx, priya, acme.ID, "", "web-team"))
	_, err = svc.Get(ctx, sam, web.ID)
	require.ErrorIs(t, err, ErrNotFound, "removed from the parent, gone below")

	_, err = svc.SetMember(ctx, priya, acme.ID, MemberInput{Email: "dana@example.com", Role: RoleMember}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: "sam@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)
	v, err = svc.Get(ctx, sam, web.ID)
	require.NoError(t, err)
	require.Len(t, v.Team.Inherited, 1)
	assert.Equal(t, "dana@example.com", v.Team.Inherited[0].Email)
	assert.Empty(t, v.Team.Inherited[0].FromName, "a reader on the child alone is not told the parent's name")

	actions := make([]string, 0, len(*rec))
	for _, r := range *rec {
		actions = append(actions, r.action)
	}
	assert.Equal(t, []string{"create", "create", "set_member", "set_member", "remove_member", "remove_member", "set_member", "set_member"}, actions)
}

func TestProjects_DepthAndCycles(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	a, _ := svc.Create(ctx, priya, CreateInput{Name: "A"})
	b, err := svc.Create(ctx, priya, CreateInput{Name: "B", Parent: a.ID})
	require.NoError(t, err)
	c, err := svc.Create(ctx, priya, CreateInput{Name: "C", Parent: b.ID})
	require.NoError(t, err)
	_, err = svc.Create(ctx, priya, CreateInput{Name: "D", Parent: c.ID})
	assert.ErrorContains(t, err, "3 levels deep", "a fourth level is refused")

	_, err = svc.Update(ctx, priya, a.ID, Patch{Parent: &c.ID})
	assert.ErrorContains(t, err, "under itself or one of its own sub-projects")

	other, _ := svc.Create(ctx, priya, CreateInput{Name: "Other"})
	_, err = svc.Update(ctx, priya, b.ID, Patch{Parent: &other.ID})
	require.NoError(t, err, "B and C fit under Other")
	_, err = svc.Create(ctx, sam, CreateInput{Name: "X", Parent: other.ID})
	require.ErrorIs(t, err, ErrNotFound, "a project under one you do not see")
}

func TestProjects_LastLeadAndExternal(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	_, err := svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "priya@example.com", Role: RoleMember}, nil)
	assert.ErrorContains(t, err, "last named Lead")
	assert.ErrorContains(t, svc.RemoveMember(ctx, priya, p.ID, "priya@example.com", ""), "last named Lead")
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "guest@client.example", Role: RoleViewer}, func(string) bool { return true })
	assert.ErrorContains(t, err, "external persona")
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "x@example.com", Persona: "web-team", Role: RoleViewer}, nil)
	assert.ErrorContains(t, err, "not both")
	_, err = svc.Create(ctx, Actor{Email: "g@client.example", External: true}, CreateInput{Name: "Q"})
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "victor@example.com", Role: RoleLead}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "priya@example.com", Role: RoleMember}, nil)
	require.NoError(t, err, "with another named Lead, the role changes")
}

// TestProjects_Fields: required, leads-only and connection fields, and a
// credential refused naming the field in any encoding.
func TestProjects_Fields(t *testing.T) {
	ctx := context.Background()
	svc, _, rec := fixture()
	_, err := svc.SaveField(ctx, priya, Field{Label: "Cost center", Type: FieldText})
	require.ErrorIs(t, err, ErrNotAllowed)
	cost, err := svc.SaveField(ctx, admin, Field{Label: "Cost center", Type: FieldText, Required: true, Visibility: VisibleLeads})
	require.NoError(t, err)
	sponsor, _ := svc.SaveField(ctx, admin, Field{Label: "Sponsor", Type: FieldPerson})
	analytics, _ := svc.SaveField(ctx, admin, Field{Label: "Analytics", Type: FieldConnection})
	stage, _ := svc.SaveField(ctx, admin, Field{Label: "Stage", Type: FieldChoice, Options: []string{"Discovery", "Build"}})

	_, err = svc.Create(ctx, priya, CreateInput{Name: "P"})
	assert.ErrorContains(t, err, "Cost center is required")
	p, err := svc.Create(ctx, priya, CreateInput{Name: "P", Values: map[string]string{
		cost.ID: "CC-4410", sponsor.ID: "dana@example.com", analytics.ID: "ga-acme", stage.ID: "Build",
	}})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, err)
	svc.ConnectionVisible = func(_ context.Context, a Actor, _ string) bool { return a.Email == "priya@example.com" }

	v, err := svc.Get(ctx, sam, p.ID)
	require.NoError(t, err)
	labels := map[string]FieldValue{}
	for _, f := range v.Fields {
		labels[f.Label] = f
	}
	assert.NotContains(t, labels, "Cost center", "a Member does not see a leads-only field")
	assert.Equal(t, "dana@example.com", labels["Sponsor"].Value)
	assert.True(t, labels["Analytics"].Hidden, "set, without a name the Member cannot see")
	assert.Empty(t, labels["Analytics"].Value)
	_, err = svc.Update(ctx, sam, p.ID, Patch{Values: map[string]string{cost.ID: "CC-1"}})
	require.ErrorIs(t, err, ErrNotAllowed)

	v, err = svc.Get(ctx, priya, p.ID)
	require.NoError(t, err)
	assert.Len(t, v.Fields, 4)

	secret := "sk_live_" + "51HxQabcdefghijklmnop"
	for _, form := range []string{secret, "password=" + base64.StdEncoding.EncodeToString([]byte(secret)), "api_key: " + hex.EncodeToString([]byte(secret))} {
		_, err = svc.Update(ctx, priya, p.ID, Patch{Values: map[string]string{sponsor.ID: "x@example.com", stage.ID: "Build", analytics.ID: form}})
		require.Error(t, err, form)
		assert.Contains(t, err.Error(), "Analytics holds")
		assert.NotContains(t, err.Error(), secret)
	}
	for _, r := range *rec {
		assert.NotContains(t, r.detail, "value", "an audit row names fields, never values")
	}

	_, err = svc.Update(ctx, priya, p.ID, Patch{Values: map[string]string{stage.ID: "Launch"}})
	assert.ErrorContains(t, err, "Stage is one of")
	_, err = svc.SaveField(ctx, admin, Field{ID: stage.ID, Label: "Stage", Type: FieldChoice, Options: []string{"Discovery"}})
	assert.ErrorContains(t, err, `1 projects use "Build"`)
	_, err = svc.SaveField(ctx, admin, Field{ID: sponsor.ID, Label: "Sponsor", Type: FieldText})
	assert.ErrorContains(t, err, "its type stays person")
	require.NoError(t, svc.DeleteField(ctx, admin, stage.ID))
}

func TestCheckValue(t *testing.T) {
	cases := []struct {
		f  Field
		v  string
		ok bool
	}{
		{Field{Type: FieldDate, Label: "Start"}, "2026-12-09", true},
		{Field{Type: FieldDate, Label: "Start"}, "12/09/2026", false},
		{Field{Type: FieldLink, Label: "Brief"}, "https://example.com/x", true},
		{Field{Type: FieldLink, Label: "Brief"}, "javascript:alert(1)", false},
		{Field{Type: FieldPerson, Label: "Sponsor"}, "not an address", false},
		{Field{Type: FieldLongText, Label: "Notes"}, "fine", true},
	}
	for _, c := range cases {
		assert.Equal(t, c.ok, checkValue(c.f, c.v) == nil, c.v)
	}
}

// TestProjects_LinksOpenNothing: a linked item is listed only to a reader
// its own rules let open it; linking needs the item open to the linker.
func TestProjects_LinksOpenNothing(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	q, _ := svc.Create(ctx, priya, CreateInput{Name: "Q"})
	_, _ = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, svc.Link(ctx, priya, p.ID, KindAsset, "logo"))
	require.NoError(t, svc.Link(ctx, priya, p.ID, KindSite, "acme-web"))
	require.NoError(t, svc.Link(ctx, priya, q.ID, KindSite, "acme-web"))
	assert.ErrorContains(t, svc.Link(ctx, sam, p.ID, KindAsset, "logo"), "that you can open")
	assert.ErrorContains(t, svc.Link(ctx, priya, p.ID, "ticket", "1"), "kind is one of")

	items, err := svc.ItemsOf(ctx, sam, p.ID, "", "")
	require.NoError(t, err)
	assert.Len(t, items[KindSite], 1)
	assert.Empty(t, items[KindAsset], "neither its name nor a count")

	both, err := svc.ProjectsOf(ctx, priya, KindSite, "acme-web")
	require.NoError(t, err)
	assert.Len(t, both, 2)
	one, err := svc.ProjectsOf(ctx, sam, KindSite, "acme-web")
	require.NoError(t, err)
	assert.Len(t, one, 1, "only the project sam is on")

	found, err := svc.ItemsOf(ctx, priya, p.ID, "", "name of logo")
	require.NoError(t, err)
	assert.Len(t, found[KindAsset], 1)
	assert.Empty(t, found[KindSite])

	require.NoError(t, svc.Unlink(ctx, priya, p.ID, KindAsset, "logo"))
	assert.ErrorContains(t, svc.Unlink(ctx, priya, p.ID, KindAsset, "logo"), "not linked")
}

// TestItemsProjects holds #2990: each row names only the projects its
// reader is on, [] for an item in none, and the ask is bounded.
func TestItemsProjects(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	q, _ := svc.Create(ctx, priya, CreateInput{Name: "Q"})
	_, _ = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, svc.Link(ctx, priya, p.ID, KindSite, "acme-web"))
	require.NoError(t, svc.Link(ctx, priya, q.ID, KindSite, "acme-web"))

	all, err := svc.ItemsProjects(ctx, priya, KindSite, []string{"acme-web", "other"})
	require.NoError(t, err)
	assert.Len(t, all["acme-web"], 2)
	assert.Equal(t, []Ref{}, all["other"])
	mine, err := svc.ItemsProjects(ctx, sam, KindSite, []string{"acme-web"})
	require.NoError(t, err)
	assert.Equal(t, []Ref{{ID: p.ID, Name: "P", Status: p.Status}}, mine["acme-web"], "only the project sam is on")

	_, err = svc.ItemsProjects(ctx, priya, "ticket", []string{"1"})
	assert.ErrorContains(t, err, "kind is one of")
	_, err = svc.ItemsProjects(ctx, priya, KindSite, make([]string, maxItemsAsked+1))
	assert.ErrorContains(t, err, "at most 500 items")
}

func TestProjects_ArchiveDeleteRelate(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := fixture()
	a, _ := svc.Create(ctx, priya, CreateInput{Name: "A"})
	b, _ := svc.Create(ctx, priya, CreateInput{Name: "B", Parent: a.ID})
	c, _ := svc.Create(ctx, priya, CreateInput{Name: "C"})
	require.NoError(t, svc.Relate(ctx, priya, a.ID, c.ID, "same client"))
	v, err := svc.Get(ctx, priya, a.ID)
	require.NoError(t, err)
	require.Len(t, v.Related, 1)
	assert.Equal(t, "same client", v.Related[0].Label)
	require.Len(t, v.Children, 1)

	archived := StatusArchived
	_, err = svc.Update(ctx, priya, a.ID, Patch{Status: &archived})
	require.NoError(t, err)
	list, _ := svc.List(ctx, priya, ListFilter{})
	names := make([]string, 0, len(list))
	for _, s := range list {
		names = append(names, s.Name)
	}
	assert.NotContains(t, names, "A")

	assert.ErrorContains(t, svc.Delete(ctx, priya, a.ID), "has sub-projects")
	require.NoError(t, svc.Delete(ctx, priya, b.ID))
	require.NoError(t, svc.Delete(ctx, priya, a.ID))
	assert.NotContains(t, repo.projects, a.ID)
	require.NoError(t, svc.Unrelate(ctx, priya, c.ID, a.ID))
}

func TestProjects_Knowledge(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	req, err := svc.AddPage(ctx, priya, p.ID, PageInput{Title: "Requirements", Body: "## Booking"})
	require.NoError(t, err)
	_, err = svc.AddPage(ctx, priya, p.ID, PageInput{Title: "Accessibility", ParentPageID: req})
	require.NoError(t, err)
	pages, err := svc.Knowledge(ctx, priya, p.ID)
	require.NoError(t, err)
	require.Len(t, pages, 3)
	assert.Equal(t, "Brief", pages[0].Title, "the brief first")
	brief, err := svc.ReadPage(ctx, priya, p.ID, "")
	require.NoError(t, err)
	assert.Contains(t, brief.Body, "**Goal.**")
	_, err = svc.Knowledge(ctx, sam, p.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = svc.ReadPage(ctx, priya, p.ID, "kp_other")
	assert.ErrorContains(t, err, "has no page")
}

// TestProjects_APageIsPlacedUnderTheProjectsOwn: a parent in another project
// and one that does not exist are refused in the same words (#3048).
func TestProjects_APageIsPlacedUnderTheProjectsOwn(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	mine, _ := svc.Create(ctx, priya, CreateInput{Name: "Mine"})
	other, _ := svc.Create(ctx, sam, CreateInput{Name: "Other"})
	theirs, err := svc.AddPage(ctx, sam, other.ID, PageInput{Title: "Private plan"})
	require.NoError(t, err)

	said := map[string]bool{}
	for _, parent := range []string{theirs, "kp_none"} {
		_, err := svc.AddPage(ctx, priya, mine.ID, PageInput{Title: "Under", ParentPageID: parent})
		var no *RefusedError
		require.ErrorAs(t, err, &no)
		assert.NotContains(t, err.Error(), parent)
		said[err.Error()] = true
	}
	assert.Len(t, said, 1, "one answer for both")

	pages, err := svc.Knowledge(ctx, priya, mine.ID)
	require.NoError(t, err)
	assert.Len(t, pages, 1, "only the brief")
}

// TestProjects_AddPageRefusals: what stops a page being added, each said.
func TestProjects_AddPageRefusals(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})

	_, err := svc.AddPage(ctx, sam, p.ID, PageInput{Title: "Plan"})
	require.ErrorIs(t, err, ErrNotFound, "a project the caller is not on is not there")
	_, err = svc.AddPage(ctx, priya, p.ID, PageInput{Title: "  "})
	require.ErrorContains(t, err, "a page has a title")

	store := svc.Pages
	svc.Pages = failingPages{store}
	_, err = svc.AddPage(ctx, priya, p.ID, PageInput{Title: "Plan"})
	require.ErrorIs(t, err, errPages)
	_, err = svc.AddPage(ctx, priya, p.ID, PageInput{Title: "Plan", ParentPageID: "kp_1"})
	require.ErrorIs(t, err, errPages, "a parent that cannot be checked is not assumed")

	svc.Pages = nil
	_, err = svc.AddPage(ctx, priya, p.ID, PageInput{Title: "Plan"})
	require.ErrorContains(t, err, "keeps no knowledge pages")
}

var errPages = errors.New("the page store is down")

// failingPages is a page store that answers nothing.
type failingPages struct{ Pages }

func (failingPages) Create(context.Context, string, PageInput, string) (string, error) {
	return "", errPages
}

func (failingPages) List(context.Context, string) ([]Page, error) { return nil, errPages }

func TestReach(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	_, _ = svc.SetMember(ctx, priya, p.ID, MemberInput{Persona: "analyst", Role: RoleViewer}, nil)
	read, write, err := svc.Reach(ctx, victor.Email, victor.Personas)
	require.NoError(t, err)
	assert.Equal(t, []string{p.ID}, read)
	assert.Empty(t, write, "a Viewer reads the folder and writes nothing")
	read, write, err = svc.Reach(ctx, priya.Email, priya.Personas)
	require.NoError(t, err)
	assert.Equal(t, []string{p.ID}, read)
	assert.Equal(t, []string{p.ID}, write)
}

// TestProjects_ExternalNeverSees: an address put on a team before its person
// signed in as an external persona reaches nothing through it.
func TestProjects_ExternalNeverSees(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})
	_, err := svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "dana@client.example", Role: RoleViewer}, func(string) bool { return false })
	require.NoError(t, err)
	dana := Actor{Email: "dana@client.example", External: true}
	_, err = svc.Get(ctx, dana, p.ID)
	require.ErrorIs(t, err, ErrNotFound)
	list, err := svc.List(ctx, dana, ListFilter{})
	require.NoError(t, err)
	assert.Empty(t, list)
}

// TestSetMember_RefusesUnknownAndExternalPersonas holds #2988 and #2986: a
// persona the deployment does not have, or an external one, is refused, and
// the answer carries the stored added_at (#2973).
func TestSetMember_RefusesUnknownAndExternalPersonas(t *testing.T) {
	svc, _, _ := fixture()
	ctx := context.Background()
	svc.Persona = func(name string) (bool, bool) {
		switch name {
		case "web-team":
			return true, false
		case "client":
			return true, true
		}
		return false, false
	}
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Acme web"})
	require.NoError(t, err)

	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Persona: "dan", Role: RoleMember}, nil)
	require.ErrorContains(t, err, `there is no persona named "dan"`)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Persona: "client", Role: RoleViewer}, nil)
	require.ErrorContains(t, err, "client is an external persona")

	m, err := svc.SetMember(ctx, priya, p.ID, MemberInput{Persona: "web-team", Role: RoleMember}, nil)
	require.NoError(t, err)
	assert.False(t, m.AddedAt.IsZero(), "the stored added_at, never the zero time")
	again, err := svc.SetMember(ctx, priya, p.ID, MemberInput{Persona: "web-team", Role: RoleViewer}, nil)
	require.NoError(t, err)
	assert.Equal(t, m.AddedAt, again.AddedAt, "a role change keeps when it was first added")
}

// TestGet_MarksAnUnknownPersona shows a stored entry naming no persona as
// such (#2988), so it can be removed.
func TestGet_MarksAnUnknownPersona(t *testing.T) {
	svc, repo, _ := fixture()
	ctx := context.Background()
	parent, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Acme web", Parent: parent.ID})
	require.NoError(t, err)
	repo.members = append(repo.members, Member{ProjectID: p.ID, Persona: "dan", Role: RoleMember},
		Member{ProjectID: parent.ID, Persona: "gone", Role: RoleViewer}, Member{ProjectID: p.ID, Persona: "web-team", Role: RoleViewer})
	svc.Persona = func(name string) (bool, bool) { return name == "web-team", false }
	v, err := svc.Get(ctx, priya, p.ID)
	require.NoError(t, err)
	unknown := map[string]bool{}
	for _, m := range v.Team.Own {
		unknown[m.Persona] = m.UnknownPersona
	}
	for _, m := range v.Team.Inherited {
		unknown[m.Persona] = m.UnknownPersona
	}
	assert.True(t, unknown["dan"])
	assert.True(t, unknown["gone"])
	assert.False(t, unknown["web-team"])
	assert.False(t, unknown[""], "a person is never an unknown persona")
}

// A link the reader cannot open is counted by kind and never named.
func TestHiddenLinks(t *testing.T) {
	links := []Link{
		{Kind: KindResource, ItemID: "r1"},
		{Kind: KindResource, ItemID: "r2"},
		{Kind: KindResource, ItemID: "r3"},
		{Kind: KindSite, ItemID: "s1"},
	}
	items := map[string][]Item{KindResource: {{ID: "r1"}}, KindSite: {{ID: "s1"}}}
	assert.Equal(t, map[string]int{KindResource: 2}, hiddenLinks(links, items))
	assert.Equal(t, map[string]int{}, hiddenLinks(nil, nil))
}

// TestProjects_FieldUses (#3097): an administrator's field list carries how
// many projects hold a value for each field, 0 for one none holds, one fewer
// after a project clears its value; nobody else's list carries it, and a
// save ignores a count it is sent.
func TestProjects_FieldUses(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := fixture()
	region, err := svc.SaveField(ctx, admin, Field{Label: "Region", Type: FieldChoice, Options: []string{"East", "West"}})
	require.NoError(t, err)
	sent := 99
	launch, err := svc.SaveField(ctx, admin, Field{Label: "Launch date", Type: FieldDate, Uses: &sent})
	require.NoError(t, err)
	assert.Nil(t, launch.Uses, "a save ignores the count it is sent")
	var first string
	for i := range 12 {
		p, err := svc.Create(ctx, priya, CreateInput{Name: "P" + string(rune('a'+i)), Values: map[string]string{region.ID: "East"}})
		require.NoError(t, err)
		first = p.ID
	}

	uses := func(a Actor) map[string]*int {
		list, err := svc.FieldsFor(ctx, a)
		require.NoError(t, err)
		out := map[string]*int{}
		for _, f := range list {
			out[f.Label] = f.Uses
		}
		return out
	}
	got := uses(admin)
	require.NotNil(t, got["Region"])
	assert.Equal(t, 12, *got["Region"])
	require.NotNil(t, got["Launch date"])
	assert.Zero(t, *got["Launch date"], "a field no project uses is 0, not absent")
	for label, n := range uses(priya) {
		assert.Nil(t, n, "%s: a non-administrator's list carries no count", label)
	}

	_, err = svc.Update(ctx, priya, first, Patch{Values: map[string]string{region.ID: ""}})
	require.NoError(t, err)
	assert.Equal(t, 11, *uses(admin)["Region"], "a cleared value is one fewer")

	svc.Repo = countsFail{repo}
	_, err = svc.FieldsFor(ctx, admin)
	assert.Error(t, err)
}

// countsFail is a store whose field counts cannot be read.
type countsFail struct{ *memRepo }

func (countsFail) FieldUseCounts(context.Context) (map[string]int, error) {
	return nil, errors.New("db down")
}
