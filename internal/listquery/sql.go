package listquery

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

// A question mark is a parameter to the statement builder. One that is an
// operator, as of jsonb, is written twice.

// maxFacet is the most values one filter lists. A filter with more is searched
// in its own picker.
const maxFacet = 200

// Filter is one filter of a list in the database. Column and the expressions
// of Sorts are written in this program and never come from a request.
type Filter struct {
	// Column is what the filter compares: a column or an expression over the
	// list's tables, of type text, or an array of text when Array is set.
	Column string
	Array  bool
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
	// Best orders by how well an item matches the words, used while searching
	// when no order was chosen.
	Best    func(text string) sq.Sqlizer
	Filters map[string]Filter
	// Sorts are the expressions a person can order by.
	Sorts map[string]string
	// Default is the order without one being chosen, and Tie the unique column
	// that keeps an item from standing on two pages.
	Default, Tie string
	// Interpreted keeps the database from compiling the list's statements,
	// for one over a large table with joins: compiling them takes longer than
	// running them.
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
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return notRead(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SET LOCAL jit = off"); err != nil {
		return notRead(err)
	}
	return readRows(ctx, tx, q, each)
}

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

// Contains is the condition that every word of text is in one of the columns,
// in any letters. A percent sign and an underscore stand for themselves.
func Contains(text string, columns ...string) sq.Sqlizer {
	joined := "concat_ws(E'\\n', " + strings.Join(columns, ", ") + ")"
	words := strings.Fields(text)
	and := make(sq.And, 0, len(words))
	for _, w := range words {
		and = append(and, sq.Expr(joined+" ILIKE ?", "%"+likeText.Replace(w)+"%"))
	}
	return and
}

var likeText = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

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

func (f Filter) cond(values []string) (sq.Sqlizer, error) {
	switch {
	case f.Match != nil:
		return f.Match(values)
	case f.Pick != nil:
		return f.Pick(values), nil
	case f.Array:
		return sq.Expr(f.Column+" && ?::text[]", textArray(values)), nil
	default:
		// The empty value stands for "not filled in", which a column may hold
		// as NULL.
		return sq.Expr("COALESCE("+f.Column+", '') = ANY(?::text[])", textArray(values)), nil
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

// Rows is the statement for the page the request asks for, selecting columns.
func (l SQL) Rows(req Request, columns ...string) (sq.SelectBuilder, error) {
	where, err := l.where(req)
	if err != nil {
		return sq.SelectBuilder{}, err
	}
	q := l.from(build().Select(columns...)).Where(where)
	switch by, chosen := l.Sorts[req.Sort]; {
	case chosen && req.Desc:
		q = q.OrderBy(by + " DESC NULLS LAST")
	case chosen:
		q = q.OrderBy(by + " ASC NULLS LAST")
	case req.Query != "" && l.Best != nil:
		q = q.OrderByClause(l.Best(req.Query))
	}
	if l.Default != "" {
		q = q.OrderBy(l.Default)
	}
	if l.Tie != "" {
		q = q.OrderBy(l.Tie)
	}
	return q.Limit(uint64(max(req.PerPage, 0))).Offset(uint64(max(req.offset(), 0))), nil
}

// Count reads what the list says beside its rows: how many match, how many
// there are, and the number beside each value of each filter. The statements
// run beside each other.
func (l SQL) Count(ctx context.Context, db *sql.DB, req Request) (Counts, error) {
	out := Counts{Filters: map[string][]Value{}, Page: req.Page, PerPage: req.PerPage}
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(countsAtOnce)
	g.Go(func() (err error) {
		out.Total, out.Capped, err = l.number(ctx, db, req)
		return err
	})
	if req.Narrowed() {
		g.Go(func() (err error) {
			out.All, _, err = l.number(ctx, db, Request{})
			return err
		})
	}
	names := keys(l.Filters)
	values := make([][]Value, len(names))
	for i, name := range names {
		g.Go(func() (err error) {
			values[i], err = l.values(ctx, db, req, name)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("counting the list: %w", err)
	}
	if !req.Narrowed() {
		out.All = out.Total
	}
	for i, name := range names {
		out.Filters[name] = values[i]
	}
	return out, nil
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

func (l SQL) values(ctx context.Context, db *sql.DB, req Request, name string) ([]Value, error) {
	f, others := l.Filters[name].at(req.Zone), req.without(name)
	if f.Match != nil {
		return l.fixed(ctx, db, others, f, req.Filters[name])
	}
	where, err := l.where(others)
	if err != nil {
		return nil, err
	}
	column := "(" + f.Column + ")"
	if f.Array {
		column = "facet.v"
	}
	over := func(q sq.SelectBuilder) sq.SelectBuilder {
		q = l.from(q)
		if f.Array {
			q = q.JoinClause("CROSS JOIN LATERAL (SELECT DISTINCT v FROM unnest(" + f.Column + ") v) facet")
		}
		return q.Where(where)
	}
	q := over(build().Select("COALESCE("+column+", '') AS value", "count(*)"))
	if l.Bound > 0 {
		q = build().Select("value", "count(*)").FromSelect(l.first(over(sq.Select("COALESCE("+column+", '') AS value"))), "counted")
	}
	q = q.GroupBy("1").OrderBy("2 DESC", "1").Limit(maxFacet)
	var out []Value
	err = l.Read(ctx, db, q, func(rows *sql.Rows) error {
		out = append(out, Value{})
		return rows.Scan(&out[len(out)-1].Value, &out[len(out)-1].Count)
	})
	if err != nil {
		return nil, fmt.Errorf("counting the values of %s: %w", name, err)
	}
	return keepChosen(out, req.Filters[name]), nil
}

// fixed counts each of a filter's own values in one statement.
func (l SQL) fixed(ctx context.Context, db *sql.DB, others Request, f Filter, chosen []string) ([]Value, error) {
	if len(f.Fixed) == 0 {
		return keepChosen(nil, chosen), nil
	}
	where, err := l.where(others)
	if err != nil {
		return nil, err
	}
	q, inner := l.from(build().Select()).Where(where), l.from(sq.Select()).Where(where)
	out := make([]Value, len(f.Fixed))
	into := make([]any, len(f.Fixed))
	for i, v := range f.Fixed {
		cond, err := f.Match([]string{v})
		if err != nil {
			return nil, err
		}
		q = q.Column(sq.ConcatExpr("count(*) FILTER (WHERE ", cond, ")"))
		inner = inner.Column(sq.ConcatExpr("(", cond, fmt.Sprintf(") AS v%d", i)))
		out[i].Value, into[i] = v, &out[i].Count
	}
	if l.Bound > 0 {
		q = build().Select().FromSelect(l.first(inner), "counted")
		for i := range f.Fixed {
			q = q.Column(fmt.Sprintf("count(*) FILTER (WHERE v%d)", i))
		}
	}
	if err := l.Read(ctx, db, q, func(rows *sql.Rows) error { return rows.Scan(into...) }); err != nil {
		return nil, fmt.Errorf("counting a filter's values: %w", err)
	}
	return keepChosen(out, chosen), nil
}

func textArray(values []string) any { return pq.Array(values) }
