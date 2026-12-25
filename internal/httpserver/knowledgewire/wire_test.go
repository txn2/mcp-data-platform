package knowledgewire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// A search of knowledge shows files of the libraries the caller opens, and of
// none when nobody can say which these are.
func TestOpensOf(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	dana := resource.BuildClaims("sub-dana", "dana@example.com", "analyst", []string{"analyst"}, false)
	of := func(c *resource.Claims, err error) Shared {
		return Shared{Claims: func(*http.Request) (*resource.Claims, error) { return c, err }}
	}
	opens := of(&dana, nil).opensOf(r)
	require.NotNil(t, opens)
	assert.True(t, opens(string(resource.ScopeGlobal), ""))
	assert.True(t, opens(string(resource.ScopeUser), "sub-dana"))
	assert.False(t, opens(string(resource.ScopeUser), "someone-else"))
	assert.False(t, opens(string(resource.ScopePersona), "finance"))
	assert.Nil(t, of(&dana, errors.New("down")).opensOf(r))
	assert.Nil(t, of(nil, nil).opensOf(r))
}

func deployment(t *testing.T, more ...platform.Option) *platform.Platform {
	t.Helper()
	p, err := platform.New(append([]platform.Option{platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	})}, more...)...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestWire_NothingWithoutADatabase(t *testing.T) {
	deps := &portal.Deps{}
	Wire(deps, deployment(t), Shared{}, nil)
	Wire(deps, nil, Shared{}, nil)
	assert.Empty(t, deps.Mounts, "a page over no database would answer with errors")
}

// counts is an engine that knows how many rows a table has, or does not.
type counts struct {
	query.Provider
	rows map[string]int64
}

func (counts) Name() string { return "counts" }
func (counts) Close() error { return nil }

func (c counts) GetTableAvailability(_ context.Context, urn string) (*query.TableAvailability, error) {
	n, ok := c.rows[urn]
	if !ok {
		return &query.TableAvailability{Available: true}, nil
	}
	return &query.TableAvailability{Available: true, EstimatedRows: &n}, nil
}

// reviewer is the tool that reviews insights.
type reviewer struct {
	registry.Toolkit
	tell func(context.Context, knowledgekit.DecidedInsight)
}

func (*reviewer) Kind() string { return "knowledge" }

func (*reviewer) Name() string { return "knowledge" }

func (*reviewer) Connection() string { return "" }

func (*reviewer) Tools() []string { return nil }

func (*reviewer) RegisterTools(*mcp.Server) {}

func (*reviewer) SetSemanticProvider(semantic.Provider) {}

func (*reviewer) SetQueryProvider(query.Provider) {}

func (*reviewer) Close() error { return nil }

func (r *reviewer) SetDecided(tell func(context.Context, knowledgekit.DecidedInsight)) { r.tell = tell }

func (*reviewer) InsightPages(_ context.Context, id string) (*knowledgekit.CandidateReview, error) {
	return nil, errors.New("asked for " + id)
}

func TestInsightRoutes(t *testing.T) {
	const orders, gone, unknown = "mcp:dataset:(trino,sales,hive.shop.orders)", "mcp:dataset:(trino,sales,hive.shop.gone)", "mcp:dataset:(trino,sales,hive.shop.view)"
	tool, reg := &reviewer{}, registry.NewRegistry()
	require.NoError(t, reg.Register(tool))
	p := deployment(t, platform.WithToolkitRegistry(reg), platform.WithQueryProvider(counts{rows: map[string]int64{orders: 1200, gone: -1}}))
	deps := &portal.Deps{}

	quiet := insightRoutes(deps, p, &records.Changer{}, nil)
	assert.Equal(t, map[string]int64{orders: 1200}, quiet.Counted(t.Context(), []string{orders, gone, unknown}),
		"a number nobody knows is left out, not shown as none")
	_, err := quiet.Related(t.Context(), "in_7")
	require.EqualError(t, err, "asked for in_7", "the pages an insight is about are those of the tool")
	assert.Nil(t, quiet.Tell)
	assert.Nil(t, tool.tell, "a platform without messages tells nobody")
	assert.Nil(t, quiet.Pages)

	told := insightRoutes(deps, p, &records.Changer{}, &notifydelivery.Handle{})
	assert.NotNil(t, told.Tell)
	assert.NotNil(t, told.Withdraw)
	require.NotNil(t, tool.tell, "a decision made with the tool is told like one of the page")
	assert.NotPanics(t, func() {
		tool.tell(t.Context(), knowledgekit.DecidedInsight{Status: "approved", By: "dana@example.com", Insight: knowledgekit.Insight{CapturedBy: "dana@example.com"}})
	})
}
