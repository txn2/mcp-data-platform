package sitetool

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// cmsApps holds my-cms with the environments a test gives it.
type cmsApps struct{ envs *[]string }

func (a cmsApps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if name != "my-cms" {
		return nil, application.ErrNotFound
	}
	out := &application.Application{Name: name}
	for _, e := range *a.envs {
		out.Environments = append(out.Environments, application.Environment{Name: e})
	}
	return out, nil
}

// envWarnings is each environment's warning in a get or set_environment result.
func envWarnings(t *testing.T, out map[string]any) map[string]string {
	t.Helper()
	st, ok := out[keySite].(map[string]any)
	require.True(t, ok, "%v", out)
	envs, ok := st["environments"].([]any)
	require.True(t, ok)
	got := map[string]string{}
	for _, raw := range envs {
		e, _ := raw.(map[string]any)
		if w, _ := e["warning"].(string); w != "" {
			name, _ := e["name"].(string)
			got[name] = w
		}
	}
	return got
}

// An environment added to an application's part site that the application
// lacks is warned on by set_environment and get, naming both, until the
// application has it; a site that is no part never is (#3023).
func TestSetEnvironmentAndGetWarnOnAnEnvironmentTheApplicationLacks(t *testing.T) {
	f := newFixture()
	envs := []string{site.EnvDev, site.EnvProd}
	f.tool.Service.Apps = cmsApps{envs: &envs}
	createSite(t, f)
	ctx := admin()

	out := call(t, f, ctx, Input{Command: CmdEnvironment, Site: siteName, Environment: "stage"})
	assert.Empty(t, envWarnings(t, out), "a site that is no application's part never shows the warning")

	for _, st := range f.store.sites {
		for i := range st.Environments {
			if st.Environments[i].Name == site.EnvDev {
				st.Environments[i].Application = &site.EnvironmentApplication{ID: "app_cms", Name: "my-cms"}
			}
		}
	}
	out = call(t, f, ctx, Input{Command: CmdEnvironment, Site: siteName, Environment: "stage", After: site.EnvDev})
	got := envWarnings(t, out)
	require.Contains(t, got, "stage")
	assert.Contains(t, got["stage"], "my-cms")
	assert.Len(t, got, 1)

	out = call(t, f, ctx, Input{Command: CmdGet, Site: siteName})
	assert.Contains(t, envWarnings(t, out)["stage"], "application my-cms has no environment named stage")

	envs = []string{site.EnvDev, site.EnvProd, "stage"}
	out = call(t, f, ctx, Input{Command: CmdGet, Site: siteName})
	assert.Empty(t, envWarnings(t, out), "adding stage to the application clears it")
}
