package listquery

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/nojit"
)

// A question mark is a parameter to the statement builder. One that is an
// operator, as of jsonb, is written twice.

// maxFacet is the most values one filter lists. A filter with more is searched
// in its own picker.
const maxFacet = 200

// TagsList is the column tags, a list of type jsonb, as a statement opens it
// with jsonb_array_elements_text. A value that is no list, JSON null among them,
// reads as an empty one: opened as it is, one such row fails the statement for
// every row in it (#3763).
const TagsList = "CASE WHEN jsonb_typeof(tags) = 'array' THEN tags ELSE '[]'::jsonb END"

// JSONList is TagsList for a column of another name, or one named with its table.
func JSONList(column string) string {
	return strings.ReplaceAll(TagsList, "tags", column)
}

// Filter is one filter of a list in the database. Column and the expressions
// of Sorts are written in this program and never come from a request.
type Filter struct {
	// Column is what the filter compares: a column or an expression over the
	// list's tables, of type text, or an array of text when Array is set.
	Column string
	Array  bool
	// Of works the value out from Column, for an expression that is slow to
	// run for every item: the items are counted by Column first.
	Of func(column string) string
	// Apart counts the filter in a statement of its own, for a column that is
	// not in the index the others are counted from. A search reads the whole
	// row, and counts it with them.
	Apart bool
	// Time is a column of type timestamptz, for a filter by time: its values
	// are the ones Within reads, and Fixed the ones to count, or the last
	// hour, day and week.
	Time string
	// Match takes the place of comparing Column, for a value that stands for a
	// condition, such as "failed" or "last 7 days".
	Match func(values []string) (sq.Sqlizer, error)
	// Fixed are the values to count when Match is set: each is counted by its
	// own condition.
	Fixed []string
	// Pick takes the place of comparing Column when values are chosen, for an
	// expression no index helps with. The numbers still count Column.
	Pick func(values []string) sq.Sqlizer
}

// SQL describes a list held in the database.
type SQL struct {
	// From is the list's tables: "portal_assets a JOIN ...".
	From string
	// Join is joined to From, for tables that take values. A filter's column
	// and an order may name its columns.
	Join sq.Sqlizer
	// Reach is what the caller may see. It is part of every statement, the
	// numbers included. A list everyone sees whole says so with sq.Expr("TRUE").
	Reach sq.Sqlizer
	// Search is the condition for the words that were typed.
	Search func(text string) sq.Sqlizer
	// Named are the expressions of what an item is called. While words are typed
	// and no order is chosen, the best match by name is first. A list in the
	// order of time has none.
	Named []string
	// Best orders by how else an item matches the words, after Named. It may be
	// nil for words that say nothing about it.
	Best    func(text string) sq.Sqlizer
	Filters map[string]Filter
	// Sorts are the expressions a person can order by.
	Sorts map[string]string
	// First, when it is set, is an expression that stands before every order: the
	// items it holds for come first.
	First sq.Sqlizer
	// Group, when it is set, is the order of the groups the items are shown in.
	// Every other order is that of the items within a group.
	Group string
	// Default is the order without one being chosen, and Tie the unique column
	// that keeps an item from standing on two pages.
	Default, Tie string
	// Interpreted is for a list over a large table with joins: the database
	// runs its statements as they are, since compiling them takes longer than
	// running them, reads the table with several processes, and holds what it
	// looks up in memory.
	Interpreted bool
	// Bound is where counting stops, for a list over a table that only grows:
	// Total is at most this, and a filter counts the first Bound items in the
	// Default order. 0 counts everything.
	Bound int
}

func notRead(err error) error { return fmt.Errorf("reading the list: %w", err) }

// Read runs a statement of the list, such as the one Rows built, and calls
// each for every row.
func (l SQL) Read(ctx context.Context, db *sql.DB, q sq.SelectBuilder, each func(*sql.Rows) error) error {
	if !l.Interpreted {
		return readRows(ctx, db, q, each)
	}
	return Interpreted(ctx, db, func(tx *sql.Tx) error { return readRows(ctx, tx, q, each) })
}

// Interpreted runs read as the statements of an Interpreted list are run, for
// the statements over a large table that are no list.
func Interpreted(ctx context.Context, db *sql.DB, read func(tx *sql.Tx) error) error {
	return nojit.Under(ctx, db, overLargeTable, read)
}

// overLargeTable is what Interpreted statements run with. A
// hash that several processes share is kept in /dev/shm, which is 64 MB in a
// container that does not say more, so each keeps its own.
const overLargeTable = nojit.Off + "; SET LOCAL work_mem = '16MB'; SET LOCAL parallel_tuple_cost = 0.01; SET LOCAL enable_parallel_hash = off"

func readRows(ctx context.Context, on sq.QueryerContext, q sq.SelectBuilder, each func(*sql.Rows) error) error {
	query, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("asking for the list: %w", err)
	}
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return notRead(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := each(rows); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return notRead(err)
	}
	return nil
}

// Fields are the filters and orders the list has.
func (l SQL) Fields() Fields {
	has := Fields{Filters: keys(l.Filters), Sorts: keys(l.Sorts)}
	for _, name := range has.Filters {
		if l.Filters[name].Time != "" {
			has.Times = append(has.Times, name)
		}
	}
	return has
}

func (l SQL) where(req Request) (sq.And, error) {
	if l.Reach == nil {
		return nil, fmt.Errorf("listquery: the list over %s does not say who may see it", l.From)
	}
	and := sq.And{l.Reach}
	if req.Query != "" && l.Search != nil {
		and = append(and, l.Search(req.Query))
	}
	for _, name := range keys(req.Filters) {
		f, ok := l.Filters[name]
		if !ok {
			return nil, refused("this list has no filter %q", name)
		}
		cond, err := f.at(req.Zone).cond(req.Filters[name])
		if err != nil {
			return nil, err
		}
		and = append(and, cond)
	}
	return and, nil
}

