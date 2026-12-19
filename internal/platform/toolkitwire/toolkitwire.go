// Package toolkitwire hands the platform's own dependencies to the toolkits
// that take them, by what each toolkit implements rather than by its kind: the
// metrics recorder to every toolkit that records its own (S3, the api gateway,
// postgres), and the platform's database to the postgres toolkits, whose every
// connection checks it did not reach that database (#2400).
//
// It is a seam of pkg/platform, extracted when that package reached its size
// budget; the platform calls it with its registry's toolkits.
package toolkitwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apprunrole"
	"github.com/txn2/mcp-data-platform/internal/platform/connrecords"
	"github.com/txn2/mcp-data-platform/internal/platform/migrationstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrefs"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// metricsAware is implemented by toolkits that record their own metrics.
type metricsAware interface {
	SetMetrics(*observability.Metrics)
}

// Metrics pushes m into every toolkit that records its own metrics. Each
// toolkit's SetMetrics decides what it installs for a disabled recorder, and
// is idempotent against the same recorder.
func Metrics(toolkits []registry.Toolkit, m *observability.Metrics) {
	for _, tk := range toolkits {
		if ma, ok := tk.(metricsAware); ok {
			ma.SetMetrics(m)
		}
	}
}

// PostgresGuard installs, on every postgres toolkit, the check each new
// database connection passes: that it did not reach the platform's database
// (postgreskit.OwnDatabaseGuard), the store manage_schema keeps its
// migrations in (#2404), and the saved scripts a migration's rename is
// checked against (#2405), and what it asks about the applications holding
// its schemas (#2539), and the connection store a name another replica saved
// is answered from before its announcement arrives (#2662). The platform runs
// it before any tool is registered,
// so no statement runs on a connection the check has not seen and the toolkit
// lists manage_schema when it registers. A deployment with no database has
// nothing to protect and no store, and installs nothing.
func PostgresGuard(toolkits []registry.Toolkit, platformDB *sql.DB, sealer *fieldcrypt.RestFieldEncryptor,
	saved func(kind string, kindNotFound error) connrecords.Reader,
) {
	if platformDB == nil {
		return
	}
	guard := postgreskit.OwnDatabaseGuard(platformDB)
	store := migrationstore.New(platformDB)
	refs := scriptrefs.Lookup(platformDB)
	apps := apprunrole.Over(platformDB, sealer)
	for _, tk := range toolkits {
		if pg, ok := tk.(*postgreskit.Toolkit); ok {
			pg.SetConnectGuard(guard)
			pg.SetMigrationStore(store)
			pg.SetScriptReferences(refs)
			pg.SetApplications(apps.Holder, apps.RunRole)
			pg.SetMigrationReaders(apps.Reads)
			pg.StartTestSweep(platformDB)
			if saved != nil {
				if store := saved(postgreskit.Kind, postgreskit.ErrConnectionNotFound); store != nil {
					pg.SetConnectionStore(store)
				}
			}
		}
	}
}

// connectionAuthorizer is the persona authorizer's connection check
// (persona.Authorizer.IsConnectionAuthorized).
type connectionAuthorizer interface {
	IsConnectionAuthorized(ctx context.Context, roles []string, connection string) (allowed bool, personaName, reason string)
}

// AppDB installs what script sessions run application-database statements
// with (#2428): the live postgres toolkit, read from all on every lookup so a
// toolkit the registry gains later is the one used, and the check that the
// run's persona may use the connection. With an authorizer that has no
// connection check (no personas configured) every connection is allowed, as
// every connection is to that deployment's tool calls.
//
// adminPersona is the persona platform.maintain is allowed for on every
// connection (#2410).
//
// platformDB answers which application's run role a script's statements log
// in as (#2539).
func AppDB(all func() []registry.Toolkit, authn middleware.Authenticator, authz middleware.Authorizer, adminPersona string,
	platformDB *sql.DB,
) {
	apps := apprunrole.SessionApplications(platformDB)
	live := func() *postgreskit.Toolkit {
		for _, tk := range all() {
			if pg, ok := tk.(*postgreskit.Toolkit); ok {
				return pg
			}
		}
		return nil
	}
	runner := func() scriptsession.AppDBRunner {
		if pg := live(); pg != nil {
			return appdbRunner{Toolkit: pg, others: all}
		}
		return nil
	}
	checker, _ := authz.(connectionAuthorizer)
	scriptsession.InstallAppDB(scriptsession.AppDB{
		Runner: runner, AdminPersona: adminPersona, Applications: apps,
		Authorize: func(ctx context.Context, connection string) (string, error) {
			return authorize(ctx, authn, checker, connection)
		},
		TestDatabase: testDatabaseFor(live, authn, checker),
	})
}

// testDatabaseFor builds a script test's clone of a connection on the live
// toolkit. A test's statements run as the test server's user, so the run must
// be allowed that connection as well as its own.
func testDatabaseFor(live func() *postgreskit.Toolkit, authn middleware.Authenticator, checker connectionAuthorizer,
) func(ctx context.Context, connection string, schemas []string) (scriptsession.AppDBRunner, func(), error) {
	return func(ctx context.Context, connection string, schemas []string) (scriptsession.AppDBRunner, func(), error) {
		pg := live()
		if pg != nil {
			if srv := pg.TestServerOf(connection); srv != connection {
				if _, err := authorize(ctx, authn, checker, srv); err != nil {
					return nil, nil, err
				}
			}
		}
		return testDatabase(ctx, pg, connection, schemas)
	}
}

