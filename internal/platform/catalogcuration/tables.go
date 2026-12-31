package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Table is a table or an API operation as the list shows it.
type Table struct {
	Reference      string          `json:"reference"`
	ConnectionKind string          `json:"connection_kind" example:"trino"`
	Connection     string          `json:"connection" example:"warehouse"`
	Path           string          `json:"path" example:"hive.sales.receipts_daily"`
	Name           string          `json:"name" example:"receipts_daily"`
	Type           string          `json:"type" example:"table"`
	Description    string          `json:"description,omitempty"`
	Tags           json.RawMessage `json:"tags" swaggertype:"array,string"`
	Owners         json.RawMessage `json:"owners" swaggertype:"array,object"`
	Domain         string          `json:"domain,omitempty"`
	DomainName     string          `json:"domain_name,omitempty" example:"Finance"`
	// Columns is how many columns it has, and ColumnsDescribed how many of
	// them say what they mean.
	Columns          int `json:"columns"`
	ColumnsDescribed int `json:"columns_described"`
	// SameName is set when the caller reaches another table of this name, so
	// the page says where each one is.
	SameName bool `json:"same_name,omitempty"`
	// FoundColumns are, after a search, up to five columns with a word of it in
	// their name or description, those with the most words first, and
	// FoundColumnsTotal is how many there are.
	FoundColumns      []FoundColumn `json:"found_columns,omitempty"`
	FoundColumnsTotal int           `json:"found_columns_total,omitempty" example:"1"`

	RemovedAt *time.Time `json:"removed_at,omitempty"`
	ChangedBy string     `json:"changed_by,omitempty"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
}

// FoundColumn is a column that a search found its table by.
type FoundColumn struct {
	Reference   string `json:"reference" example:"mcp:column:(trino,warehouse,hive.sales.receipts_daily,amount)"`
	Name        string `json:"name" example:"amount"`
	Description string `json:"description,omitempty" example:"Before tax."`
}

const maxFoundColumns = 5

// entityName is the column of an entity's name.
const entityName = "e.name"

// noValue has a list without entries count as one empty value, so that "no
// tag" is a value of the filter like the others.
func noValue(values string) string {
	return "COALESCE(NULLIF(ARRAY(SELECT " + values + "), '{}'), ARRAY[''])"
}

const undescribed = `(SELECT count(*) FROM catalog_entities c WHERE c.parent_id = e.id AND c.kind = 'column'
	AND NOT EXISTS (SELECT 1 FROM catalog_aspects cd WHERE cd.entity_id = c.id AND cd.aspect = 'description'))`

const lastChange = `(SELECT max(h.written_at) FROM catalog_aspect_history h WHERE h.entity_id = e.id)`

func tablesQuery(reach Reach) listquery.SQL {
	return listquery.SQL{
		From: `catalog_entities e
			LEFT JOIN catalog_aspects d ON d.entity_id = e.id AND d.aspect = 'description'
			LEFT JOIN catalog_aspects t ON t.entity_id = e.id AND t.aspect = 'tags'
			LEFT JOIN catalog_aspects o ON o.entity_id = e.id AND o.aspect = 'owners'
			LEFT JOIN catalog_aspects m ON m.entity_id = e.id AND m.aspect = 'domain'
			LEFT JOIN catalog_entities g ON g.reference = m.value #>> '{}'`,
		Reach: sq.And{sq.Expr("e.kind = 'dataset'"), reach.on()},
		Search: func(q string) sq.Sqlizer {
			words := strings.Fields(q)
			and := make(sq.And, 0, len(words))
			for _, word := range words {
				and = append(and, sq.Or{inTable(word), sq.Expr("e.id IN (SELECT c.parent_id FROM "+columnTexts+" WHERE c.kind = 'column' AND ?)", inColumn(word))})
			}
			return and
		},
		Named: []string{entityName},
		Best:  func(q string) sq.Sqlizer { return sq.Expr("CASE WHEN ? THEN 0 ELSE 1 END", inTable(q)) },
		Filters: map[string]listquery.Filter{
			"connection":  {Column: connectionKey},
			"tag":         {Column: noValue("jsonb_array_elements_text(t.value)"), Array: true},
			"domain":      {Column: "m.value #>> '{}'"},
			"owner":       {Column: noValue("x ->> 'owner' FROM jsonb_array_elements(o.value) x"), Array: true},
			"description": {Column: "CASE WHEN d.value IS NULL THEN '" + valueNothing + "' ELSE '" + valueWritten + "' END"},
			fieldKind:     {Column: "e.dataset_type"},
			"found":       {Column: "CASE WHEN e.removed_at IS NULL THEN '" + valueYes + "' ELSE '" + valueNo + "' END"},
			fieldChanged:  {Time: lastChange},
		},
		Sorts: map[string]string{
			fieldName: nameOrder, "where": "lower(e.connection_name || ' ' || e.path)", "domain": "lower(g.name)",
			"undescribed": undescribed, fieldChanged: lastChange,
		},
		Default: nameOrder, Tie: referenceColumn,
	}
}

