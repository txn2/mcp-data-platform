// Package worklist is work items as one list (#3318, #3319, #3329): of one
// project or of every project the reader opens, on the board or in the archive,
// searched, filtered and sorted, with the number beside each filter's values.
//
// Every statement starts from the projects the reader opens at that moment, so
// a row, a total and a number hold only what they may see.
package worklist

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// The values of the due filter beside a day range: an open item past its day,
// due today, in the next 7 or 30 days counted from today, one without a day, and
// an open one without a start either, which a project's Timeline counts (#3594).
const (
	dueLate  = "late"
	dueToday = "today"
	dueWeek  = "7d"
	dueMonth = "30d"
	dueNone  = "none"
	undated  = "undated"

	person = "person"
	me     = "me"

	week  = 7
	month = 30
)

// MaxPage is the most work items one page has.
const MaxPage = listquery.MaxPerPage

// RefusedError is a filter, an order or a page the list cannot answer, in words
// for its caller.
type RefusedError = listquery.RefusedError

// Service lists work items.
type Service struct {
	DB   *sql.DB
	Work *workitem.Service
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Place is a project whose work is on the page.
type Place struct {
	Name string `json:"name" example:"Harbor Street"`
	// Status is active or archived: the work of an archived project is listed.
	Status string `json:"status" example:"active"`
	// Parent is the name of the project above, when the reader opens it.
	Parent string `json:"parent,omitempty" example:"Stores"`
	// CanWrite is whether the reader changes work here, and CanArchive whether
	// they archive it.
	CanWrite   bool `json:"can_write"`
	CanArchive bool `json:"can_archive"`
}

// Page is one page of work items.
type Page struct {
	Items []workitem.Item `json:"items"`
	listquery.Counts
	// Projects is each project the items are in, by id.
	Projects map[string]Place `json:"projects"`
	// Groups is each heading the matching items are under, those of every page,
	// in the order of the list; empty when the list is not grouped.
	Groups []Group `json:"groups"`
}

// Scope is which work items a list is of.
type Scope struct {
	// Project is one project; "" is every project the reader opens.
	Project string
	// Named are projects the caller names: one they do not open refuses the list,
	// where a filter passes over it.
	Named []string
	// Archived lists the archive in place of the work in hand.
	Archived bool
	// Skip passes over the first items of the list.
	Skip int
	// Attributes is a filter by the items' attributes, beside those q names.
	Attributes workattr.Filter
}

// asked is a list of the work its reader may see, and what they ask of it.
type asked struct {
	listquery.SQL
	req listquery.Request
	by  grouping
	// late is the condition of an open item past its day.
	late  sq.Sqlizer
	w     *workitem.Writer
	opens []project.Summary
}

// ask reads what q asks of the work items of in. A project the reader does not
// open is project.ErrNotFound.
func (s *Service) ask(ctx context.Context, actor project.Actor, in Scope, q url.Values) (*asked, error) {
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	a := &asked{w: w, opens: inTree(w.Projects())}
	if err := a.within(in); err != nil {
		return nil, err
	}
	attrs := in.Attributes
	attrs.Address = q["attr"]
	found, err := w.Found(ctx, in.Project, attrs)
	if err != nil {
		return nil, err
	}
	a.SQL = s.items(in, a.opens)
	where, args := found.Where()
	a.Reach = sq.And{a.Reach, sq.Expr("TRUE"+where, args...)}
	if a.req, err = listquery.ReadQuery(q, a.Fields()); err != nil {
		return nil, err
	}
	a.req.Skip = in.Skip
	a.resolve(actor, q.Get("sub_projects") == "true")
	if a.late, err = s.due([]string{dueLate}); err != nil {
		return nil, err
	}
	if err := a.closedIn(q.Get("closed_in"), s.now()); err != nil {
		return nil, err
	}
	return a, nil
}

// within keeps the projects of a scope. One it names that the reader does not
// open is project.ErrNotFound.
func (a *asked) within(in Scope) error {
	if in.Project != "" {
		a.opens = slices.DeleteFunc(a.opens, func(p project.Summary) bool { return p.ID != in.Project })
		if len(a.opens) == 0 {
			return project.ErrNotFound
		}
	}
	for _, id := range in.Named {
		if !slices.ContainsFunc(a.opens, func(p project.Summary) bool { return p.ID == id }) {
			return project.ErrNotFound
		}
	}
	return nil
}

// resolve puts the reader's address for "me", and the projects below those
// chosen when they are asked for.
func (a *asked) resolve(actor project.Actor, below bool) {
	if chosen := a.req.Filters[byProject]; below && len(chosen) > 0 {
		a.req.Filters[byProject] = a.below(chosen)
	}
	for i, who := range a.req.Filters[person] {
		if who == me {
			a.req.Filters[person][i] = strings.ToLower(actor.Email)
		}
	}
}

// closedIn leaves out the items closed before a time, and keeps every open one.
func (a *asked) closedIn(value string, now time.Time) error {
	if value == "" {
		return nil
	}
	p, err := listquery.Within(value, a.req.Zone, now)
	if err != nil {
		return err
	}
	a.Reach = sq.And{a.Reach, sq.Expr("("+isOpen+" OR st.set_at >= ?)", p.From)}
	a.orderFirst(closedLast)
	return nil
}

// List is the page q asks for, in the words of a list's address: beside those
// of listquery, group puts the items under headings, and closed_in leaves out
// the items closed before a time.
func (s *Service) List(ctx context.Context, actor project.Actor, in Scope, q url.Values) (*Page, error) {
	a, err := s.ask(ctx, actor, in, q)
	if err != nil {
		return nil, err
	}
	if by := q.Get("group"); by != "" {
		if err := a.group(by, s.now()); err != nil {
			return nil, err
		}
	}
	out, ids := &Page{Items: []workitem.Item{}, Projects: map[string]Place{}, Groups: []Group{}}, []string{}
	if len(a.opens) == 0 {
		out.Counts = listquery.Counts{Filters: map[string][]listquery.Value{}, Page: a.req.Page, PerPage: a.req.PerPage}
		return out, nil
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Counts, err = a.Count(gctx, s.DB, a.req); return err })
	g.Go(func() (err error) { out.Groups, err = s.groups(gctx, a); return err })
	g.Go(func() (err error) { ids, err = s.ids(gctx, a.SQL, a.req); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("list work items: %w", err)
	}
	if out.Items, err = a.w.Page(ctx, ids); err != nil {
		return nil, err
	}
	name(out, a.w, a.opens)
	return out, nil
}

// name fills in the projects of the page, and what a project is called in its
// filter.
func name(out *Page, w *workitem.Writer, opens []project.Summary) {
	names := make(map[string]project.Summary, len(opens))
	for _, p := range opens {
		names[p.ID] = p
	}
	for _, it := range out.Items {
		write, archive := w.May(it.Project)
		in := names[it.Project]
		out.Projects[it.Project] = Place{Name: in.Name, Status: in.Status, Parent: names[in.ParentID].Name, CanWrite: write, CanArchive: archive}
	}
	for i, v := range out.Filters[byProject] {
		out.Filters[byProject][i].Label = names[v.Value].Name
	}
}

func (s *Service) ids(ctx context.Context, list listquery.SQL, req listquery.Request) ([]string, error) {
	q, err := list.Rows(req, "w.page_id")
	if err != nil {
		return nil, err
	}
	ids := []string{}
	err = list.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("read work: %w", err)
		}
		ids = append(ids, id)
		return nil
	})
	return ids, err
}

