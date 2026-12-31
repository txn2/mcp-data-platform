package scriptwiring

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/sqlprotect"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// baseTk is a toolkit holding nothing.
type baseTk struct{ kind, name string }

func (b baseTk) Kind() string                        { return b.kind }
func (b baseTk) Name() string                        { return b.name }
func (b baseTk) Connection() string                  { return b.name }
func (baseTk) RegisterTools(*mcp.Server)             {}
func (baseTk) Tools() []string                       { return nil }
func (baseTk) SetSemanticProvider(semantic.Provider) {}
func (baseTk) SetQueryProvider(query.Provider)       {}
func (baseTk) Close() error                          { return nil }

// pgTk is an application database toolkit whose view v on orders is defined
// over people.
type pgTk struct {
	baseTk
	got []postgres.Statement
}

func (*pgTk) HasConnection(name string) bool { return name == "orders" }

func (p *pgTk) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	p.got = append(p.got, s)
	params, _ := s.Params.([]any)
	if len(params) == 2 && params[1] == "v" {
		return &postgres.Result{Rows: [][]any{{"SELECT ssn FROM app.people"}}}, nil
	}
	if len(params) == 2 && params[1] == "broken" {
		return nil, errors.New("down")
	}
	return &postgres.Result{}, nil
}

// trinoTk is a Trino toolkit whose view tv is defined over people.
type trinoTk struct {
	baseTk
	got []string
}

func (t *trinoTk) Query(_ context.Context, _, sql string, _ trinoclient.QueryOptions) (*trinoclient.QueryResult, error) {
	t.got = append(t.got, sql)
	if sql == viewQuery("hive", "app", "tv") {
		return &trinoclient.QueryResult{Rows: []map[string]any{{"view_definition": "SELECT ssn FROM hive.app.people"}}}, nil
	}
	return &trinoclient.QueryResult{}, nil
}

func toolkits(t *testing.T, tks ...registry.Toolkit) *registry.Registry {
	t.Helper()
	r := registry.NewRegistry()
	for _, tk := range tks {
		require.NoError(t, r.Register(tk))
	}
	return r
}

// TestViewsOn follows a view through PostgreSQL's catalog on an application
// database and through the information schema on Trino, so a protected
// column read through a view is refused on either.
func TestViewsOn(t *testing.T) {
	ctx := context.Background()
	pg := &pgTk{kind: "appdb", name: "orders"}
	tr := &trinoTk{kind: "trino", name: "acme"}
	reg := toolkits(t, pg, tr)

	views := viewsOn(reg, "orders")
	require.NotNil(t, views)
	assert.Equal(t, "SELECT ssn FROM app.people", views(ctx, "", "App", "V"), "an unquoted name is folded")
	assert.Equal(t, []any{"app", "v"}, pg.got[0].Params)
	assert.Equal(t, pgViewQuery, pg.got[0].SQL)
	assert.Empty(t, views(ctx, "", "", "people"), "a table is not a view")
	assert.Empty(t, views(ctx, "", "", "broken"), "a view that cannot be read is none")
	assert.Empty(t, tr.got, "an application database is not read through Trino")

	err := protectWith(reg)(ctx, "orders", "SELECT substr(ssn, 1, 3) FROM app.v", map[string]string{"app.people.ssn": "mask"})
	var refusal *sqlprotect.RefusalError
	require.ErrorAs(t, err, &refusal, "a protected column read through an application database view")

	trino := viewsOn(reg, "acme")
	require.NotNil(t, trino)
	assert.Equal(t, "SELECT ssn FROM hive.app.people", trino(ctx, "hive", "app", "tv"))
	err = protectWith(reg)(ctx, "acme", "SELECT substr(ssn, 1, 3) FROM hive.app.tv", map[string]string{"hive.app.people.ssn": "mask"})
	require.ErrorAs(t, err, &refusal, "a protected column read through a Trino view")

	assert.Nil(t, viewsOn(nil, "orders"))
	assert.Nil(t, viewsOn(toolkits(t, baseTk{kind: "s3", name: "files"}), "orders"), "no toolkit reads views")
}

// TestIdentifierAndViewQuery are the names a view is looked up by.
func TestIdentifierAndViewQuery(t *testing.T) {
	assert.Equal(t, "orders", identifier("Orders"))
	assert.Equal(t, "Orders", identifier(`"Orders"`))
	assert.Equal(t, `a"b`, identifier(`"a""b"`))
	assert.Equal(t, "SELECT view_definition FROM information_schema.views WHERE table_name = 'v'", viewQuery("", "", "V"))
	assert.Equal(t, `SELECT view_definition FROM "hi""ve".information_schema.views WHERE table_name = 'o''v' AND table_schema = 'app'`,
		viewQuery(`hi"ve`, "App", "o'v"))
}

