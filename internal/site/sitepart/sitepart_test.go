package sitepart

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

const (
	owner   = "owner@example.com"
	manager = "manager@example.com"
	envProd = "prod"
	theSite = "marketing"
)

// fixture is a site with dev, stage and prod, prod runs release 1 and waits for
// an approval, and release 2 is not used anywhere.
func fixture() (Sites, *sitetest.Store) {
	store := &sitetest.Store{
		Sites: map[string]*site.Site{sitetest.ShopID: {
			ID: sitetest.ShopID, Name: theSite, OwnerEmail: owner, MainEnvironment: site.EnvDev,
			Environments: []site.Environment{{Name: site.EnvDev}, {Name: "stage"}, {Name: envProd, Release: 1, RequiresApproval: true}},
		}},
		Rels:      map[string][]site.Release{sitetest.ShopID: {{ID: "srel_2", SiteID: sitetest.ShopID, Number: 2}, {ID: "srel_1", SiteID: sitetest.ShopID, Number: 1}}},
		GrantList: []site.Grant{{Email: manager, Level: site.LevelManage}},
	}
	return Sites{Service: &sitesvc.Service{Store: store, Bucket: "portal", PublicScheme: "https"}}, store
}

// TestSiteEnvironments pins #2613: every environment of every site, with its
// owner and when it last moved (the site's time for one never moved), for an
// application's search for parts.
func TestSiteEnvironments(t *testing.T) {
	sites, store := fixture()
	ctx := context.Background()
	moved := time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)
	store.Sites[sitetest.ShopID].Environment(envProd).UpdatedAt = moved
	store.Sites[sitetest.ShopID].UpdatedAt = moved.Add(-time.Hour)

	got, err := sites.SiteEnvironments(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, []application.SiteEnvironment{
		{Site: theSite, Environment: site.EnvDev, Owner: owner, UpdatedAt: moved.Add(-time.Hour)},
		{Site: theSite, Environment: "stage", Owner: owner, UpdatedAt: moved.Add(-time.Hour)},
		{Site: theSite, Environment: envProd, Owner: owner, UpdatedAt: moved},
	}, got)

	delete(store.Sites, sitetest.ShopID)
	none, err := sites.SiteEnvironments(ctx)
	require.NoError(t, err)
	assert.NotNil(t, none, "an empty list is [], never null")

	store.Err = errors.New("down")
	_, err = sites.SiteEnvironments(ctx)
	require.ErrorIs(t, err, store.Err)
}

func TestReleaseExists(t *testing.T) {
	sites, _ := fixture()
	ctx := context.Background()
	assert.True(t, sites.ReleaseExists(ctx, theSite, 1))
	assert.False(t, sites.ReleaseExists(ctx, theSite, 3))
	assert.False(t, sites.ReleaseExists(ctx, "nope", 1))
}

// TestMayPin is #3753: the owner of an application moves a site with it only
// where they could move the site themselves, and asking moves nothing.
func TestMayPin(t *testing.T) {
	sites, store := fixture()
	ctx := context.Background()
	for name, c := range map[string]struct {
		who    application.Actor
		env    string
		number int
		says   string
	}{
		"the site's owner":                       {application.Actor{Email: owner}, "stage", 2, ""},
		"a manager of the site":                  {application.Actor{Email: manager}, "stage", 2, ""},
		"an administrator past an approval":      {application.Actor{Email: "admin@example.com", Admin: true}, envProd, 2, ""},
		"a release that is there already":        {application.Actor{Email: "stranger@example.com"}, envProd, 1, ""},
		"somebody else":                          {application.Actor{Email: "stranger@example.com"}, "stage", 2, "no such site"},
		"an environment that waits for approval": {application.Actor{Email: owner}, envProd, 2, "only once it is approved"},
		"an agent where a person decides":        {application.Actor{Email: owner, Agent: true}, "stage", 2, "a person decides what an agent changes"},
		"an agent in the site's own first":       {application.Actor{Email: owner, Agent: true}, site.EnvDev, 2, ""},
		"an environment the site does not have":  {application.Actor{Email: owner}, "qa", 2, "qa"},
	} {
		err := sites.MayPin(ctx, c.who, theSite, c.env, c.number)
		if c.says == "" {
			require.NoError(t, err, name)
			continue
		}
		require.ErrorContains(t, err, c.says, name)
	}
	require.ErrorIs(t, sites.MayPin(ctx, application.Actor{Email: owner}, "nope", "stage", 2), site.ErrNotFound)
	assert.Zero(t, store.Sites[sitetest.ShopID].Environment("stage").Release)
	assert.Equal(t, 1, store.Sites[sitetest.ShopID].Environment(envProd).Release)
	assert.Empty(t, store.Moves)
}
