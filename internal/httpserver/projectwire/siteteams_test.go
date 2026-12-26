package projectwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// teamRepo: prj_web links acme-web; sam is its Lead by address, vic a
// Viewer by address, and the analyst persona its Members.
type teamRepo struct{ project.Repo }

func (teamRepo) Get(_ context.Context, id string) (*project.Project, error) {
	if id != "prj_web" {
		return nil, project.ErrNotFound
	}
	return &project.Project{ID: id, Name: "Website redesign"}, nil
}

func (teamRepo) Chain(_ context.Context, id string) ([]string, error) {
	if id != "prj_web" {
		return nil, project.ErrNotFound
	}
	return []string{id}, nil
}

func (teamRepo) Members(context.Context, []string) (map[string][]project.Member, error) {
	return map[string][]project.Member{"prj_web": {
		{ProjectID: "prj_web", Email: "sam@example.com", Role: project.RoleLead},
		{ProjectID: "prj_web", Email: "vic@example.com", Role: project.RoleViewer},
		{ProjectID: "prj_web", Persona: "analyst", Role: project.RoleMember},
	}}, nil
}

func (teamRepo) Links(context.Context, []string) ([]project.Link, error) {
	return []project.Link{{ProjectID: "prj_web", Kind: project.KindSite, ItemID: "acme-web"}}, nil
}

func (teamRepo) ProjectsOf(_ context.Context, kind, item string) ([]string, error) {
	if kind == project.KindSite && item == "acme-web" {
		return []string{"prj_web"}, nil
	}
	return []string{}, nil
}

func TestSiteTeams(t *testing.T) {
	ctx := context.Background()
	log := &logged{}
	svc := &project.Service{Repo: teamRepo{}, Record: recorder(log)}
	teams := siteTeams{svc: svc, reg: registry(t)}

	st, err := teams.Standing(ctx, "prj_web", "sam@example.com", "")
	require.NoError(t, err)
	assert.Equal(t, teamgrant.Standing{ByEmail: true, Manages: true, Role: "lead"}, st, "a Lead by address manages through a manage grant")
	st, _ = teams.Standing(ctx, "prj_web", "vic@example.com", "")
	assert.Equal(t, teamgrant.Standing{ByEmail: true, Role: "viewer"}, st, "a Viewer opens, never manages")
	st, _ = teams.Standing(ctx, "prj_web", "pat@example.com", "client-a+analyst")
	assert.Equal(t, teamgrant.Standing{}, st, "an external persona is on no team, whatever else it holds")
	st, _ = teams.Standing(ctx, "prj_web", "lee@example.com", "analyst")
	assert.Equal(t, teamgrant.Standing{ByPersona: true, Role: "member"}, st, "a persona Member opens, never manages")
	st, _ = teams.Standing(ctx, "prj_gone", "sam@example.com", "")
	assert.Equal(t, teamgrant.Standing{}, st, "a deleted project has no team")

	sam := sitesvc.Actor{Email: "sam@example.com"}
	stranger := sitesvc.Actor{Email: "mo@example.com"}
	name, ok := teams.Linked(ctx, sam, "prj_web", "acme-web")
	assert.True(t, ok)
	assert.Equal(t, "Website redesign", name)
	_, ok = teams.Linked(ctx, sam, "prj_web", "other-site")
	assert.False(t, ok, "a project that does not link the site")
	_, ok = teams.Linked(ctx, stranger, "prj_web", "acme-web")
	assert.False(t, ok, "a project the caller does not see")
	_, ok = teams.Linked(ctx, sitesvc.Actor{Email: "sam@example.com", EmailUnverified: true}, "prj_web", "acme-web")
	assert.False(t, ok, "an unverified address names no one")

	people, personas, ok := teams.Reach(ctx, sam, "prj_web")
	assert.True(t, ok)
	assert.Equal(t, []string{"sam@example.com", "vic@example.com"}, people)
	assert.Equal(t, []string{"analyst"}, personas)
	_, _, ok = teams.Reach(ctx, stranger, "prj_web")
	assert.False(t, ok)
	p, s := teams.Count(ctx, "prj_web")
	assert.Equal(t, [2]int{2, 1}, [2]int{p, s})

	assert.Equal(t, []siteteam.ProjectRef{{ID: "prj_web", Name: "Website redesign"}}, teams.Linking(ctx, sam, "acme-web"))
	assert.Empty(t, teams.Linking(ctx, stranger, "acme-web"))

	teams.Note(ctx, sitesvc.Actor{Email: "sam@example.com", Agent: true}, siteteam.ActionGrant, "prj_web", map[string]any{"site": "acme-web"})
	require.Len(t, log.events, 1, "the project's row is written for an agent's grant too")
	assert.Equal(t, "mcp", log.events[0].Parameters["surface"])
	assert.Equal(t, siteteam.ActionGrant, log.events[0].Parameters["action"])
	assert.Equal(t, "sam@example.com", log.events[0].UserEmail)
}

func TestSiteTeamAuditAndUnlink(t *testing.T) {
	ctx := context.Background()
	log := &logged{}
	siteAudit(log)(ctx, sitesvc.Actor{Email: "sam@example.com"}, "acme-web", map[string]any{"site": "acme-web", "project": "prj_web"})
	require.Len(t, log.events, 1)
	assert.Equal(t, "manage_site", log.events[0].ToolName)
	assert.Equal(t, "revoke", log.events[0].Parameters["command"])
	siteAudit(nil)(ctx, sitesvc.Actor{}, "x", nil)

	var gone []string
	teams := &siteteam.Service{Sites: unlinkSites{}, Store: &unlinkStore{gone: &gone}, Projects: nil}
	unlinkedSites(teams)(ctx, project.Actor{Email: "sam@example.com", Personas: []string{"analyst"}}, "prj_web", []project.Link{
		{Kind: project.KindSite, ItemID: "acme-web"}, {Kind: project.KindAsset, ItemID: "logo"},
	})
	assert.Equal(t, []string{"prj_web"}, gone, "only the site link's grant is removed")
}

type unlinkSites struct{}

func (unlinkSites) MayEdit(context.Context, sitesvc.Actor, *site.Site) error { return nil }

func (unlinkSites) Find(_ context.Context, ref string) (*site.Site, error) {
	if ref != "acme-web" {
		return nil, site.ErrNotFound
	}
	return &site.Site{ID: "site_1", Name: ref}, nil
}

func (unlinkSites) PermissionsOf(context.Context, sitesvc.Actor, *site.Site) (sitesvc.Permissions, error) {
	return sitesvc.Permissions{}, nil
}

type unlinkStore struct{ gone *[]string }

func (unlinkStore) TeamGrants(context.Context, string) ([]teamgrant.Grant, error) {
	return []teamgrant.Grant{{ProjectID: "prj_web", Level: site.LevelView}}, nil
}
func (unlinkStore) SetTeamGrant(context.Context, string, *teamgrant.Grant) error { return nil }
func (s *unlinkStore) RemoveTeamGrant(_ context.Context, _, projectID string) error {
	*s.gone = append(*s.gone, projectID)
	return nil
}
