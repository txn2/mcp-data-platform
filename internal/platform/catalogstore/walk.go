package catalogstore

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// maxWritersPerEdge is how many writers of one edge a walk returns, the latest
// ones. A file that many scripts write has one for each of them.
const maxWritersPerEdge = 20

// walkUpstream reads the edges that lead to $1 from up to $2 steps away, and
// walkDownstream the ones that lead from it.
//
// A dataset is visited once at each distance, whatever number of writers or
// ways lead to it, so the work grows with the rows of the edges and is not
// multiplied by them at every step (#3686). The writers are read last, for each
// edge its latest.
const (
	walkUpstream = `
WITH RECURSIVE reached (ref, depth) AS (
    SELECT $1::text, 0
  UNION
    SELECT l.source_ref, r.depth + 1 FROM catalog_lineage l JOIN reached r ON l.target_ref = r.ref WHERE r.depth < $2 - 1
), pairs AS (
    SELECT DISTINCT l.source_ref, l.target_ref
    FROM catalog_lineage l JOIN (SELECT DISTINCT ref FROM reached) r ON l.target_ref = r.ref
)` + walkWriters

	walkDownstream = `
WITH RECURSIVE reached (ref, depth) AS (
    SELECT $1::text, 0
  UNION
    SELECT l.target_ref, r.depth + 1 FROM catalog_lineage l JOIN reached r ON l.source_ref = r.ref WHERE r.depth < $2 - 1
), pairs AS (
    SELECT DISTINCT l.source_ref, l.target_ref
    FROM catalog_lineage l JOIN (SELECT DISTINCT ref FROM reached) r ON l.source_ref = r.ref
)` + walkWriters

	walkWriters = `
SELECT p.source_ref, p.target_ref, w.writer_kind, w.writer_ref, w.written_by, w.written_at
FROM pairs p CROSS JOIN LATERAL (
    SELECT writer_kind, writer_ref, written_by, written_at FROM catalog_lineage
    WHERE source_ref = p.source_ref AND target_ref = p.target_ref
    ORDER BY written_at DESC, writer_kind, writer_ref LIMIT $3
) w
ORDER BY p.source_ref, p.target_ref, w.writer_kind, w.writer_ref`
)

// Lineage walks the edges from ref in one direction. Each edge is reported at
// the shortest distance it can be reached from without passing the dataset at
// its far end, so a cycle is followed once around and no further.
func (s *Store) Lineage(ctx context.Context, ref string, direction catalog.Direction, maxDepth int) ([]catalog.Hop, error) {
	query := walkUpstream
	switch direction {
	case catalog.Upstream:
	case catalog.Downstream:
		query = walkDownstream
	default:
		return nil, fmt.Errorf("unknown lineage direction %q", direction)
	}
	maxDepth = max(maxDepth, 1)
	edges, err := s.walk(ctx, query, ref, maxDepth)
	if err != nil {
		return nil, err
	}
	return atDepth(edges, ref, direction, maxDepth), nil
}

func (s *Store) walk(ctx context.Context, query, ref string, maxDepth int) ([]catalog.Edge, error) {
	rows, err := s.db.QueryContext(ctx, query, ref, maxDepth, maxWritersPerEdge)
	if err != nil {
		return nil, fmt.Errorf("walking lineage: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []catalog.Edge
	for rows.Next() {
		var e catalog.Edge
		var kind string
		if err := rows.Scan(&e.Source, &e.Target, &kind, &e.WriterRef, &e.WrittenBy, &e.WrittenAt); err != nil {
			return nil, fmt.Errorf("scanning lineage: %w", err)
		}
		e.WriterKind = catalog.WriterKind(kind)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("walking lineage: %w", err)
	}
	return out, nil
}

// atDepth gives each edge its distance from start, leaving out the ones that
// are only reached through the dataset they lead to.
func atDepth(edges []catalog.Edge, start string, direction catalog.Direction, maxDepth int) []catalog.Hop {
	ends := func(e catalog.Edge) (near, far string) {
		if direction == catalog.Downstream {
			return e.Source, e.Target
		}
		return e.Target, e.Source
	}
	next := map[string][]string{}
	var last catalog.Edge
	for _, e := range edges {
		// The writers of one edge follow each other.
		if last.Source != e.Source || last.Target != e.Target {
			near, far := ends(e)
			next[near] = append(next[near], far)
		}
		last = e
	}
	depthOf := stepsTo(next, start, maxDepth)
	out := make([]catalog.Hop, 0, len(edges))
	for _, e := range edges {
		near, far := ends(e)
		if far == start {
			continue
		}
		if d, ok := depthOf(near, far); ok && d < maxDepth {
			out = append(out, catalog.Hop{Edge: e, Depth: d + 1})
		}
	}
	return out
}

// stepsTo answers how far near is from start on ways that do not pass far, false
// for a dataset only reached through it.
func stepsTo(next map[string][]string, start string, maxDepth int) func(near, far string) (int, bool) {
	direct := distances(next, start, "", maxDepth)
	avoiding := map[string]map[string]int{}
	return func(near, far string) (int, bool) {
		from := direct
		// The shortest way to near can only pass far when far is the closer one.
		if d, ok := direct[far]; ok && d < direct[near] {
			if avoiding[far] == nil {
				avoiding[far] = distances(next, start, far, maxDepth)
			}
			from = avoiding[far]
		}
		d, ok := from[near]
		return d, ok
	}
}

// distances is how many steps each dataset is from start, up to most of them,
// on ways that do not pass avoid.
func distances(next map[string][]string, start, avoid string, most int) map[string]int {
	found := map[string]int{start: 0}
	front := []string{start}
	for depth := 1; depth <= most && len(front) > 0; depth++ {
		var after []string
		for _, near := range front {
			for _, far := range next[near] {
				if _, seen := found[far]; seen || far == avoid {
					continue
				}
				found[far] = depth
				after = append(after, far)
			}
		}
		front = after
	}
	return found
}