// TestShapesFrom finds the toolkit of a kind that answers an api call's
// operation.
func TestShapesFrom(t *testing.T) {
	assert.Nil(t, shapesFrom(toolkits(t, baseTk{kind: "api", name: "billing"}))("api"), "a toolkit that answers no operation")
	assert.NotNil(t, shapesFrom(toolkits(t, apiTk{kind: "api", name: "billing"}))("api"))
	assert.Nil(t, shapesFrom(nil)("api"))
	assert.Implements(t, (*callrun.APIOperations)(nil), &apigateway.Toolkit{}, "without it no tool-call handler matches an api call")
}

// apiTk is an api toolkit answering operations.
type apiTk struct{ baseTk }

func (apiTk) CallPath(_ context.Context, _, written string) string { return written }

func (apiTk) OperationKey(context.Context, string, string, string, string) string { return "op" }
func (apiTk) ResolveOperationRequest(context.Context, string, string, string, map[string]string) (method, path string, ok bool) {
	return "GET", "/", true
}
func (apiTk) OperationTemplate(context.Context, string, string, string) string { return "" }

// files is a stored file reader that finds one file at versions 6 and 7.
type files struct{ err error }

func (f files) Find(_ context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	switch {
	case f.err != nil:
		return nil, f.err
	case ref != "mcp:resource:r1":
		return nil, storedfile.ErrNotFound
	case want.Version == 5:
		return nil, &storedfile.VersionGoneError{Reference: ref, Version: 5}
	case want.Version == 8:
		return nil, &storedfile.VersionWithheldError{Reference: ref, Version: 8, Served: 7}
	}
	return &storedfile.File{Reference: ref}, nil
}

// TestOpens is whether a caller may read a file at a version: one they may
// not, one that is gone and one they are not served are all not found.
func TestOpens(t *testing.T) {
	ctx := context.Background()
	open := opens(files{})
	ref, err := open(ctx, "mcp:resource:r1", 7)
	require.NoError(t, err)
	assert.Equal(t, "mcp:resource:r1", ref)
	for _, version := range []int{5, 8} {
		_, err = open(ctx, "mcp:resource:r1", version)
		require.ErrorIs(t, err, approval.ErrNotFound)
	}
	_, err = open(ctx, "mcp:resource:r2", 0)
	require.ErrorIs(t, err, approval.ErrNotFound)
	down := errors.New("down")
	_, err = opens(files{err: down})(ctx, "mcp:resource:r1", 0)
	require.ErrorIs(t, err, down)
}

// TestDataEventsWithoutADatabase starts and stops nothing.
func TestDataEventsWithoutADatabase(t *testing.T) {
	d := dataEvents(nil)
	assert.Nil(t, d)
	d.Start(context.Background())
	d.Stop()
}

// TestSessionUserIsTheScriptsOwn: a script's calls are made as whoever its
// session was opened for. A caller's identity that is also on the context is
// never used, and with no session user there is nobody.
func TestSessionUserIsTheScriptsOwn(t *testing.T) {
	assert.Nil(t, sessionUser(nil), "nothing resolves a persona")
	authority := func(roles []string) (string, bool) {
		if slices.Contains(roles, "admin") {
			return "admin", true
		}
		return "", false
	}
	who := sessionUser(authority)
	asked := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "u-admin", UserEmail: "admin@example.com", Roles: []string{"admin"}, IsAdmin: true,
	})
	assert.Nil(t, who(asked), "a caller's identity is not a script's")

	got := who(middleware.WithPreAuthenticatedUser(asked, &middleware.UserInfo{UserID: "u-jane", Email: "jane@example.com", Roles: []string{"analyst"}}))
	require.NotNil(t, got)
	assert.Equal(t, "jane@example.com", got.UserEmail)
	assert.False(t, got.IsAdmin, "the caller's authority does not carry over")

	got = who(middleware.WithPreAuthenticatedUser(context.Background(), &middleware.UserInfo{UserID: "u-ops", Email: "ops@example.com", Roles: []string{"admin"}}))
	require.NotNil(t, got)
	assert.Equal(t, "admin", got.PersonaName)
}

// TestGateOver: a run is held to what was approved where there is an approvals
// queue and a database to file in, whose decisions then move runs on.
func TestGateOver(t *testing.T) {
	assert.Nil(t, gateOver(Deps{}, nil))
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	assert.Nil(t, gateOver(Deps{DB: db}, &epwire.Endpoints{}), "no queue")

	t.Cleanup(func() { scriptsession.InstallFileGate(nil) })
	endpoints := &epwire.Endpoints{Approvals: &approval.Service{}}
	gate := gateOver(Deps{DB: db, Files: files{}, Authority: func([]string) (string, bool) { return "analyst", false }}, endpoints)
	assert.NotNil(t, gate)
	assert.NotNil(t, endpoints.Approvals.Runs)
	assert.NotNil(t, endpoints.Approvals.Plans)
	assert.NotNil(t, endpoints.Approvals.Opens)
}
