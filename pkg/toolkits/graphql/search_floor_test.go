package graphql

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
)

// A search across connections leaves out the operations that neither hold its
// words nor come near it in meaning (#3717).
func TestSearchConnLeavesOutWhatIsTooFar(t *testing.T) {
	c := &conn{
		operations: []gqlschema.Operation{{ID: "invoices", Path: []string{"invoices"}}, {ID: "weather", Path: []string{"weather"}}, {ID: "refunds", Path: []string{"refunds"}}},
		vectors:    map[string][]float32{"invoices": {1, 0}, "weather": {0, 1}, "refunds": {0, 1}},
	}
	found := func(query string) []string {
		hits := searchConn(t.Context(), nil, c, searchFor{query: query, vec: []float32{1, 0}, limit: 10})
		out := make([]string, 0, len(hits))
		for _, r := range hits {
			out = append(out, r.Operation.ID)
		}
		return out
	}
	assert.Equal(t, []string{"invoices"}, found("what a client owes"))
	assert.ElementsMatch(t, []string{"invoices", "refunds"}, found("refunds"), "the word is held, however far the meaning")
}
