package middleware_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// perTableProvider answers each table's context with the table's whole name
// as its description, and records the names it was asked for.
type perTableProvider struct {
	mockSemanticProvider
	mu    sync.Mutex
	asked []string
}

func (p *perTableProvider) GetTableContext(_ context.Context, t semantic.TableIdentifier) (*semantic.TableContext, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, t.String())
	return &semantic.TableContext{Description: t.String(), Tags: []string{"curated"}}, nil
}

// newPerTableDedupServer is a trino_query tool behind the real tool-call,
// audit and enrichment middleware, with session dedup in reference mode and
// the connection's default namespace warehouse.public.
func newPerTableDedupServer(provider semantic.Provider, store *testAuditStore) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "test-dedup-3018", Version: "v0.0.1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        chainTestTrinoQuery,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"sql":{"type":"string"}}}`),
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "rows"}}}, nil
	})
	server.AddReceivingMiddleware(middleware.MCPSemanticEnrichmentMiddleware(provider, nil, middleware.EnrichmentConfig{
		EnrichTrinoResults: true,
		SessionCache:       middleware.NewSessionEnrichmentCache(5*time.Minute, 30*time.Minute),
		DedupMode:          middleware.DedupModeReference,
		TableNamespace: func(connection string) (string, string, bool) {
			return "warehouse", "public", connection == chainTestProdTrino
		},
	}, nil))
	server.AddReceivingMiddleware(middleware.MCPAuditMiddleware(store))
	server.AddReceivingMiddleware(middleware.MCPToolCallMiddleware(
		&testAuthenticator{userInfo: &middleware.UserInfo{UserID: "u-3018", Email: "u@example.com", Roles: []string{chainTestAnalyst}}},
		&testAuthorizer{persona: chainTestAnalyst},
		&testToolkitLookup{tools: map[string]struct{ kind, name, conn string }{
			chainTestTrinoQuery: {kind: chainTestTrino, name: chainTestProd, conn: chainTestProdTrino},
		}},
		middleware.ToolCallConfig{Transport: chainTestStdio, AdminPersona: "admin"},
	))
	return server
}

// waitForEventCount polls the audit store, to a bound, for n events.
func waitForEventCount(t *testing.T, store *testAuditStore, n int) []middleware.AuditEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if events := store.Events(); len(events) >= n {
			return events
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("audit store holds %d events, want %d", len(store.Events()), n)
	return nil
}

// runStatement runs one statement through the chain.
func runStatement(t *testing.T, session *mcp.ClientSession, sql string) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: chainTestTrinoQuery, Arguments: map[string]any{"sql": sql}})
	if err != nil || res.IsError {
		t.Fatalf("calling trino_query: %v %v", err, res)
	}
	return res
}

// referenceTables is the tables a result's metadata_reference names, nil
// when it carries none.
func referenceTables(t *testing.T, res *mcp.CallToolResult) []any {
	t.Helper()
	m, ok := findContentWithKey(t, res, chainTestMetadataRef)
	if !ok {
		return nil
	}
	ref, _ := m[chainTestMetadataRef].(map[string]any)
	tables, _ := ref["tables"].([]any)
	return tables
}

// assertFullContextFor asserts a result carries full context for table
// alone.
func assertFullContextFor(t *testing.T, call string, res *mcp.CallToolResult, table string) {
	t.Helper()
	sc, ok := findContentWithKey(t, res, chainTestSemanticCtx)
	if !ok {
		t.Errorf("%s: no full context; want %s's", call, table)
		return
	}
	full, _ := sc[chainTestSemanticCtx].(map[string]any)
	if desc := full["description"]; desc != table {
		t.Errorf("%s: full context for %v, want %s", call, desc, table)
	}
}

// assertReferenceNames asserts a result's metadata_reference names want
// alone, or that it carries none when want is empty.
func assertReferenceNames(t *testing.T, call string, res *mcp.CallToolResult, want ...string) {
	t.Helper()
	got := referenceTables(t, res)
	if len(got) != len(want) {
		t.Errorf("%s: reference names %v, want %v", call, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: reference names %v, want %v", call, got, want)
		}
	}
}

// eventFor is the audit event of the call that ran sql.
func eventFor(t *testing.T, events []middleware.AuditEvent, sql string) middleware.AuditEvent {
	t.Helper()
	for _, e := range events {
		if e.Parameters["sql"] == sql {
			return e
		}
	}
	t.Fatalf("no audit event for %q", sql)
	return middleware.AuditEvent{}
}

const (
	perTableFirst  = "SELECT * FROM orders"
	perTableJoin   = "SELECT * FROM orders o JOIN customers c ON o.customer_id = c.id"
	perTableWhole  = "SELECT * FROM warehouse.public.orders"
	perTableOrders = "warehouse.public.orders"
)

// TestMiddlewareChain_SessionDedup_PerTable proves through the real chain
// that dedup is per table and keyed by the fully qualified name (#3018): a
// join of a sent table and a new one carries full context for the new one
// and a reference for the other, and the table named with its catalog and
// schema is the same key as the bare name.
func TestMiddlewareChain_SessionDedup_PerTable(t *testing.T) {
	store := &testAuditStore{}
	session, err := connectClientServer(context.Background(), newPerTableDedupServer(&perTableProvider{}, store))
	if err != nil {
		t.Fatalf(chainTestConnecting, err)
	}
	defer func() { _ = session.Close() }()

	first := runStatement(t, session, perTableFirst)
	assertFullContextFor(t, "call 1", first, perTableOrders)
	assertReferenceNames(t, "call 1", first)

	second := runStatement(t, session, perTableJoin)
	assertFullContextFor(t, "call 2", second, "warehouse.public.customers")
	assertReferenceNames(t, "call 2", second, perTableOrders)

	third := runStatement(t, session, perTableWhole)
	if _, ok := findContentWithKey(t, third, chainTestSemanticCtx); ok {
		t.Error("call 3: full context re-sent for orders named by its whole name")
	}
	assertReferenceNames(t, "call 3", third, perTableOrders)

	assertPerTableAudit(t, waitForEventCount(t, store, 3))
}

// assertPerTableAudit asserts the audit rows of the three calls: the join's
// full count covers the new table alone, and the third call is a reference.
func assertPerTableAudit(t *testing.T, events []middleware.AuditEvent) {
	t.Helper()
	one, two, three := eventFor(t, events, perTableFirst), eventFor(t, events, perTableJoin), eventFor(t, events, perTableWhole)
	if two.EnrichmentMode != "full" || two.EnrichmentTokensFull <= 0 || two.EnrichmentTokensDedup <= 0 {
		t.Errorf("call 2 audit: mode %q full %d dedup %d; want full context plus a reference", two.EnrichmentMode, two.EnrichmentTokensFull, two.EnrichmentTokensDedup)
	}
	// One table's full context each: call 2's full count is customers'
	// alone, the size of call 1's for orders, not the two tables'.
	if diff := two.EnrichmentTokensFull - one.EnrichmentTokensFull; diff > 2 || diff < -2 {
		t.Errorf("call 2 full tokens %d vs call 1 %d; want one table's worth", two.EnrichmentTokensFull, one.EnrichmentTokensFull)
	}
	// A deduped call reports as its full count what the context it left out
	// cost when it was sent: orders' tokens from call 1.
	if three.EnrichmentMode != string(middleware.DedupModeReference) || three.EnrichmentTokensFull != one.EnrichmentTokensFull {
		t.Errorf("call 3 audit: mode %q full %d, want reference with orders' %d", three.EnrichmentMode, three.EnrichmentTokensFull, one.EnrichmentTokensFull)
	}
}
