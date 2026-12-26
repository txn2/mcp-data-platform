package sitehttp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// TestPortal_ReleaseRoutesNameOnlyWhatTheCallerMayKnow: someone who does not
// manage a site sees, on its releases, history and jobs, the environments they
// can open and nothing of the private ones, what keeps a release only by those
// environments, and no release's or job's source; a manager sees all of it.
func TestPortal_ReleaseRoutesNameOnlyWhatTheCallerMayKnow(t *testing.T) {
	f := newFixture(t)
	f.release(1, site.EnvDev)
	f.store.releases[siteID][0].Source = "s3://lake/site/ on connection lake"
	f.store.jobs["sjob_dev"] = &site.Job{ID: "sjob_dev", SiteID: siteID, Environment: site.EnvDev, Source: "s3://lake/site/", Status: site.JobRunning, UpdatedAt: time.Now()}

	f.store.releases[siteID][0].Redirects = []site.Redirect{{From: "/plans", To: "/", Status: 301}}
	f.store.grants[siteID][userViewer.Email] = site.Grant{Email: userViewer.Email, Level: site.LevelView, Environments: []string{"stage"}}

	for _, path := range []string{"/releases", "/releases/1", "/deployments", "/jobs", "/jobs/sjob_dev", "/traffic"} {
		rec := f.statusIs(t, http.StatusNotFound, route{http.MethodGet, siteBase + path, nil}, userStranger)
		missing := f.statusIs(t, http.StatusNotFound, route{http.MethodGet, base + "/nope" + path, nil}, userStranger)
		assert.Equal(t, missing.Body.String(), rec.Body.String(), "%s: to a stranger there is no such site", path)
	}

	rels := decodeBody[ReleaseList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/releases", nil}, userViewer))
	require.Len(t, rels.Releases, 1)
	assert.Equal(t, []string{}, rels.Releases[0].ServedIn, "an environment they cannot open is not named")
	assert.Empty(t, rels.Releases[0].Source)
	assert.Equal(t, []site.Redirect{}, rels.Releases[0].Redirects)
	one := decodeBody[ReleaseDetail](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/releases/1", nil}, userViewer))
	assert.Empty(t, one.ServedIn)
	assert.Empty(t, one.Source)
	assert.Equal(t, []site.File{}, one.Files, "the names of a release's files are for the people who manage the site")
	deps := decodeBody[DeploymentList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/deployments", nil}, userViewer))
	assert.Equal(t, []site.Deployment{}, deps.Deployments)
	jobs := decodeBody[JobList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/jobs", nil}, userViewer))
	assert.Equal(t, []site.Job{}, jobs.Jobs)
	f.statusIs(t, http.StatusNotFound, route{http.MethodGet, siteBase + "/jobs/sjob_dev", nil}, userViewer)

	assert.NotEmpty(t, decodeBody[ReleaseDetail](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/releases/1", nil}, userManager)).Files)
	rels = decodeBody[ReleaseList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/releases", nil}, userManager))
	assert.Equal(t, []string{site.EnvDev}, rels.Releases[0].ServedIn)
	assert.Contains(t, rels.Releases[0].Source, "lake")
	deps = decodeBody[DeploymentList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/deployments", nil}, userManager))
	assert.Len(t, deps.Deployments, 1)
	job := decodeBody[site.Job](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/jobs/sjob_dev", nil}, userManager))
	assert.Equal(t, "s3://lake/site/", job.Source)

	// An environment with a public domain is anyone's to know of.
	f.store.domains["dev.example.org"] = &site.Domain{Hostname: "dev.example.org", SiteID: siteID, Environment: site.EnvDev, Public: true}
	rels = decodeBody[ReleaseList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/releases", nil}, userStranger))
	assert.Equal(t, []string{site.EnvDev}, rels.Releases[0].ServedIn)
	jobs = decodeBody[JobList](t, f.statusIs(t, http.StatusOK, route{http.MethodGet, siteBase + "/jobs", nil}, userStranger))
	require.Len(t, jobs.Jobs, 1)
	assert.Empty(t, jobs.Jobs[0].Source)

	for _, path := range []string{"/releases", "/releases/1", "/compare?to=1", "/deployments", "/jobs", "/jobs/sjob_dev"} {
		f.statusIs(t, http.StatusUnauthorized, route{http.MethodGet, siteBase + path, nil}, nil)
	}
}

// TestEnvScope_KeptByReasons: what keeps a release is said to someone who does
// not manage the site only by the environments they can open.
func TestEnvScope_KeptByReasons(t *testing.T) {
	reasons := []string{site.EnvDev, "application shop", "approval", envProd}
	assert.Equal(t, reasons, envScope{manage: true}.names(reasons))
	assert.Equal(t, []string{envProd}, envScope{open: map[string]bool{envProd: true}}.names(reasons))
	assert.Equal(t, []string{}, envScope{}.names(reasons))
	view := envScope{open: map[string]bool{envProd: true}}.releaseView(&site.Site{}, site.Release{Number: 3, Pruned: true, Source: "x"}, reasons)
	assert.Equal(t, []string{}, view.KeptBy, "a removed release is kept by nothing")
	assert.Empty(t, view.Source)
}
