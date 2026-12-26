package appsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appprepare"
)

// stagingProd is an application, shop, created with staging and prod and no
// schema; its schema part is added by the test (#3151).
func stagingProd(t *testing.T) schemaEnv {
	t.Helper()
	svc, store, _, _, schema := fixture()
	store.vars = map[string][]application.Variable{}
	svc.Environments = store
	roles := &fakeRoles{}
	svc.Roles = roles
	_, err := svc.Create(context.Background(), jane, application.Application{
		Name: "shop", Environments: []application.Environment{{Name: "staging"}, {Name: "prod"}},
	})
	require.NoError(t, err)
	schema.applied, schema.pending = []int{1, 2}, []int{}
	return schemaEnv{svc: svc, store: store, schema: schema, roles: roles}
}

// A schema part added to an application with staging and prod gives staging
// a schema of its own at once; prod keeps the application's, with any rows,
// and no environment shows a shared schema (#3151).
func TestAddSchema_GivesEveryEnvironmentButTheLastItsOwn(t *testing.T) {
	ctx := context.Background()
	fx := stagingProd(t)
	a, err := fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.NoError(t, err)
	require.Equal(t, "orders_staging", a.Environments[0].Schema)
	assert.Equal(t, "orders", application.EnvironmentSchema(a, &a.Environments[1]))
	assert.Equal(t, []string{"orders>orders_staging"}, fx.roles.cloned)
	assert.Contains(t, fx.schema.calls, "baseline orders_staging 2")
	rr, err := fx.store.RunRoleIn(ctx, a.ID, "staging")
	require.NoError(t, err)
	assert.Equal(t, "orders_staging_run", rr.Role)
	for _, es := range fx.svc.SchemaOf(ctx, a, nil).Environments {
		assert.Empty(t, es.Shared, "%s shares no schema", es.Environment)
	}

	// A release applies migrations to staging's schema alone.
	fx.schema.pending = []int{3}
	_, err = fx.svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	assert.Contains(t, fx.schema.calls, "apply orders_staging -1")
	assert.NotContains(t, fx.schema.calls, "apply orders -1", "prod's schema is untouched until prod is released")
}

