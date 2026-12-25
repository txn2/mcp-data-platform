package siteteam

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

type fakeSites struct {
	st    *site.Site
	perms map[string]sitesvc.Permissions // by email
}

func (f fakeSites) Find(_ context.Context, ref string) (*site.Site, error) {
	if ref == f.st.Name || ref == f.st.ID {
		return f.st, nil
	}
	return nil, site.ErrNotFound
}

func (f fakeSites) PermissionsOf(_ context.Context, a sitesvc.Actor, _ *site.Site) (sitesvc.Permissions, error) {
	return f.perms[a.Email], nil
}

func (f fakeSites) MayEdit(_ context.Context, a sitesvc.Actor, _ *site.Site) error {
	if !f.perms[a.Email].Manage {
		return site.ErrNotAllowed
	}
	return nil
}

type memStore struct{ grants map[string]teamgrant.Grant }

func (m *memStore) TeamGrants(_ context.Context, _ string) ([]teamgrant.Grant, error) {
	out := make([]teamgrant.Grant, 0, len(m.grants))
	for _, g := range m.grants {
		out = append(out, g)
	}
	return out, nil
}

func (m *memStore) SetTeamGrant(_ context.Context, _ string, g *teamgrant.Grant) error {
	m.grants[g.ProjectID] = *g
	return nil
}

func (m *memStore) RemoveTeamGrant(_ context.Context, _, projectID string) error {
	if _, ok := m.grants[projectID]; !ok {
		return site.ErrNoGrant
	}
	delete(m.grants, projectID)
	return nil
}

type note struct{ action, project string }

// fakeProjects: "prj_web" links acme-web and is seen by jane and sam.
type fakeProjects struct{ notes *[]note }

func (fakeProjects) Linked(_ context.Context, a sitesvc.Actor, projectID, siteName string) (string, bool) {
	if projectID == "prj_web" && siteName == "acme-web" && (a.Email == "jane@example.com" || a.Email == "sam@example.com") {
		return "Website redesign", true
	}
	return "", false
}

func (fakeProjects) Reach(_ context.Context, a sitesvc.Actor, _ string) (people, personas []string, ok bool) {
	return []string{"sam@example.com", "vic@example.com"}, []string{"web-team"}, a.Email != "mo@example.com"
}

func (fakeProjects) Stands(context.Context, string) (func(email string, personas []string, external bool) teamgrant.Standing, error) {
	return func(email string, _ []string, external bool) teamgrant.Standing {
		if external || email != "sam@example.com" {
			return teamgrant.Standing{}
		}
		return teamgrant.Standing{ByEmail: true, Manages: true, Role: "lead"}
	}, nil
}

func (fakeProjects) Count(context.Context, string) (people, personas int) { return 2, 1 }

func (f fakeProjects) Linking(_ context.Context, a sitesvc.Actor, _ string) []ProjectRef {
	if _, ok := f.Linked(context.Background(), a, "prj_web", "acme-web"); ok {
		return []ProjectRef{{ID: "prj_web", Name: "Website redesign"}}
	}
	return []ProjectRef{}
}

func (f fakeProjects) Note(_ context.Context, _ sitesvc.Actor, action, projectID string, _ map[string]any) {
	*f.notes = append(*f.notes, note{action, projectID})
}

var (
	jane = sitesvc.Actor{Email: "jane@example.com"} // the owner
	sam  = sitesvc.Actor{Email: "sam@example.com"}  // manages, on the team
	mo   = sitesvc.Actor{Email: "mo@example.com"}   // manages, not on the team
	pat  = sitesvc.Actor{Email: "pat@example.com"}  // nothing
)

func fixture() (*Service, *memStore, *[]note) {
	st := &site.Site{ID: "site_1", Name: "acme-web", Environments: []site.Environment{{Name: "dev"}, {Name: "staging"}}}
	store := &memStore{grants: map[string]teamgrant.Grant{}}
	notes := &[]note{}
	return &Service{
		Sites: fakeSites{st: st, perms: map[string]sitesvc.Permissions{
			jane.Email: {Manage: true, Own: true}, sam.Email: {Manage: true}, mo.Email: {Manage: true},
		}},
		Store:    store,
		Projects: fakeProjects{notes: notes},
	}, store, notes
}

