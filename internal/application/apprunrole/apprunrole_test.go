package apprunrole

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// holdingStore answers Holding and RunRoleOf; the rest of application.Store
// is never called here.
type holdingStore struct {
	application.Store
	apps  map[[2]string]string
	roles map[string]application.RunRole
	err   error
}

func (s holdingStore) Holding(_ context.Context, connection, schema string) (*application.Application, error) {
	if s.err != nil {
		return nil, s.err
	}
	if name, ok := s.apps[[2]string{connection, schema}]; ok {
		return &application.Application{Name: name, OwnerEmail: "owner@example.com"}, nil
	}
	return nil, application.ErrNotFound
}

func (s holdingStore) RunRoleOf(_ context.Context, id string) (*application.RunRole, error) {
	if s.err != nil {
		return nil, s.err
	}
	if r, ok := s.roles[id]; ok {
		return &r, nil
	}
	return nil, application.ErrNoRunRole
}

// RunRoleIn is the run role of id's environment env, keyed "<id>/<env>";
// "" is the application's own.
func (s holdingStore) RunRoleIn(ctx context.Context, id, env string) (*application.RunRole, error) {
	if env == "" {
		return s.RunRoleOf(ctx, id)
	}
	return s.RunRoleOf(ctx, id+"/"+env)
}

// TestRunRoles is what the toolkit asks (#2539): which application holds a
// schema, and an application's run role with its password opened only for
// the binding it was sealed under.
func TestRunRoles(t *testing.T) {
	key := make([]byte, fieldcrypt.KeyLength)
	enc, err := fieldcrypt.NewFieldEncryptor(key)
	require.NoError(t, err)
	sealer := fieldcrypt.NewRestFieldEncryptor(enc)
	sealed, err := sealer.SealBound(appsvc.RunRoleBinding("app_1", "orders", "shop", "shop_run"), "s3cret")
	require.NoError(t, err)
	store := holdingStore{
		apps: map[[2]string]string{{"orders", "shop"}: "shop"},
		roles: map[string]application.RunRole{
			"app_1": {ApplicationID: "app_1", Connection: "orders", Schema: "shop", Role: "shop_run", SealedPassword: sealed},
			// A value sealed for app_1, copied onto app_2's row, does not open.
			"app_2": {ApplicationID: "app_2", Connection: "orders", Schema: "shop", Role: "shop_run", SealedPassword: sealed},
		},
	}
	h := New(store, sealer)
	ctx := context.Background()

	name, err := h.Holder(ctx, "orders", "shop")
	require.NoError(t, err)
	assert.Equal(t, "shop", name)
	name, err = h.Holder(ctx, "orders", "none")
	require.NoError(t, err)
	assert.Empty(t, name)

	role, password, err := h.RunRole(ctx, "orders", "app_1", "")
	require.NoError(t, err)
	assert.Equal(t, "shop_run", role)
	assert.Equal(t, "s3cret", password)
	role, _, err = h.RunRole(ctx, "ledger", "app_1", "")
	require.NoError(t, err)
	assert.Empty(t, role, "a run role is only for the connection holding the schema")
	role, _, err = h.RunRole(ctx, "orders", "app_9", "")
	require.NoError(t, err)
	assert.Empty(t, role)
	_, _, err = h.RunRole(ctx, "orders", "app_2", "")
	require.ErrorContains(t, err, "opening the run role's password", "a sealed value opens only for its own binding")
	assert.NotContains(t, err.Error(), "s3cret")

	// An environment with a schema of its own logs in as that schema's run
	// role (#2709), opened only for its own binding.
	devSealed, err := sealer.SealBound(appsvc.RunRoleBinding("app_1", "orders", "shop_dev", "shop_dev_run"), "dev-pw")
	require.NoError(t, err)
	store.roles["app_1/dev"] = application.RunRole{ApplicationID: "app_1", Connection: "orders", Schema: "shop_dev", Role: "shop_dev_run", SealedPassword: devSealed}
	role, password, err = h.RunRole(ctx, "orders", "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, "shop_dev_run", role)
	assert.Equal(t, "dev-pw", password)
	role, _, err = h.RunRole(ctx, "orders", "app_1", "staging")
	require.NoError(t, err)
	assert.Empty(t, role, "an environment with no run role logs in as none, never another environment's")

	failing := New(holdingStore{err: errors.New("down")}, sealer)
	_, err = failing.Holder(ctx, "orders", "shop")
	require.Error(t, err)
	_, _, err = failing.RunRole(ctx, "orders", "app_1", "")
	require.Error(t, err)

	assert.Nil(t, New(nil, sealer).Holder)
	assert.Nil(t, Over(nil, sealer).RunRole)
}

// TestSessionApplications answers a session's run-as application and a
// schema's holder from the store (#2539).
func TestSessionApplications(t *testing.T) {
	assert.Nil(t, SessionApplications(nil).RunAs)
	assert.Nil(t, ReachVia(nil, nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	apps := SessionApplications(db)
	cols := []string{
		"id", "name", "description", "owner_email", "connection", "schema_name", "current_release",
		"created_by", "created_at", "updated_at", "schema_adopted_version", "schema_added_by", "schema_added_at", "contract_version", "secret_connections",
	}
	app := func() *sqlmock.Rows {
		return sqlmock.NewRows(cols).AddRow("app_1", "shop", "", "j@x", "orders", "shop", 0, "j@x", time.Now(), time.Now(), 0, "j@x", time.Now(), 0, "{}")
	}
	noParts := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"kind", "part_id", "added_by", "added_at", "release_mode"})
	}
	ctx := context.Background()

	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}).AddRow("app_1"))
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(app())
	mock.ExpectQuery("FROM application_parts").WillReturnRows(noParts())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}))
	ranAs, err := apps.RunAs(ctx, "s1", "orders")
	require.NoError(t, err)
	assert.Equal(t, "app_1", ranAs)
	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}).AddRow("app_1"))
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(app())
	mock.ExpectQuery("FROM application_parts").WillReturnRows(noParts())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}))
	ranAs, err = apps.RunAs(ctx, "s1", "ledger")
	require.NoError(t, err)
	assert.Empty(t, ranAs, "a run role is only for the connection holding the schema")
	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}))
	ranAs, err = apps.RunAs(ctx, "s2", "orders")
	require.NoError(t, err)
	assert.Empty(t, ranAs, "a script in no application")
	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnError(errors.New("connection refused"))
	_, err = apps.RunAs(ctx, "s1", "orders")
	require.Error(t, err, "a lookup that failed is not a script in no application")

	role := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"connection", "schema_name", "role_name", "password_sealed"})
	}
	mock.ExpectQuery("FROM application_run_roles").WithArgs("app_1", "dev").WillReturnRows(role().AddRow("orders", "shop_dev", "shop_dev_run", "sealed"))
	schema, err := apps.Schema(ctx, "app_1", "dev", "orders")
	require.NoError(t, err)
	assert.Equal(t, "shop_dev", schema, "the environment's schema (#3164)")
	mock.ExpectQuery("FROM application_run_roles").WillReturnRows(role().AddRow("orders", "shop_dev", "shop_dev_run", "sealed"))
	schema, err = apps.Schema(ctx, "app_1", "dev", "ledger")
	require.NoError(t, err)
	assert.Empty(t, schema, "another connection holds none of it")
	mock.ExpectQuery("FROM application_run_roles").WillReturnRows(role())
	schema, err = apps.Schema(ctx, "app_1", "qa", "orders")
	require.NoError(t, err)
	assert.Empty(t, schema)
	mock.ExpectQuery("FROM application_run_roles").WillReturnError(errors.New("connection refused"))
	_, err = apps.Schema(ctx, "app_1", "dev", "orders")
	require.Error(t, err)

	mock.ExpectQuery("WHERE connection = ").WillReturnRows(app())
	mock.ExpectQuery("FROM application_parts").WillReturnRows(noParts())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}))
	id, name := apps.Holder(ctx, "orders", "shop")
	assert.Equal(t, [2]string{"app_1", "shop"}, [2]string{id, name})
	mock.ExpectQuery("WHERE connection = ").WillReturnRows(sqlmock.NewRows(cols))
	id, _ = apps.Holder(ctx, "orders", "none")
	assert.Empty(t, id)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestReach lists the appdb connections an actor reaches: none from an
