// Package assetsources records the sources each asset was built from (#2505):
// the connection and table a statement read, the API operation or path a call
// addressed, the GraphQL fields a document invoked. They are derived from the
// provenance captures an asset carries and kept in portal_asset_sources, so a
// view filters assets by "built from warehouse.sales.orders" in one indexed
// lookup instead of reading every asset's provenance.
//
// A write records the sources of the captures it adds (Note); a pass over the
// assets whose sources were last derived from fewer captures than they hold
// fills in the rest (Backfill): the assets saved before this package existed,
// and any write whose note failed. Both insert idempotently, so running either
// twice changes nothing.
package assetsources

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/sqltables"
)

// Source is one thing an asset was built from.
type Source struct {
	// Connection is the named connection the call ran against.
	Connection string
	// Kind is the provenance kind: sql, api or graphql.
	Kind string
	// Target is what the call read, lowercased: catalog.schema.table as the
	// statement named it, an operation id or a path, a GraphQL field.
	Target string
}

// Derive is the distinct sources a set of captures names. A call of another
// kind, a statement naming no table and a document that does not parse name
// none.
func Derive(captures []portaldomain.ProvenanceCapture) []Source {
	seen := map[Source]bool{}
	var out []Source
	add := func(s Source) {
		s.Target = strings.ToLower(strings.TrimSpace(s.Target))
		if s.Target == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for i := range captures {
		for j := range captures[i].Calls {
			for _, s := range callSources(&captures[i].Calls[j]) {
				add(s)
			}
		}
	}
	return out
}

// callSources is what one captured call read.
func callSources(c *portaldomain.ProvenanceCall) []Source {
	conn := strings.TrimSpace(c.Connection)
	switch c.Kind {
	case portaldomain.ProvenanceKindSQL:
		refs := sqltables.Extract(c.Statement)
		out := make([]Source, 0, len(refs))
		for _, ref := range refs {
			out = append(out, Source{Connection: conn, Kind: c.Kind, Target: TableTarget(ref.Catalog, ref.Schema, ref.Table)})
		}
		return out
	case portaldomain.ProvenanceKindAPI:
		return []Source{
			{Connection: conn, Kind: c.Kind, Target: c.OperationID},
			{Connection: conn, Kind: c.Kind, Target: c.Path},
		}
	case portaldomain.ProvenanceKindGraphQL:
		doc, err := gqlschema.Parse(c.Statement, "")
		if err != nil {
			return nil
		}
		var out []Source
		for _, f := range doc.TopLevelFields() {
			out = append(out, Source{Connection: conn, Kind: c.Kind, Target: f})
		}
		return out
	default:
		return nil
	}
}

// TableTarget is the target a table reference is recorded as: the parts the
// statement named, joined with dots. Captures do not record the session's
// catalog and schema, so an unqualified name is stored as written; a filter
// matches it by dotted suffix (reachstore.NarrowPredicates).
func TableTarget(catalog, schema, table string) string {
	var parts []string
	for _, p := range []string{catalog, schema, table} {
		if p = strings.Trim(strings.TrimSpace(p), `"`); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.ToLower(strings.Join(parts, "."))
}

// insertSourcesSQL records sources for one asset, keeping those already there.
const insertSourcesSQL = `INSERT INTO portal_asset_sources (asset_id, connection, kind, target)
	SELECT $1, u.connection, u.kind, u.target
	FROM unnest($2::text[], $3::text[], $4::text[]) AS u(connection, kind, target)
	ON CONFLICT DO NOTHING`

// markCreatedSQL records that a new asset's sources were derived from every
// capture it was created with.
const markCreatedSQL = `INSERT INTO portal_asset_sources_indexed (asset_id, captures) VALUES ($1, $2)
	ON CONFLICT (asset_id) DO NOTHING`

// markAppendedSQL counts the captures an append added on an asset whose
// sources were current, so the backfill pass leaves it alone. An asset with no
// mark is the backfill's, and stays so.
const markAppendedSQL = `UPDATE portal_asset_sources_indexed
	SET captures = captures + $2, indexed_at = NOW() WHERE asset_id = $1`

// Note records the sources of captures written to an asset: every capture of
// a new asset (created) or the ones an append added. A failure is logged and
// left to the backfill pass; the write that called it has already happened.
func Note(ctx context.Context, db *sql.DB, assetID string, captures []portaldomain.ProvenanceCapture, created bool) {
	if db == nil || assetID == "" {
		return
	}
	if err := record(ctx, db, assetID, captures, created); err != nil {
		slog.WarnContext(ctx, "recording asset sources", "asset_id", logsan.SanitizeForLog(assetID),
			"error", logsan.SanitizeForLog(err.Error()))
	}
}

func record(ctx context.Context, db *sql.DB, assetID string, captures []portaldomain.ProvenanceCapture, created bool) error {
	if err := insert(ctx, db, assetID, Derive(captures)); err != nil {
		return err
	}
	if created {
		if _, err := db.ExecContext(ctx, markCreatedSQL, assetID, len(captures)); err != nil {
			return fmt.Errorf("marking asset sources: %w", err)
		}
		return nil
	}
	if len(captures) == 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, markAppendedSQL, assetID, len(captures)); err != nil {
		return fmt.Errorf("marking asset sources: %w", err)
	}
	return nil
}

// execer is what an insert runs on: the pool or a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insert(ctx context.Context, db execer, assetID string, sources []Source) error {
	if len(sources) == 0 {
		return nil
	}
	conns := make([]string, len(sources))
	kinds := make([]string, len(sources))
	targets := make([]string, len(sources))
	for i, s := range sources {
		conns[i], kinds[i], targets[i] = s.Connection, s.Kind, s.Target
	}
	if _, err := db.ExecContext(ctx, insertSourcesSQL, assetID, pq.Array(conns), pq.Array(kinds), pq.Array(targets)); err != nil {
		return fmt.Errorf("recording asset sources: %w", err)
	}
	return nil
}

