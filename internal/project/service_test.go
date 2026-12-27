package project

import (
	"context"
	"errors"
	"strings"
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
	assert.Equal(t, "About Acme website", v.Brief.Title)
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
	assert.ErrorContains(t, err, "under itself or one of its sub-projects")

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
	assert.ErrorContains(t, err, "is the only Lead of")
	assert.ErrorContains(t, svc.RemoveMember(ctx, priya, p.ID, "priya@example.com", ""), "is the only Lead of")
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
	require.NoError(t, svc.Relate(ctx, priya, Relation{A: a.ID, B: c.ID, Label: "same client"}))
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
	assert.Equal(t, "About P", pages[0].Title, "the page about the project first")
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
	got, err := svc.Reach(ctx, victor.Email, victor.Personas)
	require.NoError(t, err)
	assert.Equal(t, Folders{Read: []string{p.ID}, Write: []string{}, Lead: []string{}}, got, "a Viewer reads the folder and writes nothing")
	got, err = svc.Reach(ctx, priya.Email, priya.Personas)
	require.NoError(t, err)
	assert.Equal(t, Folders{Read: []string{p.ID}, Write: []string{p.ID}, Lead: []string{p.ID}}, got)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: victor.Email, Role: RoleMember}, nil)
	require.NoError(t, err)
	got, err = svc.Reach(ctx, victor.Email, victor.Personas)
	require.NoError(t, err)
	assert.Equal(t, []string{p.ID}, got.Write)
	assert.Empty(t, got.Lead, "a Member leads nothing")
	leads, err := svc.LeadsOf(ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{priya.Email}, leads)
	leads, err = svc.LeadsOf(ctx, "prj_none")
	require.NoError(t, err)
	assert.Empty(t, leads, "a project that is gone has nobody to ask")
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

// TestSecretsAreAnAdministratorsToName (#3158): anyone but an administrator
// is refused a secret everywhere an item is named, in one sentence that is the
// same whether or not the secret is there, and the project says nothing of a
// linked one.
func TestSecretsAreAnAdministratorsToName(t *testing.T) {
	ctx := context.Background()
	svc, repo, rec := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, admin, p.ID, KindSecret, "registrar-login"))
	require.NoError(t, svc.Link(ctx, priya, p.ID, KindSite, "acme-web"))

	said := map[string]bool{}
	for _, name := range []string{"registrar-login", "no-such-secret"} {
		for what, ask := range map[string]func() error{
			"link":          func() error { return svc.Link(ctx, priya, p.ID, KindSecret, name) },
			"unlink":        func() error { return svc.Unlink(ctx, priya, p.ID, KindSecret, name) },
			"projects of":   func() error { _, err := svc.ProjectsOf(ctx, priya, KindSecret, name); return err },
			"items' own":    func() error { _, err := svc.ItemsProjects(ctx, priya, KindSecret, []string{name}); return err },
			"items":         func() error { _, err := svc.ItemsOf(ctx, priya, p.ID, KindSecret, name); return err },
			"items within":  func() error { _, err := svc.ItemsWithin(ctx, priya, p.ID, KindSecret, name); return err },
			"linked ids":    func() error { _, err := svc.LinkedIDs(ctx, priya, p.ID, KindSecret, true); return err },
			"kind's counts": func() error { _, err := svc.KindCounts(ctx, priya, KindSecret, true); return err },
		} {
			err := ask()
			require.ErrorIs(t, err, ErrNotAllowed, what)
			said[err.Error()] = true
		}
		out, err := svc.LinkMany(ctx, priya, p.ID, []LinkItem{{Kind: KindSecret, Item: name}}, false)
		require.NoError(t, err)
		require.Len(t, out.Skipped, 1)
		said[out.Skipped[0].Reason] = true
	}
	assert.Len(t, said, 1, "one refusal, whatever is asked: %v", said)
	assert.Len(t, repo.links, 2, "nothing was linked or unlinked")

	for _, who := range []Actor{priya, admin} {
		v, err := svc.Get(ctx, who, p.ID)
		require.NoError(t, err)
		assert.NotContains(t, v.Items, KindSecret)
		assert.NotContains(t, v.ItemsHidden, KindSecret)
	}
	items, err := svc.ItemsOf(ctx, priya, p.ID, "", "")
	require.NoError(t, err)
	assert.NotContains(t, items, KindSecret)

	items, err = svc.ItemsOf(ctx, admin, p.ID, KindSecret, "")
	require.NoError(t, err)
	assert.Len(t, items[KindSecret], 1)
	in, err := svc.ProjectsOf(ctx, admin, KindSecret, "registrar-login")
	require.NoError(t, err)
	assert.Len(t, in, 1)
	require.NoError(t, svc.Unlink(ctx, admin, p.ID, KindSecret, "registrar-login"))
	last := (*rec)[len(*rec)-1]
	assert.Equal(t, recorded{"unlink", p.ID, map[string]any{"kind": KindSecret, "item": "registrar-login"}}, last)
}

// TestWithinAndTrees: a project with the ones below it, nearest first, and
// each active project with its own.
func TestWithinAndTrees(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	ids := make([]string, 0, 3)
	parent := ""
	for _, name := range []string{"A", "B", "C"} {
		p, err := svc.Create(ctx, priya, CreateInput{Name: name, Parent: parent})
		require.NoError(t, err)
		ids, parent = append(ids, p.ID), p.ID
	}
	names := func(refs []Ref) string {
		out := make([]string, 0, len(refs))
		for _, r := range refs {
			out = append(out, r.Name)
		}
		return strings.Join(out, "")
	}
	got, err := svc.Within(ctx, priya, ids[0], true)
	require.NoError(t, err)
	assert.Equal(t, "ABC", names(got))
	got, err = svc.Within(ctx, priya, ids[0], false)
	require.NoError(t, err)
	assert.Equal(t, "A", names(got))
	_, err = svc.Within(ctx, victor, ids[0], true)
	require.ErrorIs(t, err, ErrNotFound)

	archived := StatusArchived
	_, err = svc.Update(ctx, priya, ids[2], Patch{Status: &archived})
	require.NoError(t, err)
	trees, err := svc.Trees(ctx, priya, true)
	require.NoError(t, err)
	require.Len(t, trees, 2, "an archived project has no count of its own")
	assert.Equal(t, "ABC", names(trees[0]))
	trees, err = svc.Trees(ctx, priya, false)
	require.NoError(t, err)
	assert.Equal(t, "A", names(trees[0]))
}
