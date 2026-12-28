package linkfilter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// How a list in the database is narrowed to projects and attributes (#3354):
// the same rules as Filter, as one more filter among the list's own.

// ProjectFilter is the name of the filter by project. Its values are a
// project's id, which takes in its sub-projects, "only:" and the id for the
// project itself, and InNone.
const (
	ProjectFilter = "project"
	onlyItself    = "only:"
	// InNone is an item in none of the projects the caller can open.
	InNone = "none"
)

// AttributeParam is the query parameter that filters by an attribute, once for
// each, in the form of attribute.Service.Address.
const AttributeParam = "attr"

// Trees is each project the caller on ctx can open, followed by the projects
// below it.
type Trees func(ctx context.Context) ([][]project.Ref, error)

// One process-wide source, installed at startup.
var trees atomic.Pointer[Trees]

// InstallTrees sets where the caller's projects are read; nil removes it.
func InstallTrees(s Trees) {
	install(&trees, s, s == nil)
}

// Projects is the filter by project of one list in the database.
type Projects struct {
	kind, column string
	// own is the column of the project an item was written in, "" for a kind
	// that is only linked, and ownItems the statement of the items of some.
	own, ownItems string

	trees [][]project.Ref
	all   []string
}

// ProjectsOf is the filter for a list of items of kind whose id is in column,
// over the projects the caller on ctx can open.
func ProjectsOf(ctx context.Context, kind, column string) (*Projects, error) {
	p := &Projects{kind: kind, column: column, all: []string{}}
	if s := trees.Load(); s != nil {
		var err error
		if p.trees, err = (*s)(ctx); err != nil {
			return nil, err
		}
	}
	for _, t := range p.trees {
		p.all = append(p.all, t[0].ID)
	}
	return p, nil
}

// WithOwn counts an item to the project named in column as well, the one it
// was written in: a project's knowledge page is not linked to it (#3334), nor
// is a file of its library (#3670). items reads the ids of those items, in
// brackets, for the projects in its one parameter.
func (p *Projects) WithOwn(column, items string) *Projects {
	p.own, p.ownItems = column, items
	return p
}

// IDs is the projects the caller can open.
func (p *Projects) IDs() []string { return p.all }

// Filter is the filter as the list's statement runs it.
func (p *Projects) Filter() listquery.Filter { return listquery.Filter{Match: p.match} }

// Keep drops from req each project the caller cannot open, or that is gone,
// and reports whether there was one: a list opened from an old link is
// answered without it rather than as if the project held nothing.
func (p *Projects) Keep(req *listquery.Request) (dropped bool) {
	given := req.Filters[ProjectFilter]
	kept := slices.DeleteFunc(slices.Clone(given), func(v string) bool { return v != InNone && p.within(v) == nil })
	if len(kept) == len(given) {
		return false
	}
	if req.Filters[ProjectFilter] = kept; len(kept) == 0 {
		delete(req.Filters, ProjectFilter)
	}
	return true
}

// within is the projects a value stands for, nil for one the caller cannot open.
func (p *Projects) within(value string) []string {
	id, itself := strings.CutPrefix(value, onlyItself)
	for _, t := range p.trees {
		if t[0].ID != id {
			continue
		}
		if itself {
			return []string{id}
		}
		out := make([]string, len(t))
		for i, ref := range t {
			out[i] = ref.ID
		}
		return out
	}
	return nil
}

func (p *Projects) match(values []string) (sq.Sqlizer, error) {
	or, in := sq.Or{}, []string{}
	for _, v := range values {
		if v == InNone {
			or = append(or, sq.Expr("NOT ?", p.inOne(p.all)))
			continue
		}
		in = append(in, p.within(v)...)
	}
	return append(or, p.inOne(in)), nil
}

// inOne is the condition that an item is in one of these projects. It is by the
// ids the projects hold, so that a project with a few items is answered from
// those and not by going through every item there is.
func (p *Projects) inOne(in []string) sq.Sqlizer {
	held, args := " IN (SELECT l.item_id FROM project_links l WHERE l.kind = ? AND l.project_id = ANY(?::text[])", []any{p.kind, pq.Array(in)}
	if p.ownItems != "" {
		held, args = held+" UNION ALL "+p.ownItems, append(args, pq.Array(in))
	}
	return sq.Expr(p.column+held+")", args...)
}

const errCounting = "counting the projects of a list: %w"

// Count is the number beside each project of the filter: the items the list
// would show with it chosen. A project with others below it has two values,
// with and without them. Only projects that hold an item of the list stand in it.
func (p *Projects) Count(ctx context.Context, db *sql.DB, list listquery.SQL, req listquery.Request) ([]listquery.Value, error) {
	if len(p.trees) == 0 {
		return []listquery.Value{}, nil
	}
	q, err := p.countSQL(list, req)
	if err != nil {
		return nil, err
	}
	held := []holding{}
	err = list.Read(ctx, db, q, func(rows *sql.Rows) error {
		var h holding
		held = append(held, h)
		return rows.Scan(pq.Array(&held[len(held)-1].in), &held[len(held)-1].items)
	})
	if err != nil {
		return nil, fmt.Errorf(errCounting, err)
	}
	return p.values(held, req.Filters[ProjectFilter]), nil
}

