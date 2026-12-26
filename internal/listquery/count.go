package listquery

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	sq "github.com/Masterminds/squirrel"
)

// pass is one reading of the items a request matches, which counts several
// filters together.
type pass struct {
	of    Request
	names []string
	total int
	// fixed are the values each of names has of its own, and values its
	// values with their numbers.
	fixed  [][]string
	values [][]Value
}

// wholeList is the part of a pass that counts every item, and not by a filter.
const wholeList = -1

// runPass reads the numbers of one pass.
func (l SQL) runPass(ctx context.Context, db *sql.DB, p *pass) error {
	q, err := l.passSQL(p)
	if err != nil {
		return err
	}
	return l.Read(ctx, db, q, func(rows *sql.Rows) error {
		var part int
		var v Value
		if err := rows.Scan(&part, &v.Value, &v.Count); err != nil {
			return fmt.Errorf("counting the values of a list's filters: %w", err)
		}
		return p.take(part, v)
	})
}

// take keeps one number. A filter with values of its own has them already, in
// their order, and is told which one by its place.
func (p *pass) take(part int, v Value) error {
	if part == wholeList {
		p.total = v.Count
		return nil
	}
	if len(p.fixed[part]) == 0 {
		p.values[part] = append(p.values[part], v)
		return nil
	}
	at, err := strconv.Atoi(v.Value)
	if err != nil {
		return fmt.Errorf("counting the values of a list's filters: %w", err)
	}
	p.values[part][at].Count = v.Count
	return nil
}

// counting puts the statement of a pass together.
type counting struct {
	// items is a row for each item, with a column for each filter.
	items sq.SelectBuilder
	// sets are the columns the items are grouped by, and sums the numbers
	// beside them.
	sets, sums []string
	// parts read the numbers of one filter each from the groups.
	parts []func(isSet func(column string) string) string
}

// passSQL is the statement of a pass: the items once, grouped by the column of
// each filter in turn, and from those groups the values of each filter with
// their numbers, the most frequent first.
func (l SQL) passSQL(p *pass) (sq.SelectBuilder, error) {
	where, err := l.where(p.of)
	if err != nil {
		return sq.SelectBuilder{}, err
	}
	c := counting{items: l.from(sq.Select("1 AS one")).Where(where), sums: []string{"count(*) AS n"}}
	p.fixed, p.values = make([][]string, len(p.names)), make([][]Value, len(p.names))
	for i, name := range p.names {
		f := l.Filters[name].at(p.of.Zone)
		if f.Match != nil {
			p.fixed[i] = f.Fixed
		}
		for _, v := range p.fixed[i] {
			p.values[i] = append(p.values[i], Value{Value: v})
		}
		if err := c.add(i, f); err != nil {
			return sq.SelectBuilder{}, err
		}
	}
	if l.Bound > 0 {
		c.items = l.first(c.items)
	}
	return c.statement(), nil
}

func (c *counting) add(i int, f Filter) error {
	if f.Match != nil {
		return c.addFixed(i, f)
	}
	column, kind, from := fmt.Sprintf("v%d", i), "text", ""
	value := f.value(column)
	if f.Array {
		kind, from, value = "text[]", " CROSS JOIN LATERAL (SELECT DISTINCT v FROM unnest("+value+") v) facet", "facet.v"
	}
	c.items = c.items.Column("(" + f.Column + ")::" + kind + " AS " + column)
	c.sets = append(c.sets, column)
	c.parts = append(c.parts, func(isSet func(string) string) string {
		return fmt.Sprintf("(SELECT %d AS part, COALESCE(%s, '') AS value, sum(n)::bigint AS n FROM grouped%s WHERE %s GROUP BY 2 ORDER BY 3 DESC, 2 LIMIT %d)",
			i, value, from, isSet(column), maxFacet)
	})
	return nil
}

// addFixed counts each of a filter's own values by its condition.
func (c *counting) addFixed(i int, f Filter) error {
	for j, v := range f.Fixed {
		cond, err := f.Match([]string{v})
		if err != nil {
			return err
		}
		column := fmt.Sprintf("f%d_%d", i, j)
		c.items = c.items.Column(sq.ConcatExpr("(", cond, ") AS "+column))
		c.sums = append(c.sums, "count(*) FILTER (WHERE "+column+") AS "+column)
		c.parts = append(c.parts, func(isSet func(string) string) string {
			return fmt.Sprintf("SELECT %d, '%d', %s FROM grouped WHERE %s", i, j, column, isSet(""))
		})
	}
	return nil
}

// statement reads the groups. A group is told from the others by GROUPING,
// which has a bit for each column that is not grouped by, the last one lowest.
func (c *counting) statement() sq.SelectBuilder {
	part, sets, columns := "0", "()", ""
	if len(c.sets) > 0 {
		all := strings.Join(c.sets, ", ")
		part, sets, columns = "GROUPING("+all+")", "("+strings.Join(c.sets, "), (")+"), ()", ", "+all
	}
	isSet := func(column string) string {
		bits := 0
		for _, s := range c.sets {
			bits <<= 1
			if s != column {
				bits |= 1
			}
		}
		return fmt.Sprintf("part = %d", bits)
	}
	numbers := make([]string, 0, len(c.parts))
	numbers = append(numbers, fmt.Sprintf("SELECT %d AS part, '' AS value, n FROM grouped WHERE %s", wholeList, isSet("")))
	for _, p := range c.parts {
		numbers = append(numbers, p(isSet))
	}
	grouped := sq.Select(part+" AS part"+columns+", "+strings.Join(c.sums, ", ")).FromSelect(c.items, "items").GroupBy("GROUPING SETS (" + sets + ")")
	return build().Select("part", "value", "n").Prefix("WITH ?", sq.ConcatExpr("grouped AS (", grouped, ")")).
		From("("+strings.Join(numbers, " UNION ALL ")+") counted").OrderBy("part", "n DESC", "value")
}
