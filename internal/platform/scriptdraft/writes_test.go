package scriptdraft

import (
	"context"
	"errors"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// writingServer assembles a server carrying one write-class platform tool and
// one proxied tool an upstream declares read-only, so a draft has something
// real for the barrier to admit and refuse.
func writingServer(t *testing.T, calls *[]string) *mcp.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	// The stub tools take an open argument map, because these calls carry the
	// arguments the real tools take and the SDK validates against the declared
	// schema.
	record := func(name string) func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
		return func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
			*calls = append(*calls, name)
			return &mcp.CallToolResult{}, map[string]any{"ok": true}, nil
		}
	}
	mcp.AddTool(s, &mcp.Tool{Name: "manage_resource"}, record("manage_resource"))
	mcp.AddTool(s, &mcp.Tool{Name: "manage_table"}, record("manage_table"))
	mcp.AddTool(s, &mcp.Tool{
		Name: "vendor__list_contacts", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, record("vendor__list_contacts"))
	return s
}

// TestRun_RefusesAWriteByDefault is #1664: a draft is a rehearsal, so the
// landing pipeline is exercised without landing.
func TestRun_RefusesAWriteByDefault(t *testing.T) {
	var calls []string
	outcome, err := New(writingServer(t, &calls), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source:   `platform.call("manage_resource", {"action": "create", "filename": "daily.csv"})`,
		Name:     "ingest",
		Identity: jane,
	})

	require.NoError(t, err)
	require.True(t, outcome.Failed())
	assert.Contains(t, outcome.Err.Error(), "manage_resource action=create persists outside this run")
	assert.Empty(t, calls, "and the tool is never reached")
	require.NotNil(t, outcome.Result.RefusedWrite)
	assert.Equal(t, "manage_resource", outcome.Result.RefusedWrite.Tool)
}

// TestRun_AllowWritesLetsThePipelineLandAndReportsIt is the opt-in: the person
// asking owns what it writes, and the outcome says what that was.
func TestRun_AllowWritesLetsThePipelineLandAndReportsIt(t *testing.T) {
	var calls []string
	outcome, err := New(writingServer(t, &calls), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: `
platform.call("manage_resource", {"action": "create", "filename": "daily.csv"})
platform.call("manage_table", {"action": "list"})
platform.call("manage_table", {"action": "register", "name": "daily"})
`,
		Name: "ingest", Identity: jane, AllowWrites: true,
	})

	require.NoError(t, err)
	require.False(t, outcome.Failed(), outcome.Err)
	assert.Equal(t, []string{"manage_resource", "manage_table", "manage_table"}, calls)
	require.Len(t, outcome.Result.Writes, 2)
	assert.Equal(t, "manage_resource action=create", outcome.Result.Writes[0].Call)
	assert.Equal(t, "manage_table action=register", outcome.Result.Writes[1].Call)
}

// TestRun_ReadsAreNotRefused keeps the barrier from making a draft useless: the
// read half of the surface, and a proxied tool its upstream declares read-only,
// both go through.
func TestRun_ReadsAreNotRefused(t *testing.T) {
	var calls []string
	outcome, err := New(writingServer(t, &calls), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: `
platform.call("manage_table", {"action": "list"})
platform.call("vendor__list_contacts", {})
`,
		Name: "reader", Identity: jane,
	})

	require.NoError(t, err)
	require.False(t, outcome.Failed(), outcome.Err)
	assert.Equal(t, []string{"manage_table", "vendor__list_contacts"}, calls)
	assert.Empty(t, outcome.Result.Writes)
}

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