func TestTeamGrant_Rules(t *testing.T) {
	ctx := context.Background()
	svc, store, notes := fixture()

	_, err := svc.Grant(ctx, sam, "acme-web", GrantRequest{Project: "prj_web", Level: site.LevelManage})
	require.ErrorIs(t, err, site.ErrNotAllowed, "manage needs owner authority")
	_, err = svc.Grant(ctx, pat, "acme-web", GrantRequest{Project: "prj_web"})
	require.ErrorIs(t, err, site.ErrNotAllowed, "not a manager")
	_, err = svc.Grant(ctx, mo, "acme-web", GrantRequest{Project: "prj_web"})
	require.ErrorContains(t, err, "that you can see links site", "a manager who cannot see the project")
	_, err = svc.Grant(ctx, jane, "acme-web", GrantRequest{Project: "prj_web", Level: site.LevelManage, Environments: []string{"dev"}})
	require.ErrorContains(t, err, "whole site")
	_, err = svc.Grant(ctx, jane, "acme-web", GrantRequest{Project: "prj_web", Environments: []string{"prod"}})
	require.ErrorIs(t, err, site.ErrNoEnvironment)
	_, err = svc.Grant(ctx, jane, "acme-web", GrantRequest{Project: "prj_web", Level: "owner"})
	require.ErrorContains(t, err, "level:")

	g, err := svc.Grant(ctx, sam, "acme-web", GrantRequest{Project: "prj_web", Environments: []string{"dev", "dev"}})
	require.NoError(t, err)
	assert.Equal(t, site.LevelView, g.Level)
	assert.Equal(t, []string{"dev"}, g.Environments)
	assert.Equal(t, "Website redesign", g.ProjectName)

	_, err = svc.Grant(ctx, jane, "acme-web", GrantRequest{Project: "prj_web", Level: site.LevelManage})
	require.NoError(t, err)
	assert.Equal(t, site.LevelManage, store.grants["prj_web"].Level)
	_, err = svc.Grant(ctx, sam, "acme-web", GrantRequest{Project: "prj_web"})
	require.ErrorIs(t, err, site.ErrNotAllowed, "turning a manage grant down is the owner's")

	list, err := svc.List(ctx, mo, "acme-web")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Empty(t, list[0].ProjectName, "a manager who cannot see the project sees no name")
	assert.Empty(t, list[0].People, "nor its members")
	assert.Equal(t, 2, list[0].PeopleCount)
	assert.Equal(t, 1, list[0].PersonaCount)
	names, err := svc.Names(ctx, mo, "acme-web")
	require.NoError(t, err)
	assert.Equal(t, []string{"a project's team"}, names)
	names, _ = svc.Names(ctx, sam, "acme-web")
	assert.Equal(t, []string{"the Website redesign team"}, names)
	_, err = svc.Names(ctx, pat, "acme-web")
	require.ErrorIs(t, err, site.ErrNotAllowed)
	list, _ = svc.List(ctx, sam, "acme-web")
	assert.Equal(t, []string{"sam@example.com", "vic@example.com"}, list[0].People)
	_, err = svc.List(ctx, pat, "acme-web")
	require.ErrorIs(t, err, site.ErrNotAllowed)
	refs, err := svc.Candidates(ctx, sam, "acme-web")
	require.NoError(t, err)
	assert.Equal(t, []ProjectRef{{ID: "prj_web", Name: "Website redesign"}}, refs)
	refs, _ = svc.Candidates(ctx, mo, "acme-web")
	assert.Empty(t, refs, "a project the manager does not see is not offered")
	_, err = svc.Candidates(ctx, pat, "acme-web")
	require.ErrorIs(t, err, site.ErrNotAllowed)

	require.ErrorIs(t, svc.Revoke(ctx, mo, "acme-web", "prj_web"), site.ErrNotAllowed, "a manage grant is the owner's to remove")
	require.NoError(t, svc.Revoke(ctx, jane, "acme-web", "prj_web"))
	require.ErrorContains(t, svc.Revoke(ctx, jane, "acme-web", "prj_web"), "no grant")

	_, err = svc.Grant(ctx, sam, "acme-web", GrantRequest{Project: "prj_web"})
	require.NoError(t, err)
	require.NoError(t, svc.Revoke(ctx, mo, "acme-web", "prj_web"), "a view grant any manager removes, project seen or not")

	assert.Equal(t, []note{
		{ActionGrant, "prj_web"}, {ActionGrant, "prj_web"}, {ActionRevoke, "prj_web"}, {ActionGrant, "prj_web"}, {ActionRevoke, "prj_web"},
	}, *notes)
}

func TestTeamGrant_GoesWithTheLink(t *testing.T) {
	ctx := context.Background()
	svc, store, notes := fixture()
	var audited []map[string]any
	svc.SiteAudit = func(_ context.Context, _ sitesvc.Actor, _ string, params map[string]any) {
		audited = append(audited, params)
	}
	_, err := svc.Grant(ctx, jane, "acme-web", GrantRequest{Project: "prj_web"})
	require.NoError(t, err)

	kept := svc.Held(ctx, "prj_web", "acme-web")
	require.NotNil(t, kept)
	svc.Unlinked(ctx, sam, "prj_web", "acme-web")
	assert.Empty(t, store.grants)
	assert.Nil(t, svc.Held(ctx, "prj_web", "acme-web"))
	for _, tc := range []struct {
		name  string
		kept  Kept
		wants bool
	}{
		{"acme-web", *kept, true},
		{"acme-web", Kept{Grant: kept.Grant, SiteID: "site_0", Owner: kept.Owner}, false},
		{"acme-web", Kept{Grant: kept.Grant, SiteID: kept.SiteID, Owner: "lena@example.com"}, false},
		{"gone", *kept, false},
	} {
		stands, err := svc.StillTheirs(ctx, tc.name, tc.kept)
		require.NoError(t, err)
		assert.Equal(t, tc.wants, stands, "%s %+v", tc.name, tc.kept)
	}
	assert.Equal(t, note{ActionRevoke, "prj_web"}, (*notes)[len(*notes)-1])
	assert.Equal(t, []map[string]any{{"site": "acme-web", "project": "prj_web", "reason": "unlinked"}}, audited)

	svc.Unlinked(ctx, sam, "prj_web", "acme-web")
	svc.Unlinked(ctx, sam, "prj_web", "no-such-site")
	assert.Len(t, audited, 1, "nothing to remove, nothing recorded")
}