// An application created with environments and a schema at once is the
// same: each environment but the last has its own.
func TestCreateWithSchema_GivesEnvironmentsTheirOwn(t *testing.T) {
	svc, store, _, _, _ := fixture()
	svc.Environments = store
	a, err := svc.Create(context.Background(), jane, application.Application{
		Name: "shop", Connection: "orders", Schema: "orders",
		Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "orders_dev", a.Environments[0].Schema)
}

// The schema part is refused, and nothing is held, when an environment could
// not be given a schema of its own.
func TestAddSchema_RefusedWhenAnEnvironmentCannotHaveItsOwn(t *testing.T) {
	ctx := context.Background()
	fx := stagingProd(t)
	other := &application.Application{ID: "app_billing", Name: "billing", Connection: "orders", Schema: "orders_staging"}
	fx.store.apps[other.ID] = other
	_, err := fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.ErrorIs(t, err, application.ErrSchemaHeld)
	require.ErrorContains(t, err, "environment staging would get schema orders_staging of its own")
	a, err := fx.svc.Find(ctx, "shop")
	require.NoError(t, err)
	assert.Empty(t, a.Schema, "the schema is not held")
	assert.Empty(t, fx.roles.created, "no run role was made")
}

// A failure building an environment's schema after the part is held says the
// environment still shares it, and how to move it.
func TestAddSchema_BuildFailureSaysWhoShares(t *testing.T) {
	ctx := context.Background()
	fx := stagingProd(t)
	fx.roles.failClone = errors.New("view open_orders")
	_, err := fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.ErrorContains(t, err, "the schema was added, and environment staging still runs in it (move it with set_environment own_schema)")

	fx = stagingProd(t)
	fx.store.failEnvSchema = errors.New("db down")
	_, err = fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.ErrorContains(t, err, "schema orders_staging was built and is left for an administrator to drop")
	assert.Contains(t, fx.roles.dropped, "orders/orders_staging")
}

// sharedFixture is shop holding orders with staging and prod both running in
// it, as an application left sharing before #3151.
func sharedFixture(t *testing.T) schemaEnv {
	t.Helper()
	fx := schemaEnvFixture(t)
	a := fx.store.apps["app_shop"]
	a.Environments = append([]application.Environment{{Name: "staging"}}, a.Environments...)
	return fx
}

func moveOwn(t *testing.T, svc *Service, actor application.Actor, env string) (*application.Application, error) {
	t.Helper()
	return svc.SetEnvironmentRules(context.Background(), actor, "shop", env, application.EnvironmentRules{OwnSchema: new(true)})
}

// set_environment own_schema moves an environment sharing its schema onto
// one of its own; prod keeps the schema and its rows (#3151).
func TestOwnSchema_MovesASharingEnvironment(t *testing.T) {
	fx := sharedFixture(t)
	before := fx.svc.SchemaOf(context.Background(), fx.store.apps["app_shop"], nil)
	assert.Equal(t, "prod", before.Environments[0].Shared)

	a, err := moveOwn(t, fx.svc, admin, "staging")
	require.NoError(t, err)
	assert.Equal(t, "orders_staging", a.Environments[0].Schema)
	assert.Equal(t, "orders", application.EnvironmentSchema(a, &a.Environments[1]), "prod stays where its rows are")
	assert.Equal(t, []string{"orders>orders_staging"}, fx.roles.cloned, "built from the shared schema, no rows")
	assert.Contains(t, fx.schema.calls, "baseline orders_staging 2", "recorded at the shared schema's version")
	for _, es := range fx.svc.SchemaOf(context.Background(), a, nil).Environments {
		assert.Empty(t, es.Shared)
	}

	// Moved, rules in the same call apply too.
	fx = sharedFixture(t)
	people := "people"
	a, err = fx.svc.SetEnvironmentRules(context.Background(), admin, "shop", "staging",
		application.EnvironmentRules{OwnSchema: new(true), WhoMayRelease: &people})
	require.NoError(t, err)
	assert.Equal(t, "orders_staging", a.Environments[0].Schema)
	assert.Equal(t, "people", a.Environments[0].WhoMayRelease)
}

func TestOwnSchema_Refusals(t *testing.T) {
	fx := sharedFixture(t)
	_, err := moveOwn(t, fx.svc, jane, "staging")
	require.ErrorIs(t, err, application.ErrNotAllowed)
	_, err = moveOwn(t, fx.svc, admin, "prod")
	require.ErrorContains(t, err, "prod is application \"shop\"'s last environment and keeps schema orders with its rows; move staging onto a schema of its own instead")
	_, err = fx.svc.SetEnvironmentRules(context.Background(), admin, "shop", "staging", application.EnvironmentRules{OwnSchema: new(false)})
	require.ErrorContains(t, err, "never back onto a shared one")
	_, err = moveOwn(t, fx.svc, admin, "qa")
	require.ErrorContains(t, err, "has no environment \"qa\"")

	fx.svc.RunningJob = func(_ context.Context, _, env string) (string, error) {
		assert.Equal(t, "staging", env)
		return "nightly-sync, started 2026-12-17 02:00 UTC", nil
	}
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "staging was not moved: a job of staging is running (nightly-sync, started 2026-12-17 02:00 UTC)")
	fx.svc.RunningJob = func(context.Context, string, string) (string, error) { return "", errors.New("down") }
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "reading the runs of environment staging")
	fx.svc.RunningJob = func(context.Context, string, string) (string, error) { return "", nil }

	fx.svc.Preparer = &countingPreparer{counts: appprepare.Counts{Scripts: 1}}
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "is not ready for an environment of its own")
	fx.svc.Preparer = nil

	fx.roles.failClone = errors.New("view open_orders")
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "environment staging was not moved: building schema orders_staging from orders: view open_orders")
	fx.roles.failClone = nil

	fx.store.failEnvSchema = errors.New("db down")
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "environment staging was not moved; schema orders_staging was built and is left for an administrator to drop")
	fx.store.failEnvSchema = nil

	a, err := moveOwn(t, fx.svc, admin, "staging")
	require.NoError(t, err)
	require.Equal(t, "orders_staging", a.Environments[0].Schema)
	_, err = moveOwn(t, fx.svc, admin, "staging")
	require.ErrorContains(t, err, "staging runs in schema orders_staging of its own already")

	plain, _ := envFixture(t)
	_, err = plain.SetEnvironmentRules(context.Background(), admin, "shop", "dev", application.EnvironmentRules{OwnSchema: new(true)})
	require.ErrorContains(t, err, "holds no schema, so environment dev has none to move off")
}

// A move asked with a rule an agent may not loosen is refused whole: the
// environment stays where it is.
func TestOwnSchema_RefusedWholeWithALooseningRule(t *testing.T) {
	fx := sharedFixture(t)
	fx.store.apps["app_shop"].Environments[0].WhoMayRelease = "people"
	agent := admin
	agent.Agent = true
	anyone := "anyone"
	_, err := fx.svc.SetEnvironmentRules(context.Background(), agent, "shop", "staging",
		application.EnvironmentRules{OwnSchema: new(true), WhoMayRelease: &anyone})
	require.Error(t, err)
	assert.Empty(t, fx.roles.cloned, "nothing was built")
	assert.Empty(t, fx.store.apps["app_shop"].Environments[0].Schema)
}
