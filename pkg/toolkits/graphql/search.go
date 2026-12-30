package graphql

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/opranking"
)

// RankedConnectionOperation is one operation matched by
// SearchOperations, tagged with the connection it belongs to and its
// score under the ranking that produced it. The score is comparable
// within a connection; across connections it is best-effort, because an
// indexed connection scores by cosine while one that fell back to
// lexical scores positionally.
type RankedConnectionOperation struct {
	Connection string
	Operation  gqlschema.Operation
	Score      float64
}

// SearchOperations ranks operations across every connection on this
// toolkit against a free-form query, returning up to perConnLimit per
// connection. It is the federation seam behind the universal search
// tool's endpoints group: the same ranking graphql_discover exposes,
// aggregated across connections instead of scoped to one.
//
// Per-connection route policy is applied first, so a federated search
// never surfaces an operation a scoped graphql_discover call would have
// hidden.
//
// queryVec is the query's embedding, which the search has already computed for
// every source (#3684); empty ranks by words alone. Connections are read in
// name order, so two equal searches give the same operations in the same order.
func (t *Toolkit) SearchOperations(ctx context.Context, query string, queryVec []float32, perConnLimit int) []RankedConnectionOperation {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	if perConnLimit <= 0 {
		perConnLimit = defaultDiscoverLimit
	}
	t.mu.RLock()
	policy := t.routePolicy
	conns := make([]*conn, 0, len(t.connections))
	for _, name := range slices.Sorted(maps.Keys(t.connections)) {
		conns = append(conns, t.connections[name])
	}
	t.mu.RUnlock()

	var out []RankedConnectionOperation
	var byWords []string
	for _, c := range conns {
		if len(queryVec) > 0 && errors.Is(embeddingsReady(c), errEmbeddingsNotIndexed) {
			byWords = append(byWords, c.cfg.ConnectionName)
		}
		out = append(out, searchConn(ctx, policy, c, searchFor{query: query, vec: queryVec, limit: perConnLimit})...)
	}
	opranking.LogByWords(ctx, "graphql", byWords)
	return out
}

// searchFor is a search as each connection is given it: its words, their
// embedding (empty for none) and how many operations it takes from each.
type searchFor struct {
	query string
	vec   []float32
	limit int
}

// searchConn ranks one connection's policy-visible operations. It
// always emits a score — positional when the semantic path is
// unavailable — so the aggregate carries a relevance signal into the
// search allocator.
func searchConn(ctx context.Context, policy RoutePolicy, c *conn, q searchFor) []RankedConnectionOperation {
	c.schemaMu.RLock()
	ops := c.operations
	c.schemaMu.RUnlock()
	visible := filterByRoutePolicy(ctx, policy, c.cfg.ConnectionName, ops)
	if len(visible) == 0 {
		return nil
	}
	byID, cands := candidates(c, visible)
	if len(q.vec) == 0 || embeddingsReady(c) != nil {
		return tag(c.cfg.ConnectionName, resolve(byID, opranking.Filter(cands, q.query, q.limit)))
	}
	scored := slices.DeleteFunc(opranking.Score(cands, q.query, q.vec, opranking.ModeHybrid), func(s opranking.Scored) bool {
		return !s.Lexical && !opranking.Near(q.query, s.Score)
	})
	if q.limit > 0 && len(scored) > q.limit {
		scored = scored[:q.limit]
	}
	return tag(c.cfg.ConnectionName, resolve(byID, scored))
}

// tag attaches the connection name to each scored operation.
func tag(connection string, scored []scoredOperation) []RankedConnectionOperation {
	out := make([]RankedConnectionOperation, 0, len(scored))
	for _, s := range scored {
		out = append(out, RankedConnectionOperation{
			Connection: connection, Operation: s.op, Score: s.score,
		})
	}
	return out
}
