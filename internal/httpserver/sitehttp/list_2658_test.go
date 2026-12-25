package sitehttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// TestList_QueriesAndPagesOnTheServer: q narrows the list with total counting
// every match, limit and offset page it, and a page or limit out of range is
// refused (#2658).
func TestList_QueriesAndPagesOnTheServer(t *testing.T) {
	f := newFixture(t)
	all := decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base, nil}, userOwner))
	require.NotEmpty(t, all.Sites)
	name := all.Sites[0].Name

	got := decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base + "?q=" + name, nil}, userOwner))
	assert.Equal(t, 1, got.Total)
	require.Len(t, got.Sites, 1)
	assert.Equal(t, name, got.Sites[0].Name)

	none := decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base + "?q=zz-no-such-site", nil}, userOwner))
	assert.Equal(t, 0, none.Total)
	assert.NotNil(t, none.Sites, "an empty list is [] (never null)")

	paged := decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base + "?limit=1&offset=50", nil}, userOwner))
	assert.Equal(t, all.Total, paged.Total)
	assert.Empty(t, paged.Sites)
	one := decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base + "?limit=1", nil}, userOwner))
	assert.Len(t, one.Sites, 1)

	for _, bad := range []string{"?limit=500", "?offset=-1", "?limit=x"} {
		f.statusIs(t, http.StatusBadRequest, route{http.MethodGet, base + bad, nil}, userOwner)
	}
}

// TestList_HoldsOnlyWhatTheCallerCanOpen: the list, its total and its search
// are over the sites a person manages or can open some of, and a search finds
// nothing by a domain of an environment they cannot open.
func TestList_HoldsOnlyWhatTheCallerCanOpen(t *testing.T) {
	f := newFixture(t)
	f.store.grants[siteID][userViewer.Email] = site.Grant{Email: userViewer.Email, Level: site.LevelView, Environments: []string{"stage"}}
	f.store.domains["www.client.example"] = &site.Domain{Hostname: "www.client.example", SiteID: siteID, Environment: envProd}
	f.store.sites["site_2"] = &site.Site{ID: "site_2", Name: "orchard", OwnerEmail: "kim@example.com", Environments: []site.Environment{{Name: site.EnvDev}, {Name: envProd}}}
	listed := func(u *portal.User, query string) SiteList {
		return decodeBody[SiteList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, base + query, nil}, u))
	}

	for _, query := range []string{"", "?q=" + siteName, "?q=orchard", "?q=www.client.example", "?limit=1"} {
		got := listed(userStranger, query)
		assert.Zero(t, got.Total, query)
		assert.Empty(t, got.Sites, query)
	}

	seen := listed(userViewer, "")
	assert.Equal(t, 1, seen.Total)
	require.Len(t, seen.Sites, 1)
	require.Len(t, seen.Sites[0].Environments, 1)
	assert.Equal(t, "stage", seen.Sites[0].Environments[0].Name)
	assert.Zero(t, listed(userViewer, "?q=www.client.example").Total)

	assert.Equal(t, 1, listed(userManager, "?q=www.client.example").Total)
	assert.Equal(t, 1, listed(userManager, "").Total)
	assert.Equal(t, 2, listed(userAdmin, "").Total)
}