// columnTexts are the columns with what each means.
const columnTexts = `catalog_entities c LEFT JOIN catalog_aspects cd ON cd.entity_id = c.id AND cd.aspect = 'description'`

// inTable is that every word is in what a table itself says.
func inTable(words string) sq.Sqlizer {
	return listquery.Contains(words, entityName, "e.path", "e.connection_name", "d.value #>> '{}'", "t.value #>> '{}'")
}

func inColumn(word string) sq.Sqlizer {
	return listquery.Contains(word, "c.name", "cd.value #>> '{}'")
}

// TableFields are the filters and orders of Tables.
func TableFields() listquery.Fields { return tablesQuery(Reach{}).Fields() }

// Tables is a page of the tables and API operations the caller reaches, those
// that were not found by the last scan among them.
func (s *Store) Tables(ctx context.Context, reach Reach, req listquery.Request) ([]Table, listquery.Counts, error) {
	list := tablesQuery(reach)
	items := []Table{}
	var counts listquery.Counts
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		if counts, err = list.Count(gctx, s.pool, req); err != nil {
			return err
		}
		return s.nameValues(gctx, counts)
	})
	g.Go(func() (err error) { items, err = s.tablePage(gctx, list, reach, req); return err })
	if err := g.Wait(); err != nil {
		return nil, listquery.Counts{}, fmt.Errorf("reading the tables: %w", err)
	}
	return items, counts, nil
}