// holding is how many items of a list are in the same projects, none of them
// for the items in no project the caller can open.
type holding struct {
	in    []string
	items int
}

// countSQL counts the items the list would show without this filter by the
// caller's projects they are in.
func (p *Projects) countSQL(list listquery.SQL, req listquery.Request) (sq.SelectBuilder, error) {
	others := req
	others.Filters = make(map[string][]string, len(req.Filters))
	for name, v := range req.Filters {
		if name != ProjectFilter {
			others.Filters[name] = v
		}
	}
	list.Join = sq.ConcatExpr(orNothing(list.Join), sq.Expr(` LEFT JOIN (SELECT l.item_id, array_agg(DISTINCT l.project_id) AS projects
		FROM project_links l WHERE l.kind = ? AND l.project_id = ANY(?::text[]) GROUP BY l.item_id) in_projects ON in_projects.item_id = `+p.column, p.kind, pq.Array(p.all)))
	in := sq.Expr("COALESCE(in_projects.projects, '{}')")
	if p.own != "" {
		in = sq.Expr("COALESCE(in_projects.projects, '{}') || CASE WHEN "+p.own+" = ANY(?::text[]) THEN ARRAY["+p.own+"::text] ELSE '{}' END", pq.Array(p.all))
	}
	items, err := list.Items(others, sq.ConcatExpr("(", in, ")::text[] AS projects"))
	if err != nil {
		return sq.SelectBuilder{}, fmt.Errorf(errCounting, err)
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("projects", "count(*)").FromSelect(items, "items").GroupBy("projects"), nil
}

func orNothing(join sq.Sqlizer) sq.Sqlizer {
	if join == nil {
		return sq.Expr("")
	}
	return join
}

// itemsWhere counts the items whose projects fit.
func itemsWhere(held []holding, fits func(in []string) bool) int {
	n := 0
	for _, h := range held {
		if fits(h.in) {
			n += h.items
		}
	}
	return n
}

func (p *Projects) values(held []holding, chosen []string) []listquery.Value {
	out := []listquery.Value{}
	none := itemsWhere(held, func(in []string) bool { return len(in) == 0 })
	add := func(value, label string) {
		in := p.within(value)
		n := itemsWhere(held, func(ids []string) bool {
			return slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(in, id) })
		})
		if n > 0 || slices.Contains(chosen, value) {
			out = append(out, listquery.Value{Value: value, Label: label, Count: n})
		}
	}
	for _, t := range p.trees {
		add(t[0].ID, t[0].Name)
		if len(t) > 1 {
			add(onlyItself+t[0].ID, "Only "+t[0].Name+" itself")
		}
	}
	slices.SortStableFunc(out, func(a, b listquery.Value) int { return b.Count - a.Count })
	return append(out, listquery.Value{Value: InNone, Label: "Not in a project", Count: none})
}

// ValuesOf is the values of the filter an item in these projects has, for a
// list held in memory.
func (p *Projects) ValuesOf(in []project.Ref) []string {
	out := []string{}
	holds := func(id string) bool { return slices.ContainsFunc(in, func(r project.Ref) bool { return r.ID == id }) }
	for _, t := range p.trees {
		if slices.ContainsFunc(t, func(r project.Ref) bool { return holds(r.ID) }) {
			out = append(out, t[0].ID)
		}
		if len(t) > 1 && holds(t[0].ID) {
			out = append(out, onlyItself+t[0].ID)
		}
	}
	if len(out) == 0 {
		return []string{InNone}
	}
	return out
}

// Label is a value of the filter in words.
func (p *Projects) Label(value string) string {
	if value == InNone {
		return "Not in a project"
	}
	id, itself := strings.CutPrefix(value, onlyItself)
	for _, t := range p.trees {
		if t[0].ID == id && itself {
			return "Only " + t[0].Name + " itself"
		}
		if t[0].ID == id {
			return t[0].Name
		}
	}
	return value
}

// Attributed is the condition that an item of kind, whose id is in column,
// holds what the AttributeParam filters of r name. Without any it holds always.
func Attributed(ctx context.Context, r *http.Request, kind, column string) (sq.Sqlizer, error) {
	ids, narrows, err := AttributedIDs(ctx, r, kind)
	if err != nil {
		return nil, err
	}
	if !narrows {
		return sq.Expr("TRUE"), nil
	}
	return sq.Expr(column+" = ANY(?::text[])", pq.Array(ids)), nil
}

// AttributedIDs is the items of kind that hold what the AttributeParam filters
// of r name, and whether there is such a filter.
func AttributedIDs(ctx context.Context, r *http.Request, kind string) (ids []string, narrows bool, err error) {
	parts := r.URL.Query()[AttributeParam]
	if len(parts) == 0 {
		return nil, false, nil
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		return nil, true, fmt.Errorf("reading the attribute filters: %w", err)
	}
	ids, _, err = Filter{Attributes: raw}.IDs(ctx, kind)
	if _, refused := errors.AsType[*attribute.RefusedError](err); refused || errors.Is(err, ErrNoAttributes) {
		return nil, true, &listquery.RefusedError{Msg: err.Error()}
	}
	return ids, true, err
}
