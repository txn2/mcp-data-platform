package sources

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

type oneRule struct{ enrichment.Store }

func (oneRule) List(context.Context, string, string, bool) ([]enrichment.Rule, error) {
	return []enrichment.Rule{{
		ID: "r", ConnectionName: "crm", ToolName: "crm__get", Enabled: true,
		EnrichAction:  enrichment.Action{Source: "seen", Operation: "look", Parameters: map[string]any{"who": "$.user.email"}},
		MergeStrategy: enrichment.Merge{Kind: enrichment.MergePath, Path: "extra"},
	}}, nil
}

type seen struct{ who any }

func (*seen) Name() string         { return "seen" }
func (*seen) Operations() []string { return []string{"look"} }
func (s *seen) Execute(_ context.Context, _ string, params map[string]any) (any, error) {
	s.who = params["who"]
	return "x", nil
}

// TestACallsRuleSeesItsCaller (#3466): the person whose call it is reaches the
// lookup, and a call that belongs to nobody carries no one.
func TestACallsRuleSeesItsCaller(t *testing.T) {
	source, reg := &seen{}, enrichment.NewSourceRegistry()
	reg.Register(source)
	engine := enrichment.NewEngine(oneRule{}, reg)
	engine.SetCaller(Caller)

	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserID: "u-1", UserEmail: "lee@example.com"})
	res := engine.Apply(ctx, enrichment.CallContext{Connection: "crm", ToolName: "crm__get"}, map[string]any{})
	require.Empty(t, res.Warnings)
	assert.Equal(t, "lee@example.com", source.who)

	source.who = nil
	engine.Apply(context.Background(), enrichment.CallContext{Connection: "crm", ToolName: "crm__get"}, map[string]any{})
	assert.NotEqual(t, "lee@example.com", source.who)
}
