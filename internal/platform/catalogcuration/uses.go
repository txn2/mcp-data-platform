package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// MaxPutOn is the most tables and columns one request puts a definition on.
const MaxPutOn = 50

// carriedIn is the aspect a kind of definition is carried in, and what stands
// there for e: a tag's name, another definition's reference. A data product is
// carried in no aspect, its tables are its members.
func carriedIn(e entry) (name catalog.AspectName, value string) {
	switch e.kind {
	case catalog.KindTag:
		return catalog.AspectTags, e.name
	case catalog.KindGlossaryTerm:
		return catalog.AspectGlossaryTerms, e.reference
	case catalog.KindDomain:
		return catalog.AspectDomain, e.reference
	default:
		return "", ""
	}
}

// holdsJSON is the value an aspect that carries the definition contains.
func holdsJSON(name catalog.AspectName, value string) string {
	var v any = value
	if name != catalog.AspectDomain {
		v = []string{value}
	}
	out, _ := json.Marshal(v) // strings always encode
	return string(out)
}

// carriers are the ids of what carries a definition, as far as reach goes, and
// how many there are beyond it.
func (s *Store) carriers(ctx context.Context, e entry, reach Reach) (ids []string, hidden int, err error) {
	name, value := carriedIn(e)
	query, args := `SELECT e.id, e.connection_kind, e.connection_name FROM catalog_product_members m
		JOIN catalog_entities e ON e.id = m.entity_id WHERE m.product_id = $1`, []any{e.id}
	if name != "" {
		query, args = `SELECT e.id, e.connection_kind, e.connection_name FROM catalog_aspects a
			JOIN catalog_entities e ON e.id = a.entity_id
			WHERE a.aspect = $1 AND e.kind IN ('dataset', 'column') AND a.value @> $2::jsonb`, []any{string(name), holdsJSON(name, value)}
	}
	err = s.each(ctx, query, func(rows *sql.Rows) error {
		var id, kind, connection string
		if err := rows.Scan(&id, &kind, &connection); err != nil {
			return fmt.Errorf("reading what carries it: %w", err)
		}
		if reach.has(kind, connection) {
			ids = append(ids, id)
		} else {
			hidden++
		}
		return nil
	}, args...)
	return ids, hidden, err
}

// swap is a list or a domain with one value in place of another. An empty old
// adds, an empty next takes out.
func swap(name catalog.AspectName, value json.RawMessage, old, next string) (json.RawMessage, error) {
	if name == catalog.AspectDomain {
		if next == "" {
			return nil, nil
		}
		return json.RawMessage(holdsJSON(name, next)), nil
	}
	parts, err := split(name, value)
	if err != nil {
		return nil, err
	}
	i, j := at(parts, old), at(parts, next)
	if old == "" {
		i = -1
	}
	switch {
	case next == "" || j >= 0:
		if i >= 0 {
			parts = slices.Delete(parts, i, i+1)
		}
	default:
		val, _ := json.Marshal(next) // a string always encodes
		if i >= 0 {
			parts[i] = part{next, val}
		} else {
			parts = append(parts, part{next, val})
		}
	}
	return join(name, parts)
}

// PutOn is what became of putting a definition on tables and columns, or
// taking it off.
type PutOn struct {
	Changed []string `json:"changed"`
	// Same had it already, or had it not.
	Same []string `json:"same"`
	// Moved were in another domain before.
	Moved []Moved `json:"moved,omitempty"`
	// Missing are not in the catalog.
	Missing []string `json:"-"`
}

// Moved is a table that a domain was put on and that was in another one.
type Moved struct {
	Reference string `json:"reference"`
	From      string `json:"from"`
}

