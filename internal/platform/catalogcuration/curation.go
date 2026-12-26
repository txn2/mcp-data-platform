// Package catalogcuration is what the catalog's pages do beside reading and
// writing whole aspects (#3342 to #3348): lists with numbers, renaming, moving,
// merging and deleting definitions without losing where they are used, and
// changing one tag, term, owner, fact or note at a time.
//
// Every write to a table or column is a change in catalog_aspect_history, the
// same as one the catalog store writes, so it is seen and undone the same way.
package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Store reads and writes the catalog's curation.
type Store struct {
	pool    *sql.DB
	db      sharedtx.DB
	catalog *catalogstore.Store
}

// New returns the curation over db.
func New(db *sql.DB) *Store {
	return &Store{pool: db, db: sharedtx.Over(db), catalog: catalogstore.New(db)}
}

// Reach is whose tables a caller sees: those of every connection, or of the
// ones named "kind/name".
type Reach struct {
	All         bool
	Connections []string
}

func (r Reach) has(kind, name string) bool {
	return r.All || slices.Contains(r.Connections, kind+"/"+name)
}

// on is the condition that a row of catalog_entities under the alias e is
// reached.
func (r Reach) on() sq.Sqlizer {
	if r.All {
		return sq.Expr("TRUE")
	}
	return sq.Expr("("+connectionKey+") = ANY(?::text[])", pq.Array(r.Connections))
}

// NeverWritten is the version of something nobody wrote yet.
const NeverWritten = "0"

// Version is who last changed something, and the number a save sends back to
// learn that somebody else was first.
type Version struct {
	Version   string    `json:"version" example:"3"`
	ChangedBy string    `json:"changed_by" example:"dana@example.com"`
	ChangedAt time.Time `json:"changed_at"`
}

// What a change of a definition can be beside an aspect.
const (
	whatName    = "name"
	whatParent  = "parent"
	whatMembers = "members"
	whatMerged  = "merged"
)

// Versions gives the version of every aspect of an entity and, when columns is
// set, of its columns, by reference and aspect. A definition's name and parent
// are among them. What was never written is left out: its version is "0".
func (s *Store) Versions(ctx context.Context, reference string, columns bool) (map[string]map[string]Version, error) {
	out := map[string]map[string]Version{reference: {}}
	err := s.each(ctx, `
		SELECT DISTINCT ON (e.reference, h.aspect) e.reference, h.aspect, h.version, h.written_by, h.written_at
		  FROM catalog_entities t
		  JOIN catalog_entities e ON e.id = t.id OR ($2 AND e.parent_id = t.id AND e.kind = 'column')
		  JOIN catalog_aspect_history h ON h.entity_id = e.id
		 WHERE t.reference = $1
		UNION ALL
		(SELECT DISTINCT ON (c.what) $1, c.what, (count(*) OVER (PARTITION BY c.what))::int, c.written_by, c.written_at
		  FROM catalog_definition_changes c JOIN catalog_entities e ON e.id = c.entity_id
		 WHERE e.reference = $1 ORDER BY c.what, c.written_at DESC)
		 ORDER BY 1, 2, 3 DESC`, func(rows *sql.Rows) error {
		var ref, aspect string
		var n int
		var v Version
		if err := rows.Scan(&ref, &aspect, &n, &v.ChangedBy, &v.ChangedAt); err != nil {
			return fmt.Errorf("reading a version: %w", err)
		}
		if out[ref] == nil {
			out[ref] = map[string]Version{}
		}
		v.Version = strconv.Itoa(n)
		out[ref][aspect] = v
		return nil
	}, reference, columns)
	return out, err
}

