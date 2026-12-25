//go:build integration

package applists

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
	for i, e := range []string{"dev", "prod"} {
		exec(t, db, `INSERT INTO application_environments (application_id, name, position, release, schema_name) VALUES ('app_shop', $1, $2, 0, $3)`,
			e, i, map[string]string{"dev": "shop_dev", "prod": ""}[e])
	}
	exec(t, db, `INSERT INTO application_releases (application_id, number, action, note, created_by, by_agent, created_at, changes) VALUES
		('app_shop', 1, 'release', 'First', $1, FALSE, NOW() - INTERVAL '3 days', '{}'),
		('app_shop', 2, 'release', 'Delivery notes', $2, TRUE, NOW() - INTERVAL '2 days', '{"decided_by":"dana@example.com allowed it"}'),
		('app_shop', 3, 'rollback', '', $1, FALSE, NOW() - INTERVAL '1 day', '{"applied":[4]}'),
		('app_billing', 1, 'release', 'Hidden elsewhere', $2, FALSE, NOW(), '{}')`, dana, sam)
	exec(t, db, `UPDATE application_environments SET release = CASE name WHEN 'dev' THEN 2 ELSE 1 END WHERE application_id = 'app_shop'`)
	exec(t, db, `INSERT INTO application_moves (application_id, environment, action, from_release, to_release, actor) VALUES ('app_shop', 'prod', 'promote', 0, 1, $1)`, sam)
	return db
}

func TestReleases_RealDB(t *testing.T) {
	db, ctx := seed(t), context.Background()
	got, counts, err := Releases(ctx, db, "app_shop", ask(t, ReleaseFields(), "per_page=2"))
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []int{3, 2}, []int{got[0].Number, got[1].Number}, "newest first")
	assert.Equal(t, 3, counts.Total, "another application's releases are not counted")
	assert.Equal(t, []string{"dev"}, got[1].Environments)
	assert.True(t, got[1].ByAgent)
	assert.Equal(t, "dana@example.com allowed it", got[1].DecidedBy)
	assert.Equal(t, []int{4}, got[0].Changes.Applied)
	assert.NotNil(t, got[0].Environments)

	for query, want := range map[string][]int{
		"q=delivery":           {2},
		"q=release+1":          {1},
		"f.action=rollback":    {3},
		"f.by=" + sam:          {2},
		"f.environment=prod":   {1},
		"f.assistant=yes":      {2},
		"f.released=24h&q=dan": {},
		"sort=number":          {1, 2, 3},
		"q=hidden":             {},
	} {
		t.Run(query, func(t *testing.T) {
			got, counts, err := Releases(ctx, db, "app_shop", ask(t, ReleaseFields(), query))
			require.NoError(t, err)
			numbers := []int{}
			for _, r := range got {
				numbers = append(numbers, r.Number)
			}
			assert.Equal(t, want, numbers)
			assert.Equal(t, len(want), counts.Total)
		})
	}
}