// Put puts a definition on tables and columns, or takes it off.
func (s *Store) Put(ctx context.Context, ref catalog.Ref, refs []string, on bool, by string) (*PutOn, error) {
	out := &PutOn{Changed: []string{}, Same: []string{}}
	err := s.run(ctx, func(ctx context.Context) error {
		e, err := s.find(ctx, ref)
		if err != nil {
			return err
		}
		ids, err := s.idsOf(ctx, refs)
		if err != nil {
			return err
		}
		all := make([]string, 0, len(ids))
		for _, r := range refs {
			if id, ok := ids[r]; ok {
				all = append(all, id)
			} else {
				out.Missing = append(out.Missing, r)
			}
		}
		changed, moved, err := s.putOn(ctx, e, all, on, by)
		out.Changed, out.Moved = append(out.Changed, changed...), append(out.Moved, moved...)
		if err != nil {
			return err
		}
		out.Same = append(out.Same, slices.DeleteFunc(slices.Clone(refs), func(r string) bool {
			return slices.Contains(out.Changed, r) || slices.Contains(out.Missing, r)
		})...)
		return nil
	})
	return out, err
}

// idsOf are the ids of those of refs that are tables and columns.
func (s *Store) idsOf(ctx context.Context, refs []string) (map[string]string, error) {
	ids := map[string]string{}
	err := s.each(ctx, `SELECT id, reference FROM catalog_entities WHERE reference = ANY($1) AND kind IN ('dataset', 'column')`,
		func(rows *sql.Rows) error {
			var id, reference string
			if err := rows.Scan(&id, &reference); err != nil {
				return fmt.Errorf("reading the tables: %w", err)
			}
			ids[reference] = id
			return nil
		}, pq.Array(refs))
	return ids, err
}

// putOn gives the references that changed, and those of them that were in
// another domain.
func (s *Store) putOn(ctx context.Context, e entry, ids []string, on bool, by string) (references []string, moved []Moved, err error) {
	name, value := carriedIn(e)
	switch {
	case e.kind == catalog.KindDataProduct:
		references, err = s.members(ctx, e, ids, on, by)
		return references, nil, err
	case name == "":
		return nil, nil, fmt.Errorf("a glossary group is put on nothing: %w", catalog.ErrInvalidDefinition)
	}
	changed, err := s.rewrite(ctx, rewriting{aspect: name, ids: ids, by: by}, func(c carrier) (json.RawMessage, error) {
		if on {
			return swap(name, c.was, "", value)
		}
		if name == catalog.AspectDomain && !same(c.was, json.RawMessage(holdsJSON(name, value))) {
			return c.was, nil // it is in another domain by now
		}
		return swap(name, c.was, value, "")
	})
	for _, c := range changed {
		references = append(references, c.reference)
		if on && name == catalog.AspectDomain && len(c.was) > 0 {
			var from string
			_ = json.Unmarshal(c.was, &from) // a domain is stored as a string
			moved = append(moved, Moved{Reference: c.reference, From: from})
		}
	}
	return references, moved, err
}

// members adds tables to a data product or takes them out, and records which.
func (s *Store) members(ctx context.Context, e entry, ids []string, on bool, by string) ([]string, error) {
	query := `WITH put AS (INSERT INTO catalog_product_members (product_id, entity_id, added_by)
			SELECT $1, id, $3 FROM catalog_entities WHERE id = ANY($2::uuid[]) AND kind = 'dataset'
			ON CONFLICT DO NOTHING RETURNING entity_id)
		SELECT e.reference FROM put JOIN catalog_entities e ON e.id = put.entity_id ORDER BY 1`
	args := []any{e.id, pq.Array(ids), by}
	if !on {
		query = `WITH out AS (DELETE FROM catalog_product_members WHERE product_id = $1 AND entity_id = ANY($2::uuid[]) RETURNING entity_id)
			SELECT e.reference FROM out JOIN catalog_entities e ON e.id = out.entity_id ORDER BY 1`
		args = args[:2]
	}
	changed, err := s.column(ctx, query, args...)
	if err != nil || len(changed) == 0 {
		return changed, err
	}
	if on {
		return changed, s.record(ctx, e, ownChange{what: whatMembers, value: changed, by: by})
	}
	return changed, s.record(ctx, e, ownChange{what: whatMembers, previous: changed, by: by})
}

