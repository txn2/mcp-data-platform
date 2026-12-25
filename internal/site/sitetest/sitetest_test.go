package sitetest

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// A release holds what its files make of the one before, as in the database.
func TestReleases(t *testing.T) {
	w := New()
	ctx := t.Context()
	require.Equal(t, 1, w.Publish(ctx, "One", map[string]string{"index.html": "1", "a.txt": "a"}))
	require.Equal(t, 2, w.Publish(ctx, "Two", map[string]string{"index.html": "2"}))
	assert.Zero(t, w.Publish(ctx, "", nil))
	rel, err := w.Store.Release(ctx, ShopID, 2)
	require.NoError(t, err)
	files, err := w.Store.Tree(ctx, rel.ID, site.TreeOutput)
	require.NoError(t, err)
	assert.Len(t, files, 1)
	_, err = w.Ops.Promote(ctx, Jane, sitesvc.PromoteRequest{Site: Shop, To: Stage})
	require.NoError(t, err)
	moves, err := w.Store.Deployments(ctx, ShopID, Stage, 5)
	require.NoError(t, err)
	assert.Equal(t, 2, moves[0].To)
	found, err := w.Store.FindReleases(ctx, ShopID, "one")
	require.NoError(t, err)
	assert.Equal(t, []int{1}, found)
	kept, err := w.Store.KeptBy(ctx, ShopID)
	require.NoError(t, err)
	assert.NotEmpty(t, kept[2])
	stored, err := w.Store.StoredFiles(ctx, ShopID)
	require.NoError(t, err)
	assert.NotEmpty(t, stored)
	route, err := w.Store.RouteEnv(ctx, Shop, Stage)
	require.NoError(t, err)
	assert.Equal(t, 2, route.Release.Number)
	_, err = w.Store.RouteEnv(ctx, Shop, "none")
	assert.Error(t, err)
}

func TestSettingsAndAccess(t *testing.T) {
	w := New()
	ctx := t.Context()
	open := true
	_, err := w.Ops.SetEnvironment(ctx, Jane, Shop, Stage, sitesvc.EnvironmentChange{InternalView: &open})
	require.NoError(t, err)
	_, err = w.Ops.SetStatus(ctx, Jane, Shop, Stage, siteenv.StatusChange{Status: site.StatusOffline})
	require.NoError(t, err)
	assert.Equal(t, site.StatusOffline, w.Site().Environment(Stage).Status)
	reaches, err := w.Store.Reaches(ctx, Vi.Email, Vi.Persona)
	require.NoError(t, err)
	assert.True(t, reaches[ShopID].Access[site.EnvProd].ByEmail)
	assert.False(t, reaches[ShopID].Access[site.EnvDev].ByEmail)
	require.NoError(t, w.Store.RemoveGrant(ctx, ShopID, Vi.Email, ""))
	assert.Len(t, w.Store.GrantList, 1)
	assert.ErrorIs(t, w.Store.CheckFolder(ctx, site.Mount{Folder: Closed}), sitesvc.ErrNoFolder)
	require.NoError(t, w.Store.Create(ctx, &site.Site{ID: "site_b", Name: "other"}))
	sites, err := w.Store.List(ctx)
	require.NoError(t, err)
	assert.Len(t, sites, 2)
}

func TestDomains(t *testing.T) {
	w := New()
	ctx := t.Context()
	for _, host := range []string{"a.example.org", "b.example.org"} {
		require.NoError(t, w.Store.AddDomain(ctx, &site.Domain{Hostname: host, SiteID: ShopID, Environment: Stage}))
	}
	assert.ErrorIs(t, w.Store.AddDomain(ctx, &site.Domain{Hostname: "a.example.org"}), site.ErrDomainTaken)
	require.NoError(t, w.Store.SetDomainRole(ctx, "b.example.org", true, site.DomainServe))
	require.NoError(t, w.Store.SetDomainPublic(ctx, "b.example.org", true))
	assert.ErrorIs(t, w.Store.SetDomainPublic(ctx, "c.example.org", true), site.ErrNoDomain)
	had, err := w.Store.SiteDomains(ctx, ShopID)
	require.NoError(t, err)
	require.NoError(t, w.Store.SwapDomains(ctx, ShopID, had, had[1:]))
	assert.ErrorIs(t, w.Store.SwapDomains(ctx, ShopID, had, nil), site.ErrDomainsChanged)
	require.NoError(t, w.Store.RemoveDomain(ctx, "b.example.org"))
}

func TestDoAndRefuses(t *testing.T) {
	w := New()
	w.Mux.HandleFunc("GET /api/v1/portal/sites/{site}/a", func(rw http.ResponseWriter, r *http.Request) {
		who, ok := Person(r)
		assert.True(t, ok)
		switch who.Email {
		case Joe.Email:
			Fail(rw, r, site.ErrNotFound)
		case Vi.Email:
			Fail(rw, r, site.ErrNotAllowed)
		default:
			Fail(rw, r, errors.New("down"))
		}
	})
	assert.Empty(t, w.Refuses(t.Context(), "GET /a"))
	w.Mux.HandleFunc("GET /api/v1/portal/sites/{site}/b", func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusOK) })
	assert.Contains(t, w.Refuses(t.Context(), "GET /b"), "GET /b answers joe@example.com OK")
	status, _ := w.Do(t.Context(), Jane, http.MethodGet, "/a", "{}")
	assert.Equal(t, http.StatusInternalServerError, status)
}