func (s *Store) tablePage(ctx context.Context, list listquery.SQL, reach Reach, req listquery.Request) ([]Table, error) {
	items := []Table{}
	q, err := list.Rows(req, referenceColumn, "e.connection_kind", "e.connection_name", "e.path", entityName, "e.dataset_type",
		"COALESCE(d.value #>> '{}', '')", "COALESCE(t.value, '[]')", "COALESCE(o.value, '[]')", "COALESCE(m.value #>> '{}', '')", "COALESCE(g.name, '')",
		"(SELECT count(*) FROM catalog_entities c WHERE c.parent_id = e.id AND c.kind = 'column')", undescribed, "e.removed_at",
		"COALESCE((SELECT h.written_by FROM catalog_aspect_history h WHERE h.entity_id = e.id ORDER BY h.written_at DESC LIMIT 1), '')", lastChange)
	if err != nil {
		return nil, err
	}
	if err := s.page(ctx, q, func(rows *sql.Rows) error {
		var t Table
		var without int
		if err := rows.Scan(&t.Reference, &t.ConnectionKind, &t.Connection, &t.Path, &t.Name, &t.Type, &t.Description,
			(*[]byte)(&t.Tags), (*[]byte)(&t.Owners), &t.Domain, &t.DomainName, &t.Columns, &without, &t.RemovedAt, &t.ChangedBy, &t.ChangedAt); err != nil {
			return fmt.Errorf("reading a table: %w", err)
		}
		t.ColumnsDescribed = t.Columns - without
		items = append(items, t)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := s.markColumns(ctx, items, req.Query); err != nil {
		return nil, err
	}
	return items, s.markSameNames(ctx, items, reach)
}

// markColumns says of the tables of a page which columns a search is in. The
// tables are ones the caller reaches, and so are their columns.
func (s *Store) markColumns(ctx context.Context, items []Table, query string) error {
	words := strings.Fields(query)
	if len(words) == 0 || len(items) == 0 {
		return nil
	}
	refs := make([]string, len(items))
	for i := range items {
		refs[i] = items[i].Reference
	}
	has, count := sq.Or{}, make([]string, len(words))
	counted := make([]any, len(words))
	for i, word := range words {
		has = append(has, inColumn(word))
		count[i], counted[i] = "(?)::int", inColumn(word)
	}
	found := sq.Select("e.reference AS dataset", "c.reference", "c.name", "COALESCE(cd.value #>> '{}', '') AS description", "count(*) OVER (PARTITION BY e.id) AS total").
		Column(sq.Expr("row_number() OVER (PARTITION BY e.id ORDER BY "+strings.Join(count, " + ")+" DESC, c.ordinal, c.name) AS place", counted...)).
		From(columnTexts + " JOIN catalog_entities e ON e.id = c.parent_id").
		Where(sq.And{sq.Expr("c.kind = 'column' AND e.reference = ANY(?)", pq.Array(refs)), has})
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("dataset", "reference", "name", "description", "total").
		FromSelect(found, "x").Where("place <= ?", maxFoundColumns).OrderBy("dataset", "place")
	return s.page(ctx, q, func(rows *sql.Rows) error {
		var dataset string
		var c FoundColumn
		var total int
		if err := rows.Scan(&dataset, &c.Reference, &c.Name, &c.Description, &total); err != nil {
			return fmt.Errorf("reading the columns that were found: %w", err)
		}
		if i := slices.Index(refs, dataset); i >= 0 {
			items[i].FoundColumns, items[i].FoundColumnsTotal = append(items[i].FoundColumns, c), total
		}
		return nil
	})
}

func (s *Store) markSameNames(ctx context.Context, items []Table, reach Reach) error {
	names := map[string]bool{}
	for _, t := range items {
		names[t.Name] = false
	}
	where, args, err := sq.And{sq.Expr("e.kind = 'dataset' AND e.name = ANY(?)", pq.Array(slices.Collect(maps.Keys(names)))), reach.on()}.ToSql()
	if err != nil {
		return fmt.Errorf("building the names: %w", err)
	}
	if where, err = sq.Dollar.ReplacePlaceholders(where); err != nil {
		return fmt.Errorf("building the names: %w", err)
	}
	twice, err := s.column(ctx, "SELECT e.name FROM catalog_entities e WHERE "+where+" GROUP BY e.name HAVING count(*) > 1", args...)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].SameName = slices.Contains(twice, items[i].Name)
	}
	return nil
}

// nameValues gives the values of the connection and domain filters the names
// people know.
func (s *Store) nameValues(ctx context.Context, counts listquery.Counts) error {
	for i, v := range counts.Filters["connection"] {
		_, counts.Filters["connection"][i].Label, _ = strings.Cut(v.Value, "/")
	}
	domains := counts.Filters["domain"]
	refs := make([]string, 0, len(domains))
	for _, d := range domains {
		refs = append(refs, d.Value)
	}
	return s.each(ctx, `SELECT reference, name FROM catalog_entities WHERE reference = ANY($1)`, func(rows *sql.Rows) error {
		var ref, name string
		if err := rows.Scan(&ref, &name); err != nil {
			return fmt.Errorf("reading the domains: %w", err)
		}
		if i := slices.IndexFunc(domains, func(v listquery.Value) bool { return v.Value == ref }); i >= 0 {
			domains[i].Label = name
		}
		return nil
	}, pq.Array(refs))
}

// Column is one column of a table as its list shows it.
type Column struct {
	Reference   string          `json:"reference"`
	Name        string          `json:"name"`
	DataType    string          `json:"data_type"`
	Nullable    bool            `json:"nullable"`
	Ordinal     int             `json:"ordinal"`
	Description string          `json:"description,omitempty"`
	Tags        json.RawMessage `json:"tags" swaggertype:"array,string"`
	Terms       json.RawMessage `json:"glossary_terms" swaggertype:"array,string"`
	// Versions has the version of each aspect somebody wrote.
	Versions map[string]Version `json:"versions"`
}

