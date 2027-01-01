package apptool

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// envs is an in-memory application.EnvironmentStore over a store's apps.
type envs struct {
	s    *store
	vars []application.Variable
}

func (e *envs) app(id string) *application.Application {
	for _, a := range e.s.apps {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (e *envs) AddEnvironment(_ context.Context, id string, env application.Environment, after string) error {
	a := e.app(id)
	i := -1
	if after != "" {
		_, i, _ = a.EnvironmentNamed(after)
	}
	a.Environments = slices.Insert(a.Environments, i+1, env)
	return nil
}

func (e *envs) RemoveEnvironment(_ context.Context, id, name string) error {
	a := e.app(id)
	a.Environments = slices.DeleteFunc(a.Environments, func(x application.Environment) bool { return x.Name == name })
	return nil
}

func (e *envs) SetEnvironmentRelease(_ context.Context, id string, m application.Move) error {
	env, _, _ := e.app(id).EnvironmentNamed(m.Environment)
	if m.Spend != nil { // in the transaction of the move
		if err := m.Spend(context.Background(), nil); err != nil {
			return err
		}
	}
	env.Release = m.Number
	return nil
}

func (*envs) LastRollback(context.Context, string, string) (int, error) { return 0, nil }

func (e *envs) SetEnvironmentSchema(_ context.Context, id, name string, held application.HeldSchema, _ string) error {
	env, _, _ := e.app(id).EnvironmentNamed(name)
	env.Schema = held.Schema
	return nil
}

func (e *envs) SetEnvironmentRules(_ context.Context, id, name string, r application.EnvironmentRules, _ string) error {
	env, _, _ := e.app(id).EnvironmentNamed(name)
	if r.WhoMayRelease != nil {
		env.WhoMayRelease = *r.WhoMayRelease
	}
	if r.ReleasedOnly != nil {
		env.ReleasedOnly = *r.ReleasedOnly
	}
	return nil
}

func (e *envs) Variables(context.Context, string) ([]application.Variable, error) { return e.vars, nil }

func (e *envs) SaveVariable(_ context.Context, _ string, c application.VariableChange) error {
	e.vars = slices.DeleteFunc(e.vars, func(v application.Variable) bool {
		_, set := c.Set[v.Environment]
		return v.Name == c.Name && (set || slices.Contains(c.Remove, v.Environment))
	})
	for env, value := range c.Set {
		e.vars = append(e.vars, application.Variable{Environment: env, Name: c.Name, Value: value, UpdatedBy: c.By})
	}
	return nil
}

// Environments and variables through manage_application (#2696): an agent
// promotes, but not into an environment that requires approval.
func TestTool_EnvironmentsAndVariables(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}, releases: []application.Release{{Number: 1}}}
	ev := &envs{s: st}
	tool := &Tool{Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: ev}}
	owner := session(t, tool, pcFor("jane@example.com", false))
	adm := session(t, tool, pcFor("admin@example.com", true))

	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop"})
	require.False(t, isErr, text)
	st.apps["shop"].Environments = []application.Environment{{Name: "prod"}}
	text, isErr = call(t, adm, map[string]any{"command": "add_environment", "application": "shop", "environment": "dev"})
	require.False(t, isErr, text)
	st.apps["shop"].Environments[0].Release = 1

	text, isErr = call(t, adm, map[string]any{"command": "add_environment", "application": "shop", "environment": "stage", "after": "dev", "who_may_release": "people"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"stage"`)
	text, isErr = call(t, adm, map[string]any{"command": "promote", "application": "shop", "environment": "dev"})
	require.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED")
	back := map[string]any{"command": "rollback", "application": "shop", "environment": "stage"}
	text, isErr = call(t, adm, back)
	require.True(t, isErr)
	assert.Contains(t, text, "stage has no earlier release to roll back to", "no person is asked about a rollback that cannot be made")
	stage := &st.apps["shop"].Environments[1]
	require.Equal(t, "stage", stage.Name)
	stage.Release, st.releases = 2, []application.Release{{Number: 1}, {Number: 2}}
	text, isErr = call(t, adm, back)
	require.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED")
	assert.Equal(t, 2, stage.Release)
	stage.Release, st.releases = 0, st.releases[:1]

	text, isErr = call(t, adm, map[string]any{"command": "set_environment", "application": "shop", "environment": "stage"})
	require.True(t, isErr)
	assert.Contains(t, text, "who_may_release")
	text, isErr = call(t, adm, map[string]any{"command": "set_environment", "application": "shop", "environment": "stage", "who_may_release": "anyone"})
	require.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED")
	st.apps["shop"].Environments[1].WhoMayRelease = releasepolicy.Anyone // a person, in the portal
	text, isErr = call(t, adm, map[string]any{"command": "promote", "application": "shop", "environment": "dev", "release": 3})
	require.True(t, isErr)
	assert.Contains(t, text, "dev has release 1 now, and you looked at release 3.")
	text, isErr = call(t, adm, map[string]any{"command": "promote", "application": "shop", "environment": "dev"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"to":"stage"`)
	text, isErr = call(t, adm, map[string]any{"command": "promote", "application": "shop", "environment": "prod"})
	require.True(t, isErr)
	assert.Contains(t, text, "last environment")
	text, isErr = call(t, adm, map[string]any{"command": "remove_environment", "application": "shop", "environment": "stage"})
	require.False(t, isErr, text)

	text, isErr = call(t, owner, map[string]any{"command": "set_variable", "application": "shop", "variable": "API_BASE", "value": "https://x.example.com", "environment": "prod"})
	require.False(t, isErr, text)
	text, isErr = call(t, owner, map[string]any{"command": "variables", "application": "shop"})
	require.False(t, isErr, text)
	assert.Contains(t, text, "https://x.example.com")
	text, isErr = call(t, owner, map[string]any{"command": "delete_variable", "application": "shop", "variable": "API_BASE", "environment": "prod"})
	require.False(t, isErr, text)
	assert.Empty(t, ev.vars)
	text, isErr = call(t, adm, map[string]any{"command": "promote", "application": "nope", "environment": "dev"})
	require.True(t, isErr)
	assert.Contains(t, text, "no such application")
	_, isErr = call(t, owner, map[string]any{"command": "variables", "application": "nope"})
	require.True(t, isErr)
	_, isErr = call(t, owner, map[string]any{"command": "set_variable", "application": "shop", "variable": "bad", "value": "v"})
	require.True(t, isErr)
	_, isErr = call(t, owner, map[string]any{"command": "delete_variable", "application": "nope", "variable": "A"})
	require.True(t, isErr)
}

// prepare through manage_application (#2709): a deployment that cannot
// prepare says so, and an application holding no schema is ready.
func TestTool_Prepare(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	tool := &Tool{Service: &appsvc.Service{Store: st, Scripts: scripts{}, Environments: &envs{s: st}}}
	owner := session(t, tool, pcFor("jane@example.com", false))
	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop"})
	require.False(t, isErr, text)
	text, isErr = call(t, owner, map[string]any{"command": "prepare", "application": "shop"})
	require.True(t, isErr)
	assert.Contains(t, text, "cannot prepare applications")

	tool.Service.Preparer = &appprepare.Preparer{}
	text, isErr = call(t, owner, map[string]any{"command": "prepare", "application": "shop"})
	require.False(t, isErr, text)
	assert.Contains(t, text, `"ready":true`)
	text, isErr = call(t, owner, map[string]any{"command": "prepare", "application": "shop", "save": true})
	require.True(t, isErr)
	assert.Contains(t, text, "administrators")
}
