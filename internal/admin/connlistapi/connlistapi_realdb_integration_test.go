//go:build integration

package connlistapi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/connuse"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// A database whose last health check found trouble does not say "works",
// neither in the list nor on its own page (#3584).
func TestADatabaseInTroubleDoesNotSayItWorks_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, stmt := range []string{
		`INSERT INTO connection_states (kind, name, state, found_at, answered_at)
			SELECT 'appdb', n, 'healthy', NOW(), NOW() FROM unnest(ARRAY['shop', 'crm', 'moved']) n`,
		`INSERT INTO appdb_health_samples (connection, sampled_at, summary) VALUES
			('shop', NOW() - INTERVAL '6 minutes', '{"reachable": true}'),
			('shop', NOW() - INTERVAL '1 minute', '{"reachable": true, "connections": 99, "max_connections": 100}'),
			('crm', NOW() - INTERVAL '6 minutes', '{"reachable": true, "connections": 99, "max_connections": 100}'),
			('crm', NOW() - INTERVAL '1 minute', '{"reachable": true, "connections": 2, "max_connections": 100}'),
			('moved', NOW() - INTERVAL '1 minute', '{"reachable": true, "connections": 99, "max_connections": 100}')`,
	} {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}
	before, now := time.Now().Add(-time.Hour), time.Now().Add(-time.Second)
	_, err := db.Exec(`UPDATE connection_states SET found_at = NOW(), answered_at = NOW()`)
	require.NoError(t, err)
	cfg := Config{DB: db, Changes: true, All: holding(
		connserved.Connection{Kind: "appdb", Name: "shop", UpdatedAt: &before, CreatedBy: "dana@example.com"},
		connserved.Connection{Kind: "appdb", Name: "crm", UpdatedAt: &before, CreatedBy: "dana@example.com"},
		connserved.Connection{Kind: "appdb", Name: "moved", UpdatedAt: &now, CreatedBy: "dana@example.com"},
	), Databases: func(ctx context.Context) (map[string]connhealth.Database, error) {
		return appdbwatch.Standings(ctx, db)
	}}
	var out Answer
	status, body := serve(t, cfg, "list", &out)
	require.Equal(t, 200, status, body)
	states := map[string]string{}
	for _, i := range out.Items {
		states[i.Name] = i.State
	}
	assert.Equal(t, map[string]string{"shop": "trouble", "crm": "works", "moved": "works"}, states)
	assert.Equal(t, 1, out.NeedAttention)

	var one One
	status, body = serve(t, cfg, "appdb/shop/state", &one)
	require.Equal(t, 200, status, body)
	assert.Equal(t, "trouble", one.State)
	assert.Equal(t, "critical", one.Problems[0].Reason)
	require.NotNil(t, one.Database)
	assert.Equal(t, "critical", one.Database.Status)
}

func TestTheListReadsStatesSignInsAndVersions_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, stmt := range []string{
		`INSERT INTO connection_instances (kind, name, config, created_by) VALUES ('mcp', 'chat', '{}', 'dana@example.com')`,
		`INSERT INTO connection_states (kind, name, state, found_at, answered_at) VALUES ('trino', 'warehouse', 'healthy', NOW(), NOW())`,
	} {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}
	t.Cleanup(func() { linkfilter.InstallTrees(nil); linkfilter.InstallRows(nil) })
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}}, nil
	})
	saved := time.Now().Add(-48 * time.Hour)
	cfg := Config{DB: db, Changes: true, All: holding(
		connserved.Connection{Kind: "mcp", Name: "chat", UpdatedAt: &saved, CreatedBy: "dana@example.com"},
		connserved.Connection{Kind: "trino", Name: "warehouse", UpdatedAt: &saved, CreatedBy: "dana@example.com"},
	)}
	var out Answer
	status, body := serve(t, cfg, "list", &out)
	require.Equal(t, 200, status, body)
	require.Len(t, out.Items, 2)
	assert.Equal(t, "chat", out.Items[0].Name, "nobody signed in to it")
	assert.Equal(t, "sign_in", out.Items[0].State)
	assert.Equal(t, "works", out.Items[1].State)
	assert.True(t, out.SignInsKnown)
	assert.NotEmpty(t, out.Items[0].Version)

	_, err := db.Exec(`ALTER TABLE connection_oauth_tokens RENAME TO gone`)
	require.NoError(t, err)
	serve(t, cfg, "list", &out)
	assert.False(t, out.SignInsKnown, "sign-ins that cannot be read are said to be unknown")
	assert.Len(t, out.Items, 2)

	var uses connuse.Answer
	status, body = serve(t, cfg, "trino/warehouse/uses", nil)
	require.Equal(t, 200, status, body)
	require.NoError(t, json.Unmarshal([]byte(body), &uses))
	assert.Empty(t, uses.Data)
}

// A project names a connection by its kind and name or by its name alone; both
// are shown once, and the list is narrowed by them.
func TestTheListShowsAndFiltersProjects_RealDB(t *testing.T) {
	db := testdb.New(t)
	t.Cleanup(func() { linkfilter.InstallTrees(nil); linkfilter.InstallRows(nil) })
	stores, web := project.Ref{ID: "p1", Name: "Stores"}, project.Ref{ID: "p2", Name: "Web shop"}
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return [][]project.Ref{{stores}, {web}}, nil })
	fails := false
	linkfilter.InstallRows(func(context.Context, string, []string) (map[string]linkfilter.Row, error) {
		if fails {
			return nil, errors.New("host=db password=hush")
		}
		return map[string]linkfilter.Row{
			"trino/lake": {Projects: []project.Ref{stores}, Attributes: []linkfilter.RowAttribute{{Label: "Region", Values: []string{"North"}}}},
			"lake":       {Projects: []project.Ref{stores, web}, Attributes: []linkfilter.RowAttribute{{Label: "Region", Values: []string{"South"}}}},
		}, nil
	})
	cfg := Config{DB: db, All: holding(connserved.Connection{Kind: "trino", Name: "lake"}, connserved.Connection{Kind: "graphql", Name: "shop"})}
	var out Answer
	status, body := serve(t, cfg, "list?f.project=p2", &out)
	require.Equal(t, 200, status, body)
	require.Len(t, out.Items, 1)
	assert.Equal(t, []project.Ref{stores, web}, out.Items[0].Projects)
	require.Len(t, out.Items[0].Attributes, 1)
	assert.Equal(t, []string{"North"}, out.Items[0].Attributes[0].Values, "what is set on the exact connection comes first")
	assert.Equal(t, "lake", listed(t, cfg, "q=web+shop"), "found by its project")
	assert.Equal(t, "shop", listed(t, cfg, "f.project=none"))
	assert.Equal(t, "shop", listed(t, cfg, "f.state=no_schema"), "nobody has read its schema")
	fails = true
	status, body = serve(t, cfg, "list", nil)
	assert.Equal(t, 500, status)
	assert.NotContains(t, body, "hush")
}
