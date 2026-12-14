package livewrite

import (
	"context"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apireadop"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// methodToolkit is a registry toolkit that answers the operation-id lookup,
// standing in for the api gateway.
type methodToolkit struct {
	method string
	ok     bool
	asked  []string
}

func (m *methodToolkit) MethodForOperation(_, _, operationID string) (string, bool) {
	m.asked = append(m.asked, operationID)
	return m.method, m.ok
}

func (*methodToolkit) Kind() string                          { return "api" }
func (*methodToolkit) Name() string                          { return "crm" }
func (*methodToolkit) RegisterTools(*mcp.Server)             {}
func (*methodToolkit) Tools() []string                       { return nil }
func (*methodToolkit) SetSemanticProvider(semantic.Provider) {}
func (*methodToolkit) SetQueryProvider(query.Provider)       {}
func (*methodToolkit) Close() error                          { return nil }
func (*methodToolkit) Connection() string                    { return "crm" }

// plainToolkit implements the registry contract and NOT the lookup, so the
// resolver must skip it rather than stopping at it.
type plainToolkit struct{}

func (*plainToolkit) Kind() string                          { return "trino" }
func (*plainToolkit) Name() string                          { return "other" }
func (*plainToolkit) RegisterTools(*mcp.Server)             {}
func (*plainToolkit) Tools() []string                       { return nil }
func (*plainToolkit) SetSemanticProvider(semantic.Provider) {}
func (*plainToolkit) SetQueryProvider(query.Provider)       {}
func (*plainToolkit) Close() error                          { return nil }
func (*plainToolkit) Connection() string                    { return "other" }

func TestClassifier_ResolvesAnOperationIDThroughTheLiveToolkits(t *testing.T) {
	reg := registry.NewRegistry()
	gateway := &methodToolkit{method: "GET", ok: true}
	require.NoError(t, reg.Register(gateway))

	classifier := Classifier(reg, nil)
	got := classifier.Classify("api_invoke_endpoint", map[string]any{
		"connection": "crm", "operation_id": "listContacts",
	})

	assert.False(t, got.Writes, "a resolved GET reads")
	assert.Equal(t, []string{"listContacts"}, gateway.asked)
}

// TestClassifier_WithoutAGatewayClassifiesFromTheTableAlone is the shape of
// a deployment with no api connections: nothing resolves, and the operation-id
// form stays a write.
func TestClassifier_WithoutAGatewayClassifiesFromTheTableAlone(t *testing.T) {
	reg := registry.NewRegistry()
	require.NoError(t, reg.Register(&plainToolkit{}), "a deployment has toolkits; none of them answers this")

	got := Classifier(reg, nil).Classify("api_invoke_endpoint", map[string]any{
		"connection": "crm", "operation_id": "listContacts",
	})
	assert.True(t, got.Writes)
	assert.False(t, got.Declared)

	assert.False(t, Classifier(nil, nil).Classify("search", nil).Writes,
		"and a nil registry still classifies everything the table names")
}

// operationToolkit is a gateway that also resolves requests.
type operationToolkit struct{ methodToolkit }

func (*operationToolkit) ResolveOperationID(context.Context, string, string, string) string {
	return "searchReports"
}

func (*operationToolkit) ResolveOperationRequest(_ context.Context, _, id, _ string, params map[string]string) (method, path string, ok bool) {
	return "POST", "/reports/" + params["kind"] + "search", id == "searchReports"
}

// The #2921 rule: a marked POST reads, addressed either way; another writes.
func TestAMarkedOperationReads(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	reg := registry.NewRegistry()
	require.NoError(t, reg.Register(&operationToolkit{methodToolkit{method: "POST", ok: true}}))
	classifier := Classifier(reg, &apireadop.Store{DB: db})
	for _, c := range []struct {
		args   map[string]any
		writes bool
		asked  bool
	}{
		{map[string]any{"method": "POST", "path": "/reports/search"}, false, true},
		{map[string]any{"operation_id": "searchReports"}, false, true},
		{map[string]any{"operation_id": "searchReports", "path_params": map[string]any{"kind": "re"}}, true, true},
		{map[string]any{"operation_id": "searchReports", "path_params": map[string]any{"kind": 1}}, true, false},
		{map[string]any{"operation_id": "searchReports", "method": "POST", "path": "/reports/search"}, true, false},
		{map[string]any{"operation_id": "deleteReport"}, true, false},
		{map[string]any{"method": "POST", "path": "/reports"}, true, true},
		{map[string]any{"method": "POST"}, true, false},
	} {
		c.args["connection"] = "crm"
		if c.asked {
			mock.ExpectQuery("FROM api_read_operations").WithArgs("crm").WillReturnRows(
				sqlmock.NewRows([]string{"method", "path", "added_by", "added_at"}).AddRow("POST", "/reports/search", "sam", time.Now()))
		}
		assert.Equal(t, c.writes, classifier.Classify("api_invoke_endpoint", c.args).Writes, c.args)
	}
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Nil(t, Classifier(reg, nil).OnlyReads)
	assert.Nil(t, Classifier(reg, &apireadop.Store{}).OnlyReads, "marks with no database mark nothing")
	assert.Nil(t, apiToolkit(registry.NewRegistry()))
}
