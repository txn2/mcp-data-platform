package personaaccess

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// What a rule is said to do is what the decision on a call makes of it.
func TestWhatEachRuleDoes(t *testing.T) {
	reg := persona.NewRegistry()
	p := &persona.Persona{
		Name:        "analyst",
		Tools:       persona.ToolRules{Allow: []string{"trino_*", "trino_query", "s3_*", "gone"}, Deny: []string{"trino_execute"}},
		Connections: persona.ConnectionRules{Allow: []string{"shop"}, Deny: []string{"warehouse"}},
		APIRoutes: []persona.APIRouteRule{
			{Connection: "shop", Methods: []string{"GET"}, Paths: []string{"/orders/10482"}, Action: persona.ActionAllow},
			{Connection: "shop", Methods: []string{"GET"}, Paths: []string{"/orders/*"}, Action: persona.ActionAllow},
			{Connection: "crm", Methods: []string{"GET"}, Paths: []string{"/**"}, Action: persona.ActionAllow},
		},
	}
	require.NoError(t, reg.Register(p))
	inv := Inventory{
		Tools:       []Tool{{Name: "trino_query"}, {Name: "trino_execute"}, {Name: "s3_list"}},
		Connections: []Connection{{Name: "shop", Kind: kindAPI}, {Name: "warehouse", Kind: "trino"}, {Name: "crm", Kind: kindAPI}},
		Operations:  []Operation{{Connection: "shop", Method: "GET", Path: "/orders/{id}"}, {Connection: "crm", Method: "GET", Path: "/leads"}},
	}
	got := evaluateRules(persona.NewToolFilter(reg), p, inv)

	assert.Equal(t, []int{2, 1, 1, 0}, counts(got.AllowTools))
	assert.Equal(t, 1, got.AllowTools[0].Decides, "the denied tool is decided by the rule that denies")
	assert.Equal(t, "trino_*", got.AllowTools[1].CoveredBy)
	assert.Empty(t, got.AllowTools[2].CoveredBy)
	assert.Equal(t, 1, got.DenyTools[0].Decides)
	assert.Equal(t, 1, got.AllowConnections[0].Decides)
	assert.Equal(t, 1, got.APIRoutes[0].SingleCalls, "one call of the operation, not all of it")
	assert.Zero(t, got.APIRoutes[0].Count)
	assert.Equal(t, 1, got.APIRoutes[1].Decides)
	assert.Zero(t, got.APIRoutes[2].Connections, "a connection the persona does not reach")
	assert.Zero(t, got.APIRoutes[2].Count)
}

func counts(uses []RuleUse) []int {
	out := make([]int, 0, len(uses))
	for _, u := range uses {
		out = append(out, u.Count)
	}
	return out
}
