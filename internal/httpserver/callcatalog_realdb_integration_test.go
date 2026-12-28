//go:build integration

package httpserver

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestCallCatalog_RealDB: the promoter of a running platform reads what a call
// sent from the audit log, and keeps it with the example when it is asked to.
func TestCallCatalog_RealDB(t *testing.T) {
	_, dsn := testdb.NewWithDSN(t)
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server:   platform.ServerConfig{Name: "test"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn},
		Audit:    platform.AuditConfig{Enabled: ptr(true)},
		Toolkits: map[string]any{"api": map[string]any{"enabled": true}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	p.WireGatewayIntegrations()

	_, promoter := callCatalog(p)
	require.NotNil(t, promoter)
	// Something was written from each of the calls, so each may be published.
	_, err = p.DB().Exec(`INSERT INTO memory_records (id, created_by, content, metadata)
		VALUES ('m1', 'sam@example.com', 'Orders', '{"sources":["mcp:call:e1","mcp:call:e2","mcp:call:e3"]}')`)
	require.NoError(t, err)
	for event, with := range map[string]bool{"e1": true, "e2": false} {
		_, err := p.DB().Exec(`INSERT INTO audit_logs (id, timestamp, user_id, tool_name, parameters, success, created_date)
			VALUES ($1, NOW(), 'sam', 'api_invoke_endpoint', '{"operation_id":"getOrder","path_params":{"order_id":"order-7k2"},"query_params":{"password":"not-for-print"}}', TRUE, CURRENT_DATE)`, event)
		require.NoError(t, err)
		var id string
		require.NoError(t, p.DB().QueryRow(`INSERT INTO call_records (event_id, kind, tool_name, user_id, connection, operation_id, purpose, success)
			VALUES ($1, 'api', 'api_invoke_endpoint', 'sam', 'shop', 'getOrder', $1, TRUE) RETURNING id::text`, event).Scan(&id))
		_, err = promoter.Promote(t.Context(), callrecord.Scope{ID: id}, "sam@example.com", callrecord.Publishing{WithValues: with})
		require.NoError(t, err)
		var sent string
		require.NoError(t, p.DB().QueryRow(`SELECT COALESCE(sent::text, '') FROM api_endpoint_examples WHERE name = $1`, event).Scan(&sent))
		if !with {
			assert.Empty(t, sent)
			continue
		}
		assert.Contains(t, sent, "order-7k2")
		assert.NotContains(t, sent, "not-for-print")
	}

	// A call made by its path and without a purpose is named by its operation.
	targets, err := json.Marshal([]string{catalog.DatasetRef("api", "shop", "getOrder").String()})
	require.NoError(t, err)
	var id, published string
	require.NoError(t, p.DB().QueryRow(`INSERT INTO call_records (event_id, kind, tool_name, user_id, connection, method, path, targets, success)
		VALUES ('e3', 'api', 'api_invoke_endpoint', 'sam', 'shop', 'GET', '/orders/order-7k2', $1, TRUE) RETURNING id::text`, targets).Scan(&id))
	_, err = promoter.Promote(t.Context(), callrecord.Scope{ID: id}, "sam@example.com", callrecord.Publishing{})
	require.NoError(t, err)
	require.NoError(t, p.DB().QueryRow(`SELECT to_jsonb(e)::text FROM api_endpoint_examples e WHERE call_record_id = $1`, id).Scan(&published))
	assert.Contains(t, published, `"name": "getOrder"`)
	assert.NotContains(t, published, "order-7k2")
}