// errNoAppDBToolkit refuses a test database on a deployment with no
// application database.
var errNoAppDBToolkit = errors.New("no application database is served on this deployment")

// testDatabase builds a script test's clone of connection (#2407).
func testDatabase(ctx context.Context, pg *postgreskit.Toolkit, connection string, schemas []string) (scriptsession.AppDBRunner, func(), error) {
	if pg == nil {
		return nil, nil, errNoAppDBToolkit
	}
	db, err := pg.TestDatabase(ctx, connection, schemas)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the toolkit's refusal names the connection and the fix
	}
	return appdbRunner{Toolkit: db.Toolkit}, db.Close, nil
}

// appdbRunner is the postgres toolkit as a script session runs statements on
// it: its transaction is handed back as the session's interface.
type appdbRunner struct {
	*postgreskit.Toolkit
	// others are the registry's other toolkits; nil reads none.
	others func() []registry.Toolkit
}

// The runner lists its connections' statement limits for manage_script help
// (scriptsession.AppDBLimits).
var _ toolkit.ConnectionLister = appdbRunner{}

// connectionHolder is a toolkit's live connection set.
type connectionHolder interface {
	HasConnection(name string) bool
}

// ServesConnection implements scriptsession.AppDBRunner. A name another
// kind serves is not an application database (the two kinds never share a
// name), so platform.query on a Trino connection is answered without the
// connection store read a name no toolkit holds costs (#2662).
func (r appdbRunner) ServesConnection(ctx context.Context, name string) bool {
	if r.HasConnection(name) {
		return true
	}
	if r.others != nil {
		for _, tk := range r.others() {
			if h, ok := tk.(connectionHolder); ok && tk != registry.Toolkit(r.Toolkit) && h.HasConnection(name) {
				return false
			}
		}
	}
	return r.Toolkit.ServesConnection(ctx, name)
}

// Begin implements scriptsession.AppDBRunner.
func (r appdbRunner) Begin(ctx context.Context, o postgreskit.TxOptions) (scriptsession.AppDBTx, error) {
	tx, err := r.Toolkit.Begin(ctx, o)
	if err != nil {
		return nil, err //nolint:wrapcheck // the toolkit's typed failure, read by the session
	}
	return appdbTx{tx}, nil
}

// OpenCursor implements scriptsession.AppDBRunner.
func (r appdbRunner) OpenCursor(ctx context.Context, s postgreskit.Statement, pageRows int) (scriptsession.AppDBCursor, error) {
	return cursorOf(r.Toolkit.OpenCursor(ctx, s, pageRows))
}

// cursorOf hands a toolkit cursor back as the session's interface, and no
// cursor, never a nil one in an interface, with a failure.
func cursorOf(k *postgreskit.Cursor, err error) (scriptsession.AppDBCursor, error) {
	if err != nil {
		return nil, err //nolint:wrapcheck // the toolkit's typed failure, read by the session
	}
	return k, nil
}

// appdbTx is a script's transaction as the session holds it.
type appdbTx struct{ *postgreskit.Tx }

// OpenCursor implements scriptsession.AppDBTx.
func (x appdbTx) OpenCursor(ctx context.Context, s postgreskit.Statement, pageRows int) (scriptsession.AppDBCursor, error) {
	return cursorOf(x.Tx.OpenCursor(ctx, s, pageRows))
}

// errNoIdentity refuses a statement from a session that carries no identity.
var errNoIdentity = errors.New("the run carries no identity to authorize an application database with")

// authorize resolves the session's roles and asks the persona authorizer,
// returning the persona the connection was allowed as: the one whose login
// role the run's statements use (#2403). With no authorizer every connection
// is allowed, as no persona.
func authorize(ctx context.Context, authn middleware.Authenticator, checker connectionAuthorizer, connection string) (string, error) {
	if checker == nil {
		return "", nil
	}
	var roles []string
	if u := middleware.GetPreAuthenticatedUser(ctx); u != nil {
		roles = u.Roles
	} else if authn != nil {
		u, err := authn.Authenticate(ctx)
		if err != nil || u == nil {
			return "", errNoIdentity
		}
		roles = u.Roles
	} else {
		return "", errNoIdentity
	}
	ok, persona, reason := checker.IsConnectionAuthorized(ctx, roles, connection)
	if !ok {
		return "", fmt.Errorf("application database %q is not allowed for this run: %s", connection, reason)
	}
	return persona, nil
}

// AppDBReach is the application database connections an actor may hold an
// application's schema on (#2539): the appdb connections their persona
// reaches, every one for an administrator.
func AppDBReach(toolkits *registry.Registry, personas *persona.Registry, stored connview.StoreLister,
) func(ctx context.Context, actor application.Actor) ([]string, error) {
	return apprunrole.Reach(toolkits, personas, stored)
}

// rangeReader is a store's ranged read, which the managed-resource client
// offers.
type rangeReader interface {
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (body []byte, size int64, err error)
}

// ResourceStreams installs what a script's copy_in from a managed resource
// reads it with (#3148): the resource store the reference resolves in and the
// object client, read by range. A deployment with no managed resources, or a
// client with no ranged read, installs nothing; installed says which.
func ResourceStreams(store scriptsession.ResourceLookup, client any, bucket string) (installed bool) {
	ranges, ok := client.(rangeReader)
	if !ok || store == nil {
		return false
	}
	scriptsession.InstallResourceStreams(scriptsession.ResourceStreams{Store: store, Ranges: ranges, Bucket: bucket})
	return true
}