// UsedOn is a table or column a definition is on.
type UsedOn struct {
	catalog.Use
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

// UsesList is one page of where a definition is used.
type UsesList struct {
	Items []UsedOn `json:"items"`
	listquery.Counts
	// Hidden is how many more there are on connections the caller does not
	// reach.
	Hidden int `json:"hidden"`
}

func usesQuery(e entry, reach Reach) listquery.SQL {
	name, value := carriedIn(e)
	from := `catalog_product_members a JOIN catalog_entities e ON e.id = a.entity_id`
	carried := sq.Expr("a.product_id = ?", e.id)
	if name != "" {
		from = `catalog_aspects a JOIN catalog_entities e ON e.id = a.entity_id AND e.kind IN ('dataset', 'column')`
		carried = sq.Expr("a.aspect = ? AND a.value @> ?::jsonb", string(name), holdsJSON(name, value))
	}
	return listquery.SQL{
		From: from + ` LEFT JOIN catalog_entities p ON p.id = e.parent_id AND e.kind = 'column'
			LEFT JOIN catalog_aspects d ON d.entity_id = e.id AND d.aspect = 'description'`,
		Reach: sq.And{carried, reach.on()},
		Search: func(q string) sq.Sqlizer {
			return listquery.Contains(q, "p.name", entityName, "e.path", "e.connection_name")
		},
		Named: []string{"p.name", entityName},
		Filters: map[string]listquery.Filter{
			"connection": {Column: connectionKey},
			fieldKind:    {Column: "e.kind"},
		},
		Sorts:   map[string]string{fieldName: "lower(COALESCE(p.name, e.name))", "where": "lower(e.connection_name || ' ' || e.path)"},
		Default: "lower(COALESCE(p.name, e.name))", Tie: referenceColumn,
	}
}

// connectionKey is a table's connection as the lists' filter names it.
const connectionKey = "e.connection_kind || '/' || e.connection_name"

// referenceColumn is the reference of a row, by which lists settle their order,
// and nameOrder the order by name.
const (
	referenceColumn = "e.reference"
	nameOrder       = "lower(e.name)"
)

// UsesFields are the filters and orders of Uses.
func UsesFields() listquery.Fields { return usesQuery(entry{}, Reach{}).Fields() }

// Uses lists the tables and columns a definition is on, as far as the caller
// reaches.
func (s *Store) Uses(ctx context.Context, ref catalog.Ref, reach Reach, req listquery.Request) (*UsesList, error) {
	def, err := s.catalog.GetDefinition(ctx, ref)
	if errors.Is(err, catalog.ErrNotFound) && ref.Kind == catalog.KindTag {
		def, err = s.UndeclaredTag(ctx, ref.Key, reach)
	}
	if err != nil {
		return nil, err
	}
	e := entry{id: def.ID, reference: def.Reference, name: def.Name, kind: def.Kind}
	list := usesQuery(e, reach)
	out := &UsesList{Items: []UsedOn{}}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Counts, err = list.Count(ctx, s.pool, req); return err })
	g.Go(func() (err error) { _, out.Hidden, err = s.carriers(ctx, e, reach); return err })
	g.Go(func() error {
		q, err := list.Rows(req, referenceColumn, "COALESCE(p.reference, e.reference)", "COALESCE(p.name, e.name)", "e.column_name",
			"e.connection_name", "e.path", "COALESCE(d.value #>> '{}', '')")
		if err != nil {
			return err
		}
		return s.page(ctx, q, func(rows *sql.Rows) error {
			var u UsedOn
			if err := rows.Scan(&u.Reference, &u.Dataset, &u.Name, &u.Column, &u.Connection, &u.Path, &u.Description); err != nil {
				return fmt.Errorf("reading where it is used: %w", err)
			}
			out.Items = append(out.Items, u)
			return nil
		})
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading where %s is used: %w", e.reference, err)
	}
	return out, nil
}

// page runs a list's statement and hands every row to fn.
func (s *Store) page(ctx context.Context, q sq.SelectBuilder, fn func(*sql.Rows) error) error {
	query, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("building the list: %w", err)
	}
	return s.each(ctx, query, fn, args...)
}
