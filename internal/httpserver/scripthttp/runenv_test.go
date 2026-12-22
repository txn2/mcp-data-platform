package scripthttp

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
)

type listedEnvs struct {
	envs []appenv.Script
	err  error
}

func (l listedEnvs) EnvironmentsOf(context.Context, string) ([]appenv.Script, error) {
	return l.envs, l.err
}

// One event's runs in dev and in the last read as one in each environment,
// the last named (#3255).
func TestNameLastEnvironment(t *testing.T) {
	devProd := listedEnvs{envs: []appenv.Script{{OK: true, Environment: "dev"}, {OK: true, Environment: "prod", Last: true}}}
	for name, tc := range map[string]struct {
		envs appenv.Lister
		want []string
	}{
		"in an application":         {envs: devProd, want: []string{"dev", "prod"}},
		"in no application":         {envs: listedEnvs{envs: []appenv.Script{}}, want: []string{"dev", ""}},
		"environments not read":     {envs: listedEnvs{err: errors.New("down")}, want: []string{"dev", ""}},
		"a deployment without them": {envs: nil, want: []string{"dev", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			runs := []portalRun{{ID: "r1", Environment: "dev"}, {ID: "r2"}}
			h := &Handler{deps: Deps{Environments: tc.envs}}
			h.nameLastEnvironment(context.Background(), "s1", runs)
			assert.Equal(t, tc.want, []string{runs[0].Environment, runs[1].Environment})
		})
	}
	h := &Handler{deps: Deps{Environments: listedEnvs{err: errors.New("never read")}}}
	runs := []portalRun{{Environment: "dev"}}
	h.nameLastEnvironment(context.Background(), "s1", runs)
	assert.Equal(t, "dev", runs[0].Environment, "every run naming its environment reads none")
}
