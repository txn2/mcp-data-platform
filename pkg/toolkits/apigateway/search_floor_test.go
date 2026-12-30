package apigateway

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A search across connections leaves out the operations that neither hold its
// words nor come near it in meaning (#3717).
func TestSearchConnLeavesOutWhatIsTooFar(t *testing.T) {
	op := func(id string) OperationSummary {
		return OperationSummary{OperationID: id, Method: "GET", Path: "/" + id}
	}
	c := &conn{
		operations: []OperationSummary{op("invoices"), op("weather"), op("refunds")},
		embedVectors: map[embedKey][]float32{
			{OperationID: "invoices"}: {1, 0},
			{OperationID: "weather"}:  {0, 1},
			{OperationID: "refunds"}:  {0, 1},
		},
	}
	found := func(query string) []string {
		hits := searchConn(t.Context(), nil, c, searchFor{query: query, vec: []float32{1, 0}, limit: 10})
		out := make([]string, 0, len(hits))
		for _, r := range hits {
			out = append(out, r.Operation.OperationID)
		}
		return out
	}
	assert.Equal(t, []string{"invoices"}, found("what a client owes"))
	assert.ElementsMatch(t, []string{"invoices", "refunds"}, found("refunds"), "the word is held, however far the meaning")
}
