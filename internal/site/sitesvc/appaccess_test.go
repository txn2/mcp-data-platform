package sitesvc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// accessFixture is marketing's environments, each a part of application
// partner's environment of its name, which names a provider in dev and prod.
func accessFixture(t *testing.T) (*Service, *memStore, *fakeApprovals) {
	t.Helper()
	svc, store, _, approvals := fixture(t)
	store.routes = map[string]*site.Route{}
	for _, env := range []string{site.EnvDev, "stage", envProd} {
		store.routes["marketing/"+env] = &site.Route{PartOf: "partner", PartOfID: "app_1", PartOfEnvironment: env}
	}
	svc.IdentityOf = func(_ context.Context, appID, env string) (string, string, bool) {
		if appID == "app_1" && (env == site.EnvDev || env == envProd) {
			return "https://idp.example", "partner-" + env, true
		}
		return "", "", false
	}
	return svc, store, approvals
}

// #2878: opening an environment to its application's people.
func TestSetEnvironment_ApplicationAccess(t *testing.T) {
	svc, store, approvals := accessFixture(t)
	ctx := context.Background()

	res, err := svc.SetEnvironment(ctx, owner, "marketing", site.EnvDev, EnvironmentChange{Access: new(site.AccessApplication)})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, res.Status, "dev waits on no one")
	assert.Equal(t, site.AccessApplication, store.sites[siteID].Environment(site.EnvDev).Access)

	_, err = svc.SetEnvironment(ctx, owner, "marketing", "stage", EnvironmentChange{Access: new(site.AccessApplication)})
	assert.ErrorContains(t, err, "names no identity provider", "stage's application environment names none")

	res, err = svc.SetEnvironment(ctx, owner, "marketing", envProd, EnvironmentChange{Access: new(site.AccessApplication)})
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingApproval, res.Status, "prod requires approval")
	require.Len(t, approvals.envSubmitted, 1)
	in := approvals.envSubmitted[0]
	assert.Equal(t, approval.PurposeSiteApplication, in.Purpose)
	assert.Equal(t, "app_1", in.ApplicationID)
	assert.Equal(t, "https://idp.example as client partner-prod", in.Rendering)
	assert.Equal(t, "site_application:https://idp.example|partner-prod", in.Stamp)
	assert.Equal(t, site.AccessPlatform, accessOr(store.sites[siteID].Environment(envProd).Access), "prod keeps platform sign-in until it is decided")

	approvals.envApproved = true
	res, err = svc.SetEnvironment(ctx, owner, "marketing", envProd, EnvironmentChange{Access: new(site.AccessApplication)})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, res.Status)
	assert.Equal(t, site.AccessApplication, store.sites[siteID].Environment(envProd).Access)

	res, err = svc.SetEnvironment(ctx, owner, "marketing", envProd, EnvironmentChange{Access: new(site.AccessPlatform)})
	require.NoError(t, err)
	assert.Equal(t, StatusDone, res.Status, "going back to platform sign-in waits on no one")

	_, err = svc.SetEnvironment(ctx, owner, "marketing", envProd, EnvironmentChange{Access: new("everyone")})
	assert.ErrorContains(t, err, "platform or application")
}

func TestSetEnvironment_ApplicationAccessNeedsAnApplication(t *testing.T) {
	svc, store, _ := accessFixture(t)
	delete(store.routes, "marketing/stage")
	_, err := svc.SetEnvironment(context.Background(), owner, "marketing", "stage", EnvironmentChange{Access: new(site.AccessApplication)})
	assert.ErrorContains(t, err, "is not a part of an application")
	_, err = svc.SetEnvironment(context.Background(), owner, "marketing", "qa", EnvironmentChange{Access: new(site.AccessApplication)})
	assert.Error(t, err, "a new environment is created first")
}

func TestSetEnvironment_AnAgentOutsideDevWaits(t *testing.T) {
	svc, store, approvals := accessFixture(t)
	store.sites[siteID].Environment(envProd).RequiresApproval = false
	agent := owner
	agent.Agent = true
	res, err := svc.SetEnvironment(context.Background(), agent, "marketing", envProd, EnvironmentChange{Access: new(site.AccessApplication)})
	require.NoError(t, err)
	assert.Equal(t, StatusAwaitingApproval, res.Status)
	assert.True(t, approvals.actors[len(approvals.actors)-1].Agent)
	svc.Approvals = nil
	_, err = svc.SetEnvironment(context.Background(), agent, "marketing", envProd, EnvironmentChange{Access: new(site.AccessApplication)})
	assert.ErrorContains(t, err, "no approvals queue")
}

func accessOr(v string) string {
	if v == "" {
		return site.AccessPlatform
	}
	return v
}
