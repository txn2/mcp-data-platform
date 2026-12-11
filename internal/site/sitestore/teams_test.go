package sitestore

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// fakeTeams stands each address on the projects it lists.
type fakeTeams map[string]teamgrant.Standing // "<project>/<email or persona>"

func (f fakeTeams) Standing(_ context.Context, projectID, email, persona string) (teamgrant.Standing, error) {
	if st, ok := f[projectID+"/"+email]; ok {
		return st, nil
	}
	return f[projectID+"/"+persona], nil
}

func TestTeamGrants_Store(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(q("FROM site_project_grants WHERE site_id = $1")).WithArgs("site_1").
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "level", "environments", "granted_by", "created_at"}).
			AddRow("prj_1", "view", "{dev}", "jane@example.com", at))
	got, err := s.TeamGrants(ctx, "site_1")
	require.NoError(t, err)
	assert.Equal(t, []teamgrant.Grant{{ProjectID: "prj_1", Level: "view", Environments: []string{"dev"}, GrantedBy: "jane@example.com", CreatedAt: at}}, got)

	mock.ExpectQuery(q("INSERT INTO site_project_grants")).WithArgs("site_1", "prj_1", "manage", "{}", "jane@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(at))
	g := &teamgrant.Grant{ProjectID: "prj_1", Level: "manage", GrantedBy: "jane@example.com"}
	require.NoError(t, s.SetTeamGrant(ctx, "site_1", g))
	assert.Equal(t, at, g.CreatedAt)

	mock.ExpectExec(q("DELETE FROM site_project_grants")).WithArgs("site_1", "prj_1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RemoveTeamGrant(ctx, "site_1", "prj_1"))
	mock.ExpectExec(q("DELETE FROM site_project_grants")).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.RemoveTeamGrant(ctx, "site_1", "prj_1"), site.ErrNoGrant)
}

// A team grant opens an environment to the team as it stands now, and
// manages the site through the Leads and Members it names by address.
func TestTeamGrants_Access(t *testing.T) {
	ctx := context.Background()
	teamgrant.Install(fakeTeams{
		"prj_1/sam@example.com": {ByEmail: true, Manages: true},
		"prj_1/vic@example.com": {ByEmail: true},
		"prj_1/web-team":        {ByPersona: true},
	})
	t.Cleanup(func() { teamgrant.Install(nil) })
	s, mock := newMock(t)
	cols := []string{"owner_email", "internal_view", "by_email", "by_persona", "teams"}
	access := func(email, persona string) *site.Access {
		mock.ExpectQuery(q("FROM site_project_grants t")).
			WillReturnRows(sqlmock.NewRows(cols).AddRow("jane@example.com", false, false, false, "{prj_1}"))
		a, err := s.SiteAccess(ctx, "site_1", "dev", email, persona)
		require.NoError(t, err)
		return a
	}
	assert.True(t, access("vic@example.com", "").ByEmail)
	assert.True(t, access("pat@example.com", "web-team").ByPersona)
	got := access("out@example.com", "analyst")
	assert.False(t, got.ByEmail || got.ByPersona)

	levels := func(email, own string) string {
		mock.ExpectQuery(q("SELECT level FROM site_grants")).WillReturnRows(sqlmock.NewRows([]string{"level"}).AddRow(own))
		if own != site.LevelManage {
			mock.ExpectQuery(q("FROM site_project_grants WHERE site_id = $1 AND level = 'manage'")).
				WillReturnRows(sqlmock.NewRows([]string{"project_id"}).AddRow("prj_1"))
		}
		level, err := s.HeldLevel(ctx, "site_1", email)
		require.NoError(t, err)
		return level
	}
	assert.Equal(t, site.LevelManage, levels("sam@example.com", "view"), "a named Member manages through the team")
	assert.Equal(t, site.LevelView, levels("vic@example.com", "view"), "a Viewer does not")
	assert.Equal(t, site.LevelManage, levels("own@example.com", "manage"))
	require.NoError(t, mock.ExpectationsWereMet())

	teamgrant.Install(nil)
	assert.Equal(t, teamgrant.Standing{}, teamgrant.StandingOf(ctx, "prj_1", "sam@example.com", ""), "no reader, no standing")
}