// ScannedAt is when the portal last looked at a connection, and whether it ever
// did.
func (s *Store) ScannedAt(ctx context.Context, kind, name string) (at time.Time, scanned bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT finished_at FROM catalog_scans WHERE connection_kind = $1 AND connection_name = $2`, kind, name).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return at, false, nil
	}
	if err != nil {
		return at, false, fmt.Errorf("reading the last scan of %s: %w", name, err)
	}
	return at, true, nil
}

// each runs a query and hands every row to fn.
func (s *Store) each(ctx context.Context, query string, fn func(*sql.Rows) error, args ...any) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("reading the catalog: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the catalog: %w", err)
	}
	return nil
}

// column reads one column of strings.
func (s *Store) column(ctx context.Context, query string, args ...any) ([]string, error) {
	out := []string{}
	err := s.each(ctx, query, func(rows *sql.Rows) error {
		var v string
		if err := rows.Scan(&v); err != nil {
			return fmt.Errorf("reading the catalog: %w", err)
		}
		out = append(out, v)
		return nil
	}, args...)
	return out, err
}

func (s *Store) exec(ctx context.Context, what, query string, args ...any) error {
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("error %s: %w", what, err)
	}
	return nil
}

// run carries out a change whole or not at all. Everything this package and
// the catalog store do with the context given to fn is part of it.
func (s *Store) run(ctx context.Context, fn func(ctx context.Context) error) error {
	return sharedtx.Run(ctx, s.pool, fn)
}

// entry is a stored definition.
type entry struct {
	id, reference, slug, name string
	kind                      catalog.Kind
	parent                    sql.NullString
}

// find reads a definition by its reference, its slug or what it was called
// before, and holds it until the change is done.
func (s *Store) find(ctx context.Context, ref catalog.Ref) (entry, error) {
	e := entry{kind: ref.Kind}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, reference, slug, name, parent_id FROM catalog_entities
		 WHERE id = COALESCE(
			(SELECT id FROM catalog_entities WHERE kind = $1 AND (reference = $2 OR slug = $3) LIMIT 1),
			(SELECT entity_id FROM catalog_former_keys WHERE kind = $1 AND key = $3))
		   FOR UPDATE`, string(ref.Kind), ref.String(), ref.Key).Scan(&e.id, &e.reference, &e.slug, &e.name, &e.parent)
	if errors.Is(err, sql.ErrNoRows) {
		return e, catalog.ErrNotFound
	}
	if err != nil {
		return e, fmt.Errorf("reading %s: %w", ref, err)
	}
	return e, nil
}

// ownChange is a change of a definition that is not one of an aspect.
type ownChange struct {
	what            string
	previous, value any
	by              string
}

// record keeps a change of a definition that is not an aspect.
func (s *Store) record(ctx context.Context, e entry, c ownChange) error {
	was, err := json.Marshal(c.previous)
	if err != nil {
		return fmt.Errorf("encoding what was before: %w", err)
	}
	now, err := json.Marshal(c.value)
	if err != nil {
		return fmt.Errorf("encoding the change: %w", err)
	}
	// The clock, not the transaction's time: one change can record two.
	return s.exec(ctx, "recording the change", `INSERT INTO catalog_definition_changes (entity_id, what, previous, value, written_by, written_at)
		VALUES ($1, $2, NULLIF($3::jsonb, 'null'), NULLIF($4::jsonb, 'null'), $5, clock_timestamp())`, e.id, c.what, string(was), string(now), c.by)
}

// checkBase compares the version a change of a name or a parent began from.
func (s *Store) checkBase(ctx context.Context, e entry, what, base string) error {
	if base == "" {
		return nil
	}
	var n int
	var by sql.NullString
	var at sql.NullTime
	if err := s.db.QueryRowContext(ctx, `
		SELECT count(*), (array_agg(written_by ORDER BY written_at DESC))[1], max(written_at)
		  FROM catalog_definition_changes WHERE entity_id = $1 AND what = $2`, e.id, what).Scan(&n, &by, &at); err != nil {
		return fmt.Errorf("reading the version of the %s: %w", what, err)
	}
	if err := basedon.Check(basedon.With(ctx, base), strconv.Itoa(n), by.String, at.Time); err != nil {
		return fmt.Errorf("changing the %s of %s: %w", what, e.reference, err)
	}
	return nil
}

// Keep stores an undo step as part of the change under way.
func (s *Store) Keep(ctx context.Context, steps *undo.Steps, step undo.Step) (*undo.Ticket, error) {
	return steps.Keep(ctx, s.db, step)
}