// BackfillBatch is how many assets one backfill statement reads.
const BackfillBatch = 200

// maxBackfillBatches bounds one pass, so a deployment with a very large
// backlog spreads it over several passes rather than holding the lock for
// hours.
const maxBackfillBatches = 50

// staleSQL selects assets whose sources were derived from fewer captures than
// they hold, with their captures.
const staleSQL = `SELECT a.id,
		CASE WHEN jsonb_typeof(a.provenance -> 'captures') = 'array' THEN a.provenance -> 'captures' ELSE '[]'::jsonb END
	FROM portal_assets a
	LEFT JOIN portal_asset_sources_indexed m ON m.asset_id = a.id
	WHERE a.deleted_at IS NULL
	  AND (m.asset_id IS NULL OR m.captures <> (CASE WHEN jsonb_typeof(a.provenance -> 'captures') = 'array'
	       THEN jsonb_array_length(a.provenance -> 'captures') ELSE 0 END))
	ORDER BY a.id
	LIMIT $1`

// markAllSQL records how many captures an asset's sources were derived from.
const markAllSQL = `INSERT INTO portal_asset_sources_indexed (asset_id, captures) VALUES ($1, $2)
	ON CONFLICT (asset_id) DO UPDATE SET captures = EXCLUDED.captures, indexed_at = NOW()`

// stale is one asset the backfill reads.
type stale struct {
	id       string
	captures []portaldomain.ProvenanceCapture
}

// Backfill derives the sources of every asset whose mark is missing or behind
// its captures, in batches, and reports how many assets it read.
func Backfill(ctx context.Context, db *sql.DB) (int64, error) {
	var total int64
	for range maxBackfillBatches {
		batch, err := readStale(ctx, db)
		if err != nil {
			return total, err
		}
		for _, s := range batch {
			if err := backfillOne(ctx, db, s); err != nil {
				return total, err
			}
			total++
		}
		if len(batch) < BackfillBatch {
			break
		}
	}
	return total, nil
}

func readStale(ctx context.Context, db *sql.DB) ([]stale, error) {
	rows, err := db.QueryContext(ctx, staleSQL, BackfillBatch)
	if err != nil {
		return nil, fmt.Errorf("reading assets to index: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query
	var out []stale
	for rows.Next() {
		var (
			s   stale
			raw []byte
		)
		if err := rows.Scan(&s.id, &raw); err != nil {
			return nil, fmt.Errorf("scanning asset to index: %w", err)
		}
		s.captures = decodeCaptures(raw)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating assets to index: %w", err)
	}
	return out, nil
}

// backfillOne records an asset's sources and its mark in one transaction.
func backfillOne(ctx context.Context, db *sql.DB, s stale) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("indexing asset sources: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err := insert(ctx, tx, s.id, Derive(s.captures)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, markAllSQL, s.id, len(s.captures)); err != nil {
		return fmt.Errorf("marking asset sources: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("committing asset sources: %w", err)
	}
	return nil
}

// decodeCaptures reads a captures array one element at a time, so a capture
// that does not decode still counts toward the mark (as a capture naming
// nothing) and the asset is not read again on every pass.
func decodeCaptures(raw []byte) []portaldomain.ProvenanceCapture {
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil
	}
	out := make([]portaldomain.ProvenanceCapture, len(elems))
	for i, e := range elems {
		_ = json.Unmarshal(e, &out[i]) // a capture that does not decode names nothing
	}
	return out
}
