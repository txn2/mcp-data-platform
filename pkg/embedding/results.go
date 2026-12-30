package embedding

import (
	"slices"

	"github.com/txn2/mcp-data-platform/internal/opranking"
)

// Results leaves out of found what is no result of query: what was found by its
// meaning alone and is not near enough to it. of answers whether an item was,
// and its score. A surface that asks one store itself, and not the search across
// sources, passes what it got through here, so both have the same results
// (#3717).
func Results[T any](query string, found []T, of func(*T) (meaningOnly bool, score float64)) []T {
	return slices.DeleteFunc(found, func(item T) bool {
		meaningOnly, score := of(&item)
		return meaningOnly && !opranking.Near(query, score)
	})
}