// empty registry.
func TestReach(t *testing.T) {
	reach := Reach(registry.NewRegistry(), nil, nil)
	require.NotNil(t, reach)
	got, err := reach(context.Background(), application.Actor{Email: "j@x", Roles: []string{"analyst"}})
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = reach(context.Background(), application.Actor{Email: "a@x", Admin: true})
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestReadsIsWhoeverMayEditTheHolder is #3180: a schema's migrations are read
// by its application's owner and an administrator.
func TestReadsIsWhoeverMayEditTheHolder(t *testing.T) {
	enc, err := fieldcrypt.NewFieldEncryptor(make([]byte, fieldcrypt.KeyLength))
	require.NoError(t, err)
	h := New(holdingStore{apps: map[[2]string]string{{"orders", "shop"}: "shop"}}, fieldcrypt.NewRestFieldEncryptor(enc))
	as := func(email string, admin bool) context.Context {
		return mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "u", Email: email, IsAdmin: admin})
	}
	assert.True(t, h.Reads(as("owner@example.com", false), "orders", "shop"))
	assert.True(t, h.Reads(as("admin@example.com", true), "orders", "shop"))
	assert.False(t, h.Reads(as("other@example.com", false), "orders", "shop"))
	assert.False(t, h.Reads(as("owner@example.com", false), "orders", "none"), "a schema no application holds")
	assert.False(t, h.Reads(context.Background(), "orders", "shop"), "a call that carries no caller")
}

// staged is a store whose one application runs dev in a schema of its own.
type staged struct {
	application.Store
	err error
}

func (s staged) Holding(_ context.Context, _, schema string) (*application.Application, error) {
	if s.err != nil {
		return nil, s.err
	}
	if schema != "shop" && schema != "shop_dev" {
		return nil, application.ErrNotFound
	}
	return &application.Application{ID: "app_1", Schema: "shop", Environments: []application.Environment{{Name: "dev", Schema: "shop_dev"}, {Name: "prod"}}}, nil
}

// The schemas a migration applies to are the application's and its
// environments', the application's first (#3584).
func TestSchemas(t *testing.T) {
	ctx := context.Background()
	for _, of := range []string{"shop", "shop_dev"} {
		got, err := hooks{store: staged{}}.schemas(ctx, "orders", of)
		require.NoError(t, err)
		assert.Equal(t, []string{"shop", "shop_dev"}, got, of)
	}
	got, err := hooks{store: staged{}}.schemas(ctx, "orders", "nobodys")
	require.NoError(t, err)
	assert.Empty(t, got)
	_, err = hooks{store: staged{err: errors.New("down")}}.schemas(ctx, "orders", "shop")
	require.ErrorContains(t, err, "down")
}
