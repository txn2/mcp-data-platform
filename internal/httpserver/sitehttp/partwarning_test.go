package sitehttp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// The site's page reads a warning beside an environment of an application's
// part site that the application lacks, and only there (#3023).
func TestPortalSiteMarksAnEnvironmentTheApplicationLacks(t *testing.T) {
	f := newFixture(t)
	cms := &application.Application{ID: "app_cms", Name: "my-cms", Environments: []application.Environment{{Name: site.EnvDev}, {Name: envProd}}}
	f.rt.Service.Apps = fakeApps{"my-cms": cms}
	warned := func() map[string]string {
		rec := f.do(t, http.MethodGet, "/api/v1/portal/sites/"+siteName, userOwner, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		v := decodeBody[SiteView](t, rec)
		out := map[string]string{}
		for _, e := range v.Environments {
			if e.Warning != "" {
				out[e.Name] = e.Warning
			}
		}
		return out
	}
	assert.Empty(t, warned(), "a site that is no application's part shows none")

	f.store.sites[siteID].Environment(site.EnvDev).Application = &site.EnvironmentApplication{ID: cms.ID, Name: cms.Name}
	got := warned()
	require.Len(t, got, 1)
	assert.Contains(t, got["stage"], "application my-cms has no environment named stage")

	rec := f.do(t, http.MethodPut, "/api/v1/portal/sites/"+siteName+"/environments/stage", userOwner, map[string]any{"internal_view": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "has no environment named stage", "a change to the environment answers with the warning too")

	cms.Environments = append(cms.Environments, application.Environment{Name: "stage"})
	assert.Empty(t, warned(), "adding stage to the application clears it")
}
