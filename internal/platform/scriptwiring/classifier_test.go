package scriptwiring

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// catalogToolkit is an api gateway whose catalog holds one operation that
// reads.
type catalogToolkit struct{ registry.Toolkit }

func (catalogToolkit) Kind() string       { return "api" }
func (catalogToolkit) Name() string       { return "example-api" }
func (catalogToolkit) Connection() string { return "example-api" }
func (catalogToolkit) Tools() []string    { return nil }

func (catalogToolkit) MethodForOperation(_, _, id string) (string, bool) {
	return "GET", id == "listItems"
}

// Endpoints and tool-call handlers refuse writes with the classifier a draft
// does, over the live toolkits (#3070): each reads by operation id, and what
// the catalog does not hold stays a write.
func TestEveryReadOnlyExecutionIsGivenTheLiveClassifier(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	reg := registry.NewRegistry()
	require.NoError(t, reg.Register(catalogToolkit{}))
	deps := Deps{DB: db, Toolkits: reg}

	endpoints := epwire.Build(endpointDeps(deps))
	require.NotNil(t, endpoints)
	evaluator := evaluatorOver(deps, &epwire.Endpoints{Approvals: &approval.Service{}}, callhandler.NewStore(db))
	for name, c := range map[string]*toolwrite.Classifier{
		"endpoints": endpoints.Runner.Classifier, "tool-call handlers": evaluator.Classifier, "drafts": classifier(deps),
	} {
		require.NotNil(t, c, name)
		assert.NotNil(t, c.OnlyReads, "%s read the operations marked as only reading", name)
		for id, writes := range map[string]bool{"listItems": false, "unknown": true} {
			got := c.Classify(toolwrite.ToolInvokeEndpoint, map[string]any{"connection": "example-api", "operation_id": id})
			assert.Equal(t, writes, got.Writes, "%s: %s", name, id)
		}
	}
	require.NotNil(t, classifier(Deps{}), "a deployment with no toolkits classifies from the table")
	assert.Nil(t, draftEnvironments(nil))
	assert.NotNil(t, draftEnvironments(db))
}

// letterToolkit is an API gateway whose connection keeps its calls' arguments
// when keep says so.
type letterToolkit struct {
	registry.Toolkit
	keep bool
}

func (letterToolkit) Kind() string       { return "api" }
func (letterToolkit) Name() string       { return "letters" }
func (letterToolkit) Connection() string { return "letters" }
func (letterToolkit) Tools() []string    { return nil }

func (l letterToolkit) CallTarget(context.Context, callargs.Address) callargs.Target {
	return callargs.Target{Served: true, Keeps: l.keep}
}

// What a script run records of an API call is its connection's choice, and
// nothing when there is no connection to ask (#3183).
func TestCallArguments(t *testing.T) {
	sent := map[string]any{"connection": "letters", "method": "POST", "path": "/letters", "body": "Dear Ana"}
	kept := func(reg *registry.Registry) *callargs.Call {
		return callArguments(reg).Of(t.Context(), "api_invoke_endpoint", sent)
	}
	for _, keep := range []bool{true, false} {
		reg := registry.NewRegistry()
		require.NoError(t, reg.Register(letterToolkit{keep: keep}))
		got := kept(reg)
		if keep {
			assert.Nil(t, got, "a connection keeping them is recorded as it was called")
			continue
		}
		require.NotNil(t, got)
		assert.Equal(t, callargs.Marker, got.Args["body"])
	}
	got := kept(nil)
	require.NotNil(t, got, "with no toolkits nothing says they may be kept")
	assert.Equal(t, callargs.Marker, got.Args["body"])
}
