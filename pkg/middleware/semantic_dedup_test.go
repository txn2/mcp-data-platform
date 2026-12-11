package middleware

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/sqltables"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// namespaceOf answers catalog and schema for any connection.
func namespaceOf(catalog, schema string, ok bool) func(string) (string, string, bool) {
	return func(string) (string, string, bool) { return catalog, schema, ok }
}

func TestQualify(t *testing.T) {
	t.Parallel()
	refs := []sqltables.Ref{
		{Table: "orders", FullPath: "orders"},
		{Schema: "sales", Table: "deals", FullPath: "sales.deals"},
		{Catalog: "lake", Schema: "raw", Table: "events", FullPath: "lake.raw.events"},
	}
	paths := func(rs []sqltables.Ref) string {
		out := make([]string, 0, len(rs))
		for _, r := range rs {
			out = append(out, r.FullPath)
		}
		return strings.Join(out, ",")
	}
	for _, tc := range []struct {
		name string
		ns   func(string) (string, string, bool)
		want string
	}{
		{"no resolver", nil, "orders,sales.deals,lake.raw.events"},
		{"unknown connection", namespaceOf("w", "p", false), "orders,sales.deals,lake.raw.events"},
		{"no default catalog", namespaceOf("", "p", true), "orders,sales.deals,lake.raw.events"},
		{"catalog and schema", namespaceOf("w", "p", true), "w.p.orders,w.sales.deals,lake.raw.events"},
		{"catalog only", namespaceOf("w", "", true), "orders,w.sales.deals,lake.raw.events"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &semanticEnricher{cfg: EnrichmentConfig{TableNamespace: tc.ns}}
			if got := paths(e.qualify(refs, &PlatformContext{Connection: "c"})); got != tc.want {
				t.Errorf("qualify = %s, want %s", got, tc.want)
			}
		})
	}
}

// The resolver is asked for the call's connection, the default one when
// there is no platform context.
func TestQualifyAsksForTheCallsConnection(t *testing.T) {
	t.Parallel()
	var asked []string
	e := &semanticEnricher{cfg: EnrichmentConfig{TableNamespace: func(c string) (string, string, bool) {
		asked = append(asked, c)
		return "w", "p", true
	}}}
	e.qualify([]sqltables.Ref{{Table: "t", FullPath: "t"}}, &PlatformContext{Connection: "prod"})
	e.qualify([]sqltables.Ref{{Table: "t", FullPath: "t"}}, nil)
	if strings.Join(asked, "|") != "prod|" {
		t.Errorf("asked %q, want prod then the default", asked)
	}
}

// A statement naming a table twice, in two cases, is one key.
func TestRequestTablesOnceEach(t *testing.T) {
	t.Parallel()
	args, _ := json.Marshal(map[string]any{"sql": "SELECT * FROM Orders a JOIN w.p.orders b ON a.id = b.id"})
	e := &semanticEnricher{cfg: EnrichmentConfig{TableNamespace: namespaceOf("w", "p", true)}}
	got := keysOf(e.requestTables(mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: args}}, &PlatformContext{}))
	if len(got) != 1 || got[0] != "w.p.orders" {
		t.Errorf("keys = %v, want [w.p.orders]", got)
	}
}

func TestMarkSentSharesTokens(t *testing.T) {
	t.Parallel()
	cache := NewSessionEnrichmentCache(time.Minute, time.Hour)
	markSent(cache, "s", []string{"a", "b", "c"}, 100)
	if a, b, c := cache.GetTokenCount("s", "a"), cache.GetTokenCount("s", "b"), cache.GetTokenCount("s", "c"); a != 34 || b != 33 || c != 33 {
		t.Errorf("shares = %d %d %d, want 34 33 33", a, b, c)
	}
}

// A describe naming a bare table is enriched by its whole name.
func TestDescribeIsQualified(t *testing.T) {
	t.Parallel()
	var asked semantic.TableIdentifier
	e := &semanticEnricher{
		semanticProvider: &mockSemanticProvider{getTableContextFunc: func(_ context.Context, id semantic.TableIdentifier) (*semantic.TableContext, error) {
			asked = id
			return &semantic.TableContext{Description: "d"}, nil
		}},
		cfg: EnrichmentConfig{EnrichTrinoResults: true, TableNamespace: namespaceOf("w", "p", true)},
	}
	args, _ := json.Marshal(map[string]any{"table": "orders"})
	_, err := e.enrich(context.Background(), NewToolResultText("x"), mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: args}}, &PlatformContext{ToolkitKind: semTestTrino})
	if err != nil {
		t.Fatal(err)
	}
	if asked.String() != "w.p.orders" {
		t.Errorf("provider asked for %q, want w.p.orders", asked.String())
	}
}

// In summary mode a join of a sent table and a new one carries full
// context for the new one and the compact view for the other.
func TestMixedEnrichmentSummaryMode(t *testing.T) {
	t.Parallel()
	e := &semanticEnricher{
		semanticProvider: &mockSemanticProvider{getTableContextFunc: func(_ context.Context, id semantic.TableIdentifier) (*semantic.TableContext, error) {
			return &semantic.TableContext{Description: id.String()}, nil
		}},
		cfg: EnrichmentConfig{
			EnrichTrinoResults: true, DedupMode: DedupModeSummary,
			SessionCache: NewSessionEnrichmentCache(time.Minute, time.Hour), TableNamespace: namespaceOf("w", "p", true),
		},
	}
	call := func(sql string) (*mcp.CallToolResult, *PlatformContext) {
		args, _ := json.Marshal(map[string]any{"sql": sql})
		pc := &PlatformContext{ToolkitKind: semTestTrino, SessionID: semTestSession1}
		res, err := e.enrich(context.Background(), NewToolResultText("rows"), mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: args}}, pc)
		if err != nil {
			t.Fatal(err)
		}
		return res, pc
	}
	call("SELECT * FROM orders")
	res, pc := call("SELECT * FROM orders JOIN customers ON orders.cid = customers.id")
	var text strings.Builder
	for _, c := range res.Content[1:] {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			t.Fatalf("content %T is not text", c)
		}
		_, _ = text.WriteString(tc.Text)
	}
	if !strings.Contains(text.String(), `"compact_context"`) || !strings.Contains(text.String(), "w.p.customers") {
		t.Errorf("content = %s; want full context for customers and the compact view of orders", text.String())
	}
	if pc.EnrichmentMode != enrichmentModeFull || pc.EnrichmentTokensFull <= 0 || pc.EnrichmentTokensDedup <= 0 {
		t.Errorf("pc = %+v", pc)
	}
}