func columnsQuery(dataset string) listquery.SQL {
	return listquery.SQL{
		From: `catalog_entities e
			LEFT JOIN catalog_aspects d ON d.entity_id = e.id AND d.aspect = 'description'
			LEFT JOIN catalog_aspects t ON t.entity_id = e.id AND t.aspect = 'tags'
			LEFT JOIN catalog_aspects g ON g.entity_id = e.id AND g.aspect = 'glossary_terms'`,
		Reach: sq.Expr("e.kind = 'column' AND e.parent_id = (SELECT id FROM catalog_entities WHERE reference = ?)", dataset),
		Search: func(q string) sq.Sqlizer {
			return listquery.Contains(q, entityName, "e.data_type", "d.value #>> '{}'", "t.value #>> '{}'")
		},
		Named: []string{entityName},
		Filters: map[string]listquery.Filter{
			"description": {Column: "CASE WHEN d.value IS NULL THEN '" + valueNothing + "' ELSE '" + valueWritten + "' END"},
			"tag":         {Column: noValue("jsonb_array_elements_text(t.value)"), Array: true},
		},
		Sorts:   map[string]string{"position": "e.ordinal", fieldName: nameOrder, "type": "e.data_type"},
		Default: "e.ordinal", Tie: referenceColumn,
	}
}

// ColumnFields are the filters and orders of Columns.
func ColumnFields() listquery.Fields { return columnsQuery("").Fields() }

// Columns is a page of a table's columns. The caller has checked that the
// table may be seen.
func (s *Store) Columns(ctx context.Context, dataset string, req listquery.Request) ([]Column, listquery.Counts, error) {
	list := columnsQuery(dataset)
	items := []Column{}
	var counts listquery.Counts
	var versions map[string]map[string]Version
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { counts, err = list.Count(gctx, s.pool, req); return err })
	g.Go(func() (err error) { versions, err = s.Versions(gctx, dataset, true); return err })
	g.Go(func() error {
		q, err := list.Rows(req, referenceColumn, entityName, "e.data_type", "e.nullable", "e.ordinal",
			"COALESCE(d.value #>> '{}', '')", "COALESCE(t.value, '[]')", "COALESCE(g.value, '[]')")
		if err != nil {
			return err
		}
		return s.page(gctx, q, func(rows *sql.Rows) error {
			var c Column
			if err := rows.Scan(&c.Reference, &c.Name, &c.DataType, &c.Nullable, &c.Ordinal, &c.Description,
				(*[]byte)(&c.Tags), (*[]byte)(&c.Terms)); err != nil {
				return fmt.Errorf("reading a column: %w", err)
			}
			items = append(items, c)
			return nil
		})
	})
	if err := g.Wait(); err != nil {
		return nil, listquery.Counts{}, fmt.Errorf("reading the columns of %s: %w", dataset, err)
	}
	for i := range items {
		items[i].Versions = versions[items[i].Reference]
		if items[i].Versions == nil {
			items[i].Versions = map[string]Version{}
		}
	}
	return items, counts, nil
}

// Suggestion is something people wrote on other tables, and on how many.
type Suggestion struct {
	Value string `json:"value" example:"Loaded at"`
	Count int    `json:"count" example:"12"`
}

// The kinds of suggestions.
const (
	SuggestFacts    = "facts"
	SuggestHeadings = "headings"
)

const maxSuggestions = 100

// Suggestions are the names of facts, or the headings of notes, in use on the
// tables the caller reaches, the most used first.
func (s *Store) Suggestions(ctx context.Context, what string, reach Reach) ([]Suggestion, error) {
	value, aspect := "jsonb_object_keys(a.value)", catalog.AspectCustomProperties
	switch what {
	case SuggestFacts:
	case SuggestHeadings:
		value, aspect = "jsonb_array_elements(a.value) ->> 'category'", catalog.AspectContextDocuments
	default:
		return nil, fmt.Errorf("suggestions are for %s or %s: %w", SuggestFacts, SuggestHeadings, catalog.ErrInvalidAspect)
	}
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("v", "count(DISTINCT id)").
		FromSelect(sq.Select("e.id", value+" AS v").From("catalog_aspects a JOIN catalog_entities e ON e.id = a.entity_id").
			Where(sq.And{sq.Eq{"a.aspect": string(aspect), "e.kind": "dataset"}, reach.on()}), "x").
		Where("COALESCE(v, '') <> ''").GroupBy("v").OrderBy("2 DESC", "1").Limit(maxSuggestions)
	out := []Suggestion{}
	err := s.page(ctx, q, func(rows *sql.Rows) error {
		var v Suggestion
		if err := rows.Scan(&v.Value, &v.Count); err != nil {
			return fmt.Errorf("reading the suggestions: %w", err)
		}
		out = append(out, v)
		return nil
	})
	return out, err
}
