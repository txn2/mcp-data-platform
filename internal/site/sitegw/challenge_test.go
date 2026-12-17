package sitegw

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
)

// A site environment's own address answers /botcheck/challenge in the
// application environment its /endpoints/ calls run in (#3031): the private
// dev address in dev, the public prod one in prod.
func TestSiteChallenge_ResolvesWhereTheSitesEndpointsRun(t *testing.T) {
	sr := newSiteRoutes(t)
	rec := sr.open(pathChallenge+"?endpoint=my-form", sr.cookieFor(viewerOf(ownerMail)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = sr.send(http.MethodGet, publicEnvHost, pathChallenge+"?endpoint=my-form")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	devEnv := sr.store.own["marketing"].Environment
	assert.Equal(t, []ephttp.PageRoute{
		{Application: "app_" + appShop, Environment: devEnv},
		{Application: "app_" + appShop, Environment: "prod"},
	}, sr.server.challenges)
	assert.Empty(t, sr.server.routes, "a challenge runs no endpoint")
}

// A private environment's challenge needs the visitor its pages need.
func TestSiteChallenge_APrivateEnvironmentSignsInFirst(t *testing.T) {
	sr := newSiteRoutes(t)
	rec := sr.open(pathChallenge + "?endpoint=my-form")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Empty(t, sr.server.challenges)
}

// An application with no environment of the site environment's name has no
// challenge there, saying so as its endpoints do.
func TestSiteChallenge_NoEnvironmentOfItsName(t *testing.T) {
	sr := newSiteRoutes(t)
	own := sr.store.own["marketing"]
	own.PartOfEnvironment = ""
	rec := sr.open(pathChallenge+"?endpoint=my-form", sr.cookieFor(viewerOf(ownerMail)))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), "has no environment named "+own.Environment)
	assert.Empty(t, sr.server.challenges)

	sr.store.own["marketing--prod"].PartOf = "gone"
	assert.Equal(t, http.StatusNotFound, sr.send(http.MethodGet, publicEnvHost, pathChallenge+"?endpoint=my-form").Code,
		"an application that is not here")
}

// The solver is served on the site's own address, so a page loads it from
// its own origin.
func TestSiteSolver(t *testing.T) {
	sr := newSiteRoutes(t)
	rec := sr.send(http.MethodGet, publicEnvHost, pathSolver)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "PlatformBotCheck")

	sr.store.own["marketing--prod"].PartOf = ""
	assert.NotContains(t, sr.send(http.MethodGet, publicEnvHost, pathSolver).Body.String(), "PlatformBotCheck",
		"a site that is part of no application serves its own files there")
}

// An application's page origin answers the bot check's two routes as a site
// environment's address does (#3125): the solver, and a challenge for this
// application's endpoints, resolved where the origin's /endpoints/ calls run.
// Neither is run as the application's root endpoint.
func TestPageOriginBotCheck(t *testing.T) {
	ph := newPageHarness()
	rec := ph.get(hostShop, pathSolver)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "PlatformBotCheck")
	assert.Equal(t, "text/javascript; charset=utf-8", rec.Header().Get("Content-Type"))

	ph.get(hostShop, pathChallenge+"?endpoint=enquiry")
	assert.Equal(t, []ephttp.PageRoute{{Application: "app_" + appShop}}, ph.server.challenges,
		"the challenge is bound to this origin's application, which refuses another's endpoint")
	assert.Empty(t, ph.server.routes, "neither route runs an endpoint")

	assert.Equal(t, http.StatusNotFound, ph.get("nope.pages.example.com", pathSolver).Code, "no application, no bot check")
}
