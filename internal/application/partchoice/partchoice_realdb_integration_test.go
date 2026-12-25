//go:build integration

package partchoice

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

const (
	dana = "dana@example.com"
	sam  = "sam@example.com"
)

func exec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), statement, args...)
	require.NoError(t, err)
}

func ask(t *testing.T, fields listquery.Fields, query string) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/list?"+query, http.NoBody), fields)
	require.NoError(t, err)
	return req
}

func seed(t *testing.T) *sql.DB {
	t.Helper()
	db := testdb.New(t)
	for _, name := range []string{"shop", "billing"} {
		exec(t, db, `INSERT INTO applications (id, name, connection, schema_name, owner_email, created_by) VALUES ('app_'||$1, $1, 'orders', $1, $2, $2)`, name, dana)
	}
	return db
}

func TestCandidates_RealDB(t *testing.T) {
	db, ctx := seed(t), context.Background()
	for _, s := range [][3]string{
		{"11111111-1111-1111-1111-111111111111", "send-order", dana},
		{"22222222-2222-2222-2222-222222222222", "print-label", dana},
		{"33333333-3333-3333-3333-333333333333", "sams-secret", sam},
		{"44444444-4444-4444-4444-444444444444", "held-elsewhere", dana},
	} {
		exec(t, db, `INSERT INTO scripts (id, name, owner_email) VALUES ($1, $2, $3)`, s[0], s[1], s[2])
	}
	exec(t, db, `INSERT INTO webhook_sources (name, connection_name) VALUES ('store-orders', 'warehouse')`)
	for _, s := range [][2]string{{"store-web", dana}, {"sams-site", sam}} {
		exec(t, db, `INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site_'||$1, $1, $2, $2)`, s[0], s[1])
		exec(t, db, `INSERT INTO site_environments (site_id, name) VALUES ('site_'||$1, 'test'), ('site_'||$1, 'prod')`, s[0])
	}
	exec(t, db, `INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES
		('app_shop', 'script', '22222222-2222-2222-2222-222222222222', $1), ('app_billing', 'script', '44444444-4444-4444-4444-444444444444', $1)`, dana)
	app := &application.Application{ID: "app_shop", Name: "shop", Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}

	list := func(actor application.Actor, query string) ([]string, listquery.Counts, []Candidate) {
		t.Helper()
		got, counts, err := Candidates(ctx, db, app, actor, ask(t, CandidateFields(), query))
		require.NoError(t, err)
		names := []string{}
		for _, c := range got {
			names = append(names, c.Name)
		}
		return names, counts, got
	}
	names, counts, got := list(application.Actor{Email: "Dana@example.com"}, "")
	assert.Equal(t, []string{"held-elsewhere", "send-order", "store-web/prod", "store-web/test"}, names)
	assert.Equal(t, "billing", got[0].Application)
	assert.Equal(t, "test", got[3].MissingEnvironment)
	assert.Empty(t, got[2].MissingEnvironment)
	assert.Equal(t, 4, counts.Total, "neither Sam's things nor webhook sources are counted for a member")
	for _, v := range counts.Filters["kind"] {
		assert.NotEqual(t, "source", v.Value)
	}
	names, _, _ = list(application.Actor{Email: dana}, "q=sams")
	assert.Empty(t, names)

	names, _, _ = list(application.Actor{Email: dana, Admin: true}, "f.kind=source")
	assert.Equal(t, []string{"store-orders"}, names)
	names, _, _ = list(application.Actor{Email: dana, Admin: true}, "f.free=yes&q=s&f.kind=script")
	assert.Equal(t, []string{"sams-secret", "send-order"}, names)
}