var from = `project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL
	  LEFT JOIN portal_knowledge_pages ep ON ep.id = w.epic_id` +
	worksql.Values("w.page_id", worksql.Held{Alias: "st", Attr: worksql.State}, worksql.Held{Alias: "asg", Attr: worksql.Assignee},
		worksql.Held{Alias: byDue, Attr: worksql.Due}, worksql.Held{Alias: "oc", Attr: worksql.Outcome})

const (
	closedAt = "(CASE WHEN st.text_value = '" + worksql.Closed + "' THEN st.set_at END)"
	isOpen   = "COALESCE(st.text_value, '') <> '" + worksql.Closed + "'"
	dueText  = "COALESCE(due.text_value, '')"
	// noStart is asked for with undated alone, so no other list reads it.
	noStart = "NOT EXISTS (SELECT 1 FROM item_attribute_values v WHERE v.item_kind = 'knowledge_page' AND v.item_id = w.page_id AND v.attribute_id || '' = '" + worksql.Start + "' AND v.text_value <> '')"
	// order is the board's: Blocked first and Closed last, each column in its own.
	order = "array_position(ARRAY['blocked', 'todo', 'backlog', 'closed'], " + worksql.StateKey + ")"
	// byProject is the filter and the order by project.
	byProject = "project"
	byState   = "state"
	byDue     = "due"
	// discussion is what was said on the item, which only its team reads.
	discussion = `(SELECT string_agg(concat_ws(' ', t.title, ev.body), ' ') FROM portal_threads t
	                 LEFT JOIN portal_thread_events ev ON ev.thread_id = t.id AND ev.deleted_at IS NULL
	                WHERE t.knowledge_page_id = w.page_id AND t.deleted_at IS NULL)`
)

