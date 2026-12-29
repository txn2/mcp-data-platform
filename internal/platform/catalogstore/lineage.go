package catalogstore

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

const markRemoved = `
UPDATE catalog_entities SET removed_at = NOW(), updated_at = NOW()
WHERE kind = 'dataset' AND connection_kind = $1 AND connection_name = $2
  AND dataset_type = ANY($3) AND removed_at IS NULL AND NOT (reference = ANY($4))
  AND NOT (path = ANY($5) OR path LIKE ANY($6))`

// MarkRemoved marks the datasets of the given types on a connection that a
// scan did not see, leaving every dataset under a path prefix it could not
// read.
func (s *Store) MarkRemoved(ctx context.Context, r catalog.Removal) (int, error) {
	typeNames := make([]string, len(r.Types))
	for i, t := range r.Types {
		typeNames[i] = string(t)
	}
	keep := nonNil(r.Keep)
	unread := nonNil(r.Unread)
	under := make([]string, len(unread))
	for i, p := range unread {
		under[i] = likeEscaper.Replace(p) + ".%"
	}
	res, err := s.db.ExecContext(ctx, markRemoved, r.ConnectionKind, r.Connection, pq.Array(typeNames), pq.Array(keep),
		pq.Array(unread), pq.Array(under))
	if err != nil {
		return 0, fmt.Errorf("marking removed datasets: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting removed datasets: %w", err)
	}
	return int(n), nil
}

// nonNil returns an empty list for nil, so the database is handed an empty
// array rather than NULL, which ANY would never match.
func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

const markDatasetRemoved = `
UPDATE catalog_entities SET removed_at = NOW(), updated_at = NOW()
WHERE kind = 'dataset' AND reference = $1 AND removed_at IS NULL`

// MarkDatasetRemoved marks one dataset removed.
func (s *Store) MarkDatasetRemoved(ctx context.Context, ref catalog.Ref) error {
	if _, err := s.db.ExecContext(ctx, markDatasetRemoved, ref.String()); err != nil {
		return fmt.Errorf("marking %s removed: %w", ref, err)
	}
	return nil
}

const insertEdge = `
INSERT INTO catalog_lineage (source_ref, target_ref, writer_kind, writer_ref, written_by, written_at)
VALUES ($1, $2, $3, $4, $5, NOW())
ON CONFLICT (source_ref, target_ref, writer_kind, writer_ref) DO UPDATE SET
    written_by = EXCLUDED.written_by, written_at = EXCLUDED.written_at`

// replaceEdge records a statement in the place of the ones that wrote the same
// edge before it. Each statement is a writer of its own, so keeping them all
// would add a row to every edge each time a table is rebuilt (#3686).
const replaceEdge = `
WITH earlier AS (
    DELETE FROM catalog_lineage WHERE source_ref = $1 AND target_ref = $2 AND writer_kind = $3 AND writer_ref <> $4
)` + insertEdge

// holdEdges makes the statements that write an edge take turns until each has
// committed. Without it they do not see each other's rows, so an edge keeps
// several, and the next two statements delete those in different orders and
// each waits for the other. The locks are taken in one order.
const holdEdges = `
SELECT pg_advisory_xact_lock(k) FROM (
    SELECT DISTINCT hashtextextended('lineage:' || e, 0) AS k FROM unnest($1::text[]) e ORDER BY k
) held`

// AddEdges records lineage edges in one transaction. An edge from a dataset
// to itself says nothing and is skipped.
func (s *Store) AddEdges(ctx context.Context, edges []catalog.Edge) error {
	// In one order, so that two statements over the same tables cannot each
	// hold a row the other waits for.
	edges = slices.Clone(edges)
	slices.SortFunc(edges, func(a, b catalog.Edge) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Target, b.Target))
	})
	var replaced []string
	for _, e := range edges {
		if e.WriterKind == catalog.WriterSQL && e.Source != e.Target {
			replaced = append(replaced, e.Source+" -> "+e.Target)
		}
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if len(replaced) > 0 {
			if _, err := tx.ExecContext(ctx, holdEdges, pq.Array(replaced)); err != nil {
				return fmt.Errorf("holding the edges of a statement: %w", err)
			}
		}
		for _, e := range edges {
			if e.Source == e.Target {
				continue
			}
			query := insertEdge
			if e.WriterKind == catalog.WriterSQL {
				query = replaceEdge
			}
			if _, err := tx.ExecContext(ctx, query,
				e.Source, e.Target, string(e.WriterKind), e.WriterRef, e.WrittenBy); err != nil {
				return fmt.Errorf("recording edge %s -> %s: %w", e.Source, e.Target, err)
			}
		}
		return nil
	})
}
