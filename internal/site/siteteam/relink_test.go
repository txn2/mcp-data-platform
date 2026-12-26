package siteteam

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// An undo gives the team back what it had, and leaves alone what it was given
// since.
func TestRelinked(t *testing.T) {
	ctx := context.Background()
	svc, store, notes := fixture()
	var told []site.Change
	svc.Changes = func(_ context.Context, c site.Change) { told = append(told, c) }
	had := teamgrant.Grant{ProjectID: "prj_web", Level: site.LevelView, Environments: []string{"dev"}}
	require.NoError(t, svc.Relinked(ctx, sam, "acme-web", had))
	assert.Equal(t, had, store.grants["prj_web"])
	assert.Equal(t, []note{{ActionGrant, "prj_web"}}, *notes)
	require.Len(t, told, 1)
	assert.Equal(t, site.Change{
		SiteID: "site_1", Kind: site.ChangeAccess, Action: site.ActionShared, Environments: []string{"dev"},
		Subject: "prj_web", SubjectKind: site.SubjectTeam, Detail: site.LevelView, Actor: sam.Email,
	}, told[0])

	store.grants["prj_web"] = teamgrant.Grant{ProjectID: "prj_web", Level: site.LevelManage}
	require.NoError(t, svc.Relinked(ctx, sam, "acme-web", had))
	assert.Equal(t, site.LevelManage, store.grants["prj_web"].Level)
	require.NoError(t, svc.Relinked(ctx, sam, "gone", had), "a site that is gone has nothing to give")
	assert.Len(t, told, 1)
}

func TestStandsAndProjectName(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	stands, err := svc.Stands(ctx, "prj_web")
	require.NoError(t, err)
	assert.True(t, stands(sam.Email, nil, false).Manages)
	assert.Equal(t, "Website redesign", svc.ProjectName(ctx, sam, "prj_web", "acme-web"))
	assert.Empty(t, svc.ProjectName(ctx, mo, "prj_web", "acme-web"), "a project they do not see has no name")

	alone := &Service{}
	stands, err = alone.Stands(ctx, "prj_web")
	require.NoError(t, err)
	assert.Equal(t, teamgrant.Standing{}, stands(sam.Email, nil, false), "without projects nobody is on a team")
	assert.Empty(t, alone.ProjectName(ctx, sam, "prj_web", "acme-web"))
	var none *Service
	assert.Empty(t, none.ProjectName(ctx, sam, "prj_web", "acme-web"))
}
