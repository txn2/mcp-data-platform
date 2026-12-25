package grantstore

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

func TestTeams(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s, q := New(db), regexp.QuoteMeta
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