// items is the work items of the projects opens names, as in says.
func (s *Service) items(in Scope, opens []project.Summary) listquery.SQL {
	archived := "w.archived_at IS NULL"
	columns := []string{"pr.work_key || '-' || w.number", "pg.title", "pg.body", discussion}
	if in.Project == "" {
		columns = append(columns, "pr.name", "ep.title")
	}
	out := listquery.SQL{
		From: from, Interpreted: true,
		Search: func(text string) sq.Sqlizer { return listquery.Contains(text, columns...) },
		Named:  []string{"pg.title", columns[0]},
		Filters: map[string]listquery.Filter{
			"epic": {Column: "w.epic_id"}, person: {Column: "asg.text_value"}, byState: {Column: worksql.StateKey},
			byDue:     {Match: s.due, Fixed: []string{dueLate, dueToday, dueWeek, dueMonth, dueNone}},
			"outcome": {Column: "CASE WHEN " + isOpen + " THEN 'backlog' ELSE replace(oc.text_value, 'ato_work_', '') END"},
			"closed":  {Time: closedAt},
		},
		Sorts: map[string]string{
			byDue: "NULLIF(" + dueText + ", '')", "title": "LOWER(pg.title)", "reference": "w.number", "person": listquery.ByName("NULLIF(asg.text_value, '')"),
			byState: order, "epic": "LOWER(ep.title)", "closed": closedAt, "changed": "GREATEST(pg.updated_at, w.changed_at)",
		},
		Default: order + ", w.rank, w.number", Tie: "w.page_id",
	}
	if in.Archived {
		archived = "w.archived_at IS NOT NULL"
		out.Filters["archived"] = listquery.Filter{Time: "w.archived_at"}
		out.Sorts["archived"] = "w.archived_at"
		out.Default = "w.archived_at DESC"
	}
	if in.Project == "" {
		out.Filters[byProject] = listquery.Filter{Column: "w.project_id"}
		out.Sorts[byProject] = "LOWER(pr.name)"
	}
	out.Reach = sq.Expr("w.kind = 'work_item' AND w.project_id = ANY(?::text[]) AND "+archived, pq.Array(idsOf(opens)))
	return out
}

// due is the condition of the due filter's values: any of them.
func (s *Service) due(values []string) (sq.Sqlizer, error) {
	now := s.now().UTC()
	day := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	or := sq.Or{}
	for _, v := range values {
		switch v {
		case dueLate:
			or = append(or, sq.Expr(isOpen+" AND "+dueText+" <> '' AND "+dueText+" < ?", day(0)))
		case dueToday:
			or = append(or, sq.Expr(isOpen+" AND "+dueText+" = ?", day(0)))
		case dueWeek:
			or = append(or, sq.Expr(isOpen+" AND "+dueText+" >= ? AND "+dueText+" < ?", day(0), day(week)))
		case dueMonth:
			or = append(or, sq.Expr(isOpen+" AND "+dueText+" >= ? AND "+dueText+" < ?", day(0), day(month)))
		case dueNone:
			or = append(or, sq.Expr(dueText+" = ''"))
		case undated:
			or = append(or, sq.Expr(isOpen+" AND "+dueText+" = '' AND "+noStart))
		default:
			return nil, &listquery.RefusedError{Msg: "due is late, today, 7d, 30d, none or undated"}
		}
	}
	return or, nil
}