// TestNew_TheClassifierReachesTheBarrier is the wiring both composition roots
// use: the toolkits they hand over are what the draft's barrier classifies with, so
// a read addressed by operation id goes through instead of being refused.
func TestNew_TheClassifierReachesTheBarrier(t *testing.T) {
	reg := registry.NewRegistry()
	gateway := &methodToolkit{method: "GET", ok: true}
	require.NoError(t, reg.Register(gateway))

	var calls []string
	server := writingServer(t, &calls)
	mcp.AddTool(server, &mcp.Tool{Name: "api_invoke_endpoint"},
		func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
			calls = append(calls, "api_invoke_endpoint")
			return &mcp.CallToolResult{}, map[string]any{"status": 200}, nil
		})

	outcome, err := New(server, nil, livewrite.Classifier(reg, nil)).Run(context.Background(), Request{
		Source:   `platform.call("api_invoke_endpoint", {"connection": "crm", "operation_id": "listContacts"})`,
		Name:     "pull",
		Identity: jane,
	})

	require.NoError(t, err)
	require.False(t, outcome.Failed(), outcome.Err)
	assert.Equal(t, []string{"api_invoke_endpoint"}, calls)
	assert.Equal(t, []string{"listContacts"}, gateway.asked)
}

// appdbNamed is an application database nothing is ever run on.
type appdbNamed struct{ scriptsession.AppDBRunner }

// A draft's session persists nothing unless the draft may write (#2949).
func TestRun_TheSessionOfARehearsalPersistsNothing(t *testing.T) {
	var rehearsal []bool
	scriptsession.InstallAppDB(scriptsession.AppDB{
		Runner: func() scriptsession.AppDBRunner { return appdbNamed{} },
		Authorize: func(ctx context.Context, _ string) (string, error) {
			rehearsal = append(rehearsal, scriptsession.NoWrites(ctx))
			return "", errors.New("no")
		},
	})
	t.Cleanup(func() { scriptsession.InstallAppDB(scriptsession.AppDB{}) })
	var calls []string
	for _, allow := range []bool{false, true} {
		_, err := New(writingServer(t, &calls), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
			Source: `platform.transaction("shop", lambda tx: tx.query("SELECT 1"))`, Name: "x", Identity: jane, AllowWrites: allow,
		})
		require.NoError(t, err)
	}
	assert.Equal(t, []bool{true, false}, rehearsal)
}

// A Runner given no classifier refuses every draft rather than judge its calls
// with nothing (#3070).
func TestRun_RefusesWithoutAClassifier(t *testing.T) {
	var calls []string
	for _, allow := range []bool{false, true} {
		_, err := New(writingServer(t, &calls), nil, nil).Run(context.Background(), Request{
			Source: `platform.call("manage_table", {"action": "list"})`, Name: "x", Identity: jane, AllowWrites: allow,
		})
		require.ErrorContains(t, err, "no classifier")
	}
	assert.Empty(t, calls)
}

// The person drafting reads which POST an administrator could mark (#3182);
// the failure itself, which the records of a run keep, and a background
// draft's kept report do not name it.
func TestReport_ARefusedPostNamesTheOperationToMark(t *testing.T) {
	var calls []string
	draft := func(method string) *Outcome {
		outcome, err := New(writingServer(t, &calls), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
			Source: `platform.call("api_invoke_endpoint", {"connection": "billing", "method": "` + method + `", "path": "/invoices/search"})`,
			Name:   "search", Identity: jane,
		})
		require.NoError(t, err)
		require.True(t, outcome.Failed())
		assert.NotContains(t, outcome.Err.Error(), toolwrite.ReadOnlyMark)
		return outcome
	}
	post := draft("POST")
	shown := func(o *Outcome) string { s, _ := Report(unsaved, o)["error"].(string); return s }
	assert.Contains(t, shown(post), "api_invoke_endpoint POST persists outside this run")
	assert.Contains(t, shown(post), toolwrite.ReadOnlyMark+` The operation to mark is POST /invoices/search on connection "billing".`)
	post.Stored = true
	assert.Contains(t, shown(post), toolwrite.ReadOnlyMark)
	assert.NotContains(t, shown(post), "/invoices/search")

	put := draft("PUT")
	assert.Equal(t, put.Err.Error(), shown(put))
}

// unsaved is a script not saved yet.
var unsaved = &script.Script{Name: "search"}