// value is what the filter compares, worked out from column.
func (f Filter) value(column string) string {
	if f.Of == nil {
		return column
	}
	return f.Of(column)
}

func (f Filter) cond(values []string) (sq.Sqlizer, error) {
	switch {
	case f.Match != nil:
		return f.Match(values)
	case f.Pick != nil:
		return f.Pick(values), nil
	case f.Array:
		return sq.Expr(f.value(f.Column)+" && ?::text[]", textArray(values)), nil
	default:
		// The empty value stands for "not filled in", which a column may hold
		// as NULL.
		return sq.Expr("COALESCE("+f.value(f.Column)+", '') = ANY(?::text[])", textArray(values)), nil
	}
}

func build() sq.StatementBuilderType { return sq.StatementBuilder.PlaceholderFormat(sq.Dollar) }

// from is q over the list's tables.
func (l SQL) from(q sq.SelectBuilder) sq.SelectBuilder {
	q = q.From(l.From)
	if l.Join != nil {
		q = q.JoinClause(l.Join)
	}
	return q
}

// Items is a statement of every item req matches, in no order, for a number the
// list counts in its own way. It goes into another statement.
func (l SQL) Items(req Request, column sq.Sqlizer) (sq.SelectBuilder, error) {
	where, err := l.where(req)
	if err != nil {
		return sq.SelectBuilder{}, err
	}
	return l.from(sq.Select().Column(column)).Where(where), nil
}

// Rows is the statement for the page the request asks for, selecting columns.
func (l SQL) Rows(req Request, columns ...string) (sq.SelectBuilder, error) {
	where, err := l.where(req)
	if err != nil {
		return sq.SelectBuilder{}, err
	}
	q := l.from(build().Select(columns...)).Where(where)
	if l.First != nil {
		q = q.OrderByClause(sq.ConcatExpr("(", l.First, ") DESC"))
	}
	if l.Group != "" {
		q = q.OrderBy(l.Group)
	}
	switch by, chosen := l.Sorts[req.Sort]; {
	case chosen && req.Desc:
		q = q.OrderBy(by + " DESC NULLS LAST")
	case chosen:
		q = q.OrderBy(by + " ASC NULLS LAST")
	case req.Query != "":
		q = l.bestFirst(q, req.Query)
	}
	if l.Default != "" {
		q = q.OrderBy(l.Default)
	}
	if l.Tie != "" {
		q = q.OrderBy(l.Tie)
	}
	return q.Limit(uint64(max(req.PerPage+req.past, 0))).Offset(uint64(max(req.offset(), 0))), nil
}

// Count reads what the list says beside its rows: how many match, how many
// there are, and the number beside each value of each filter. The items are
// read once for every filter nobody chose, and once more for each chosen one,
// whose own numbers leave it out. The statements run beside each other.
func (l SQL) Count(ctx context.Context, db *sql.DB, req Request) (Counts, error) {
	out := Counts{Filters: map[string][]Value{}, Page: req.Page, PerPage: req.PerPage}
	passes := l.passes(req)
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(countsAtOnce)
	for i := range passes {
		g.Go(func() error { return l.runPass(ctx, db, &passes[i]) })
	}
	if l.Bound > 0 {
		g.Go(func() (err error) {
			out.Total, out.Capped, err = l.number(ctx, db, req)
			return err
		})
	}
	if req.Narrowed() {
		g.Go(func() (err error) {
			out.All, _, err = l.number(ctx, db, Request{})
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("counting the list: %w", err)
	}
	if l.Bound == 0 {
		out.Total = passes[0].total
	}
	if !req.Narrowed() {
		out.All = out.Total
	}
	for _, p := range passes {
		for i, name := range p.names {
			out.Filters[name] = keepChosen(p.values[i], req.Filters[name])
		}
	}
	return out, nil
}

// passes is what Count reads: first the items req matches, for the filters
// nobody chose, and then once more for each filter that needs its own.
func (l SQL) passes(req Request) []pass {
	out := []pass{{of: req}}
	for _, name := range keys(l.Filters) {
		if chosen := len(req.Filters[name]) > 0; chosen || l.Filters[name].Apart && req.Query == "" {
			out = append(out, pass{of: req.without(name), names: []string{name}})
			continue
		}
		out[0].names = append(out[0].names, name)
	}
	return out
}

// countsAtOnce bounds the connections one list takes from the pool.
const countsAtOnce = 4

// number counts what req matches, and reports whether it stopped at Bound.
func (l SQL) number(ctx context.Context, db *sql.DB, req Request) (n int, capped bool, err error) {
	where, err := l.where(req)
	if err != nil {
		return 0, false, err
	}
	q := l.from(build().Select("count(*)")).Where(where)
	if l.Bound > 0 {
		q = build().Select("count(*)").FromSelect(l.from(sq.Select("1")).Where(where).Limit(uint64(l.Bound)+1), "counted")
	}
	err = l.Read(ctx, db, q, func(rows *sql.Rows) error { return rows.Scan(&n) })
	if l.Bound > 0 && n > l.Bound {
		return l.Bound, true, err
	}
	return n, false, err
}

// first is q over the items a filter counts.
func (l SQL) first(q sq.SelectBuilder) sq.SelectBuilder {
	if l.Default != "" {
		q = q.OrderBy(l.Default)
	}
	return q.Limit(uint64(max(l.Bound, 0)))
}

func textArray(values []string) any { return pq.Array(values) }
