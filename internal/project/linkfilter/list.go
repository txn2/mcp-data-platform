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
	// that is only linked.
	own   string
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
// was written in: a project's knowledge page is not linked to it (#3334).
func (p *Projects) WithOwn(column string) *Projects {
	p.own = column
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

// inOne is the condition that an item is in one of these projects.
func (p *Projects) inOne(in []string) sq.Sqlizer {
	return sq.Expr("EXISTS (SELECT 1 FROM (?) pl WHERE pl.project_id = ANY(?::text[]))", p.held(), pq.Array(in))
}

// held is the projects one item is in.
func (p *Projects) held() sq.Sqlizer {
	links := "SELECT l.project_id FROM project_links l WHERE l.kind = ? AND l.item_id = " + p.column
	if p.own != "" {
		links += " UNION SELECT " + p.own
	}
	return sq.Expr(links, p.kind)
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
	rows, err := q.RunWith(db).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf(errCounting, err)
	}
	defer func() { _ = rows.Close() }()
	held, none := [][]string{}, 0
	for rows.Next() {
		var id string
		var in []string
		if err := rows.Scan(&id, pq.Array(&in)); err != nil {
			return nil, fmt.Errorf(errCounting, err)
		}
		if len(in) == 0 {
			none++
			continue
		}
		held = append(held, in)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errCounting, err)
	}
	return p.values(held, none, req.Filters[ProjectFilter]), nil
}

// countSQL reads each item the list would show without this filter, with the
// caller's projects it is in.
func (p *Projects) countSQL(list listquery.SQL, req listquery.Request) (sq.SelectBuilder, error) {
	others := req
	others.Filters = make(map[string][]string, len(req.Filters))
	for name, v := range req.Filters {
		if name != ProjectFilter {
			others.Filters[name] = v
		}
	}
	others.Page, others.PerPage = 1, countedItems
	list.Default, list.Tie, list.Best = "", "", nil
	others.Sort = ""
	q, err := list.Rows(others, p.column)
	if err != nil {
		return sq.SelectBuilder{}, fmt.Errorf(errCounting, err)
	}
	return q.Column(sq.Expr("ARRAY(SELECT pl.project_id FROM (?) pl WHERE pl.project_id = ANY(?::text[]))", p.held(), pq.Array(p.all))), nil
}

// countedItems bounds the items a filter's numbers are counted over.
const countedItems = 100_000

func (p *Projects) values(held [][]string, none int, chosen []string) []listquery.Value {
	out := []listquery.Value{}
	add := func(value, label string) {
		in, n := p.within(value), 0
		for _, h := range held {
			if slices.ContainsFunc(h, func(id string) bool { return slices.Contains(in, id) }) {
				n++
			}
		}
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
	return append(out, listquery.Value{Value: InNone, Label: "In no project", Count: none})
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
		return "In no project"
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
