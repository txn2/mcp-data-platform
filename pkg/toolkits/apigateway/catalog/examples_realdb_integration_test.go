//go:build integration

package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestRealDB_DeleteExample holds that taking a published call back removes the
// example it became, and leaves one that another call replaced since (#3314).
func TestRealDB_DeleteExample(t *testing.T) {
	db := testdb.New(t)
	ctx, store := context.Background(), NewPostgresStore(db)
	const first, second = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	_, err := db.Exec(`INSERT INTO call_records (id, event_id, kind, tool_name, user_id, success)
		VALUES ($1, 'e1', 'api', 'api_invoke_endpoint', 'u', TRUE), ($2, 'e2', 'api', 'api_invoke_endpoint', 'u', TRUE)`, first, second)
	require.NoError(t, err)
	save := func(name, call string) {
		_, err := store.SaveExample(ctx, Example{Connection: "acme", OperationID: "listOrders", Method: "GET", Path: "/v1/orders", Name: name, CallRecordID: call})
		require.NoError(t, err)
	}
	left := func() []string {
		got, err := store.ListExamples(ctx, "acme", "listOrders")
		require.NoError(t, err)
		out := []string{}
		for _, e := range got {
			out = append(out, e.Name)
		}
		return out
	}
	save("Open orders", first)
	save("Late orders", first)
	save("Late orders", second)
	require.NoError(t, store.DeleteExample(ctx, first))
	assert.Equal(t, []string{"Late orders"}, left())
	require.NoError(t, store.DeleteExample(ctx, first), "taken back twice")
	require.NoError(t, store.DeleteExample(ctx, second))
	assert.Empty(t, left())
}

// TestRealDB_AnExampleKeepsWhatItsCallSent holds that the values are stored with
// the example, that one without them has none, and that a second call replaces
// them with its own, also with none.
func TestRealDB_AnExampleKeepsWhatItsCallSent(t *testing.T) {
	db := testdb.New(t)
	ctx, store := context.Background(), NewPostgresStore(db)
	const first, second = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	_, err := db.Exec(`INSERT INTO call_records (id, event_id, kind, tool_name, user_id, success)
		VALUES ($1, 'e1', 'api', 'api_invoke_endpoint', 'u', TRUE), ($2, 'e2', 'api', 'api_invoke_endpoint', 'u', TRUE)`, first, second)
	require.NoError(t, err)
	sent := func(call, values string) string {
		_, err := store.SaveExample(ctx, Example{
			Connection: "acme", OperationID: "listOrders", Method: "GET", Name: "Open orders", CallRecordID: call, Sent: json.RawMessage(values),
		})
		require.NoError(t, err)
		got, err := store.ListExamples(ctx, "acme", "listOrders")
		require.NoError(t, err)
		require.Len(t, got, 1)
		return string(got[0].Sent)
	}
	assert.JSONEq(t, `{"call":"a"}`, sent(first, `{"call":"a"}`))
	assert.Empty(t, sent(second, ""))
	raw, err := json.Marshal(Example{Sent: json.RawMessage(`{"call":"a"}`)})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "call\":\"a", "an assistant that lists the examples reads none of it")
}

// TestRealDB_AnExampleOfAnEarlierReleaseShowsNoValues: it has none that its
// publisher chose to show, and is named by its operation.
func TestRealDB_AnExampleOfAnEarlierReleaseShowsNoValues(t *testing.T) {
	db := testdb.New(t)
	_, err := db.Exec(`INSERT INTO api_endpoint_examples (connection, operation_id, method, path, name)
		VALUES ('acme', 'getOrder', 'GET', '/v1/orders/10482', 'GET /v1/orders/10482')`)
	require.NoError(t, err)
	got, err := NewPostgresStore(db).ListExamples(t.Context(), "acme", "getOrder")
	require.NoError(t, err)
	require.Len(t, got, 1)
	raw, err := json.Marshal(got[0])
	require.NoError(t, err)
	assert.Equal(t, "getOrder", got[0].Name)
	assert.NotContains(t, string(raw), "10482")
}
