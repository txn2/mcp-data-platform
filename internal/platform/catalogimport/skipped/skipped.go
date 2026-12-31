// Package skipped reads what an import from DataHub did not carry over
// (#3456), as an administrator looks through it: by reason, by kind and by
// name, with the page, memory or call a link was found in.
package skipped

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Item is one thing an import did not carry over.
type Item struct {
	Position int `json:"position"`
	// Kind is what DataHub calls it: dataset, schemaField, glossaryTerm, tag,
	// domain, dashboard, dataJob and so on. Name is its readable name.
	Kind string `json:"kind" example:"dataset"`
	Name string `json:"name" example:"main.sales.budget_2023"`
	URN  string `json:"urn"`
	// Code is the kind of reason, and Reason the reason itself.
	Code   string `json:"code" example:"not_cataloged"`
	Reason string `json:"reason"`
	// Aspect is the detail that was not written, such as description.
	Aspect string `json:"aspect,omitempty"`
	// Place is where a link was found, or the table a detail belongs to.
	Place *Place `json:"place,omitempty"`

	foundIn string
}

// Place is where something was found.
type Place struct {
	// Kind is knowledge_page, memory, insight, changeset, call or table.
	Kind string `json:"kind" example:"knowledge_page"`
	ID   string `json:"id"`
	Name string `json:"name" example:"Returns"`
}

// Store reads what imports skipped.
type Store struct{ db *sql.DB }

// New reads over db.
func New(db *sql.DB) *Store { return &Store{db: db} }

// kindColumn is the kind of what was skipped.
const kindColumn = "s.kind"

func list(importID string) listquery.SQL {
	return listquery.SQL{
		From:  "catalog_import_skips s",
		Reach: sq.Expr("s.import_id::text = ?", importID),
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "s.name", kindColumn, "s.urn")
		},
		Named:   []string{"s.name"},
		Filters: map[string]listquery.Filter{"code": {Column: "s.code"}, "kind": {Column: kindColumn}},
		Sorts:   map[string]string{"name": "lower(s.name)", "kind": kindColumn, "reason": "s.code"},
		Default: "s.position", Tie: "s.position",
	}
}

// Fields are the filters and orders of the list.
func Fields() listquery.Fields { return list("").Fields() }

// List is one page of what an import skipped.
func (s *Store) List(ctx context.Context, importID string, req listquery.Request) ([]*Item, listquery.Counts, error) {
	q := list(importID)
	items, err := s.items(ctx, q, req)
	if err != nil {
		return nil, listquery.Counts{}, err
	}
	counts, err := q.Count(ctx, s.db, req)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf("counting what was not imported: %w", err)
	}
	return items, counts, nil
}

func (s *Store) items(ctx context.Context, q listquery.SQL, req listquery.Request) ([]*Item, error) {
	rows, err := q.Rows(req, "s.position", kindColumn, "s.name", "s.urn", "s.code", "s.reason", "s.found_in")
	if err != nil {
		return nil, fmt.Errorf("asking for what was not imported: %w", err)
	}
	query, args, err := rows.ToSql()
	if err != nil {
		return nil, fmt.Errorf("asking for what was not imported: %w", err)
	}
	return s.read(ctx, query, args...)
}

func (s *Store) read(ctx context.Context, query string, args ...any) ([]*Item, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading what was not imported: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []*Item{}
	for rows.Next() {
		it := &Item{}
		if err := rows.Scan(&it.Position, &it.Kind, &it.Name, &it.URN, &it.Code, &it.Reason, &it.foundIn); err != nil {
			return nil, fmt.Errorf("reading what was not imported: %w", err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what was not imported: %w", err)
	}
	return out, s.places(ctx, out)
}

// perRead is how many items the download reads at a time.
const perRead = 2000

const after = `
SELECT position, kind, name, urn, code, reason, found_in FROM catalog_import_skips
WHERE import_id::text = $1 AND position > $2 ORDER BY position LIMIT $3`

// Each hands every item of an import to fn, in the order it was skipped.
func (s *Store) Each(ctx context.Context, importID string, fn func(*Item) error) error {
	last := 0
	for {
		items, err := s.read(ctx, after, importID, last, perRead)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := fn(it); err != nil {
				return err
			}
			last = it.Position
		}
		if len(items) < perRead {
			return nil
		}
	}
}

// names finds the name of the row a link was found in. A page is found by its
// own id or by that of the citation. The name of a memory is its beginning.
const names = `
SELECT 'portal_knowledge_pages', id, 'knowledge_page', id, title FROM portal_knowledge_pages WHERE id = ANY($1)
UNION ALL
SELECT 'knowledge_page_entity_refs', r.id, 'knowledge_page', p.id, p.title
FROM knowledge_page_entity_refs r JOIN portal_knowledge_pages p ON p.id = r.page_id WHERE r.id = ANY($1)
UNION ALL
SELECT 'memory_records', id, CASE WHEN dimension = 'knowledge' THEN 'insight' ELSE 'memory' END, id, left(content, 120)
FROM memory_records WHERE id = ANY($1)
UNION ALL
SELECT 'knowledge_changesets', id, 'changeset', id, change_type FROM knowledge_changesets WHERE id = ANY($1)
UNION ALL
SELECT 'call_records', id::text, 'call', event_id, tool_name FROM call_records WHERE id::text = ANY($1)`

// nameSeparator is between the parts of a name.
const nameSeparator = "."

// upstreamOf is before the table that something was upstream of.
const upstreamOf = "upstream of "

// foundRow is a row that a link was found in.
type foundRow struct{ table, id string }

// place fills in where an item was found as far as the import wrote it down,
// and gives the row to look up for the rest, which has no id when there is
// none.
func (it *Item) place() foundRow {
	first, rest, _ := strings.Cut(it.foundIn, " ")
	table, _, isColumn := strings.Cut(first, nameSeparator)
	switch {
	case strings.HasPrefix(first, refscheme.Prefix):
		it.Aspect = rest
		it.Place = tableOf(first)
	case strings.HasPrefix(it.foundIn, upstreamOf):
		it.Place = tableOf(strings.TrimPrefix(it.foundIn, upstreamOf))
	case it.Code == "no_column":
		it.Name += nameSeparator + it.foundIn
	case isColumn:
		return foundRow{table, rest}
	}
	return foundRow{}
}

// places fills in where each item was found.
func (s *Store) places(ctx context.Context, items []*Item) error {
	of := map[foundRow][]*Item{}
	var ids []string
	for _, it := range items {
		if row := it.place(); row.id != "" {
			of[row] = append(of[row], it)
			ids = append(ids, row.id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, names, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("reading where links were found: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row foundRow
		var p Place
		if err := rows.Scan(&row.table, &row.id, &p.Kind, &p.ID, &p.Name); err != nil {
			return fmt.Errorf("reading where links were found: %w", err)
		}
		for _, it := range of[row] {
			it.Place = &p
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading where links were found: %w", err)
	}
	return nil
}

func tableOf(reference string) *Place {
	ref, err := catalog.ParseRef(reference)
	if err != nil {
		return nil
	}
	name := strings.Join(ref.Path, nameSeparator)
	if ref.Column != "" {
		name += nameSeparator + ref.Column
	}
	if name == "" {
		name = ref.Key
	}
	kind := "table"
	if len(ref.Path) == 0 {
		kind = string(ref.Kind)
	}
	return &Place{Kind: kind, ID: reference, Name: name}
}
