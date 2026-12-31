package worklist

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Which work items a report counts, by where they stand.
const (
	StatesOpen   = "open"
	StatesClosed = "closed"
	StatesAny    = "any"
)

// inStates is the values of the state filter each of them stands for.
var inStates = map[string][]string{
	StatesOpen: {workitem.StateBacklog, workitem.StateTodo, workitem.StateBlocked}, StatesClosed: {workitem.StateClosed}, StatesAny: nil,
}

// Reporting is which work items a report counts (#3739).
type Reporting struct {
	// Project keeps one project with its sub-projects; "" is every project.
	Project string
	// States is open, closed or any.
	States string
	// From and To are days, either left out: the ones a closed item was closed
	// on, and the ones any other was created on.
	From, To string
	// Zone is the time zone the days, weeks and months are in.
	Zone string
}

// Reported is the work items of a report: those the list has for the same
// filters, from the projects its reader opens now, counted in another way.
type Reported struct {
	*asked
	s *Service
	// every is the items without the filters: what there is to report of.
	every sq.Sqlizer
}

// Report reads what a report is of. A project the reader does not open is
// project.ErrNotFound.
func (s *Service) Report(ctx context.Context, actor project.Actor, of Reporting) (*Reported, error) {
	in, q, err := of.query()
	if err != nil {
		return nil, err
	}
	a, err := s.ask(ctx, actor, in, q)
	if err != nil {
		return nil, err
	}
	r := &Reported{asked: a, s: s, every: a.Reach}
	if days := of.days(); days != "" && of.States != StatesClosed {
		if err := r.created(days); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// days is the days of the report as a filter has them, "" for every day.
func (of *Reporting) days() string {
	if of.From+of.To == "" {
		return ""
	}
	return of.From + ".." + of.To
}

// query is what the list is asked for the report's items.
func (of *Reporting) query() (Scope, url.Values, error) {
	in, q := Scope{}, url.Values{"tz": {of.Zone}}
	states, known := inStates[of.States]
	if !known {
		return in, nil, &listquery.RefusedError{Msg: "states is open, closed or any"}
	}
	if len(states) > 0 {
		q["f."+byState] = states
	}
	if of.Project != "" {
		in.Named = []string{of.Project}
		q["f."+byProject], q["sub_projects"] = in.Named, []string{"true"}
	}
	if days := of.days(); days != "" && of.States == StatesClosed {
		q["f.closed"] = []string{days}
	}
	return in, q, nil
}

// created keeps the items created in a time.
func (r *Reported) created(days string) error {
	p, err := listquery.Within(days, r.req.Zone, r.s.now())
	if err != nil {
		return err
	}
	in := sq.And{r.Reach}
	if !p.From.IsZero() {
		in = append(in, sq.Expr("pg.created_at >= ?", p.From))
	}
	if !p.To.IsZero() {
		in = append(in, sq.Expr("pg.created_at < ?", p.To))
	}
	r.Reach = in
	return nil
}

// Projects is the ids of the projects the report is over.
func (r *Reported) Projects() []string {
	ids := idsOf(r.opens)
	if chosen := r.req.Filters[byProject]; len(chosen) > 0 {
		return slices.DeleteFunc(ids, func(id string) bool { return !slices.Contains(chosen, id) })
	}
	return ids
}

// Zone is the time zone the report's days are in.
func (r *Reported) Zone() *time.Location { return r.req.Zone }

// AnyIn reports whether one of the projects has a work item, whatever the
// report's states and days are.
func (r *Reported) AnyIn(ctx context.Context, projects []string) (bool, error) {
	all := r.SQL
	all.Reach = sq.And{r.every, sq.Expr(inProject+" = ANY(?::text[])", pq.Array(projects))}
	q, err := all.Items(listquery.Request{}, sq.Expr("1"))
	if err != nil {
		return false, err
	}
	there := false
	err = r.Read(ctx, r.s.DB, q.Limit(1).PlaceholderFormat(sq.Dollar), func(*sql.Rows) error { there = true; return nil })
	return there, err
}

// What the items of a report are by, beside their attributes and their
// project's.
const (
	ByPerson       = person
	ByProject      = byProject
	ByEpic         = "epic"
	ByState        = byState
	ByCreatedWeek  = "created_week"
	ByCreatedMonth = "created_month"
	ByClosedWeek   = "closed_week"
	ByClosedMonth  = "closed_month"
)

const (
	// weekOf is the Monday of a time's week and monthOf its month, where it is.
	weekOf  = "COALESCE(to_char(date_trunc('week', %s AT TIME ZONE ?::text), 'YYYY-MM-DD'), '')"
	monthOf = "COALESCE(to_char(%s AT TIME ZONE ?::text, 'YYYY-MM'), '')"

	createdAt = "pg.created_at"
	// inProject is the project an item is in.
	inProject = "w.project_id"
)

// keys is the key of an item for each of them, "" for none.
var keys = map[string]string{
	ByPerson: personKey, ByProject: inProject, ByEpic: "COALESCE(w.epic_id, '')", ByState: worksql.StateKey,
}

// timed is the same for a time, whose key depends on the time zone.
var timed = map[string]string{
	ByCreatedWeek: fmt.Sprintf(weekOf, createdAt), ByCreatedMonth: fmt.Sprintf(monthOf, createdAt),
	ByClosedWeek: fmt.Sprintf(weekOf, closedAt), ByClosedMonth: fmt.Sprintf(monthOf, closedAt),
}

// Held is an attribute of work items, and where they have it.
type Held struct {
	ID string
	// On is the projects its group is on in, and Everywhere a group that every
	// work item has. A value an item was given while its project had the group
	// says nothing once it has not.
	On         []string
	Everywhere bool
}

// By is what the items are counted by: one of the keys, an attribute they hold
// or what their projects hold of one, by project. The zero one is nothing.
type By struct {
	Key  string
	Held *Held
	Of   map[string]string
}

// Counting is how the items are counted.
type Counting struct {
	Row, Column By
	// Sum is added up; nil counts the items alone. Of an amount of money it
	// leaves out the items that hold one in another currency.
	Sum      *Held
	Currency string
}

// Sum is the items with one row and one column.
type Sum struct {
	Row, Column string
	Count       int
	// Added is what they add up to, as a decimal number.
	Added string
}

// reading is a statement over the items with what else is read of each.
type reading struct {
	held []sq.Sqlizer
	join []sq.Sqlizer
	zone string
}

// attribute is a column of what an item holds of an attribute. An item's values
// are read once for all of them, by the item.
func (r *reading) attribute(h *Held, column string) sq.Sqlizer {
	name := "a" + strconv.Itoa(len(r.held))
	r.held = append(r.held, sq.Expr("max(v."+column+") FILTER (WHERE v.attribute_id = ?) AS "+name, h.ID))
	if h.Everywhere {
		return sq.Expr("own." + name)
	}
	return sq.Expr("(CASE WHEN "+inProject+" = ANY(?::text[]) THEN own."+name+" END)", pq.Array(h.On))
}

// key is what an item is counted by.
func (r *reading) key(by By) sq.Sqlizer {
	switch {
	case by.Held != nil:
		return sq.ConcatExpr("COALESCE(", r.attribute(by.Held, "text_value"), ", '')")
	case by.Of != nil:
		ids, held := make([]string, 0, len(by.Of)), make([]string, 0, len(by.Of))
		for id, v := range by.Of {
			ids, held = append(ids, id), append(held, v)
		}
		as := "p" + strconv.Itoa(len(r.join))
		r.join = append(r.join, sq.Expr(" LEFT JOIN unnest(?::text[], ?::text[]) AS "+as+"(project, held) ON "+as+".project = "+inProject, pq.Array(ids), pq.Array(held)))
		return sq.Expr("COALESCE(" + as + ".held, '')")
	case timed[by.Key] != "":
		return sq.Expr(timed[by.Key], r.zone)
	case keys[by.Key] != "":
		return sq.Expr(keys[by.Key])
	}
	return sq.Expr("''")
}

// over is the list with what was read of each item, and the items keep holds
// for.
func (r *reading) over(l listquery.SQL, keep sq.And) listquery.SQL {
	parts := make([]any, 0, len(r.join))
	for _, j := range r.join {
		parts = append(parts, j)
	}
	if len(r.held) > 0 {
		parts = append(parts, " LEFT JOIN LATERAL (SELECT ", commas(r.held), " FROM item_attribute_values v WHERE v.item_kind = 'work_item' AND v.item_id = w.page_id AND v.position = 0) own ON TRUE")
	}
	if len(parts) > 0 {
		l.Join = sq.ConcatExpr(parts...)
	}
	l.Reach = keep
	return l
}

func commas(list []sq.Sqlizer) sq.Sqlizer {
	parts := make([]any, 0, len(list))
	for i, one := range list {
		if i > 0 {
			parts = append(parts, ", ")
		}
		parts = append(parts, one)
	}
	return sq.ConcatExpr(parts...)
}

// At is one figure of a report by what its row and its column are, nil for all
// of them.
type At struct{ Row, Column *string }

// figure is what is read for the items one figure counts, and what they are kept
// by: the currency that is added up, its row and its column.
func (r *Reported) figure(c Counting, at At) (*reading, sq.And) {
	from, keep := &reading{zone: r.req.Zone.String()}, sq.And{r.Reach}
	if c.Sum != nil && c.Currency != "" {
		keep = append(keep, sq.ConcatExpr("COALESCE(", from.attribute(c.Sum, "currency"), ", '') IN ('', ", sq.Expr("?", c.Currency), ")"))
	}
	if at.Row != nil {
		keep = append(keep, sq.ConcatExpr(from.key(c.Row), sq.Expr(" = ?", *at.Row)))
	}
	if at.Column != nil {
		keep = append(keep, sq.ConcatExpr(from.key(c.Column), sq.Expr(" = ?", *at.Column)))
	}
	return from, keep
}

// Sums counts the items by row and column, and adds up what is asked for.
func (r *Reported) Sums(ctx context.Context, c Counting, each func(Sum)) error {
	q, err := r.added(c)
	if err != nil {
		return err
	}
	return r.Read(ctx, r.s.DB, q, func(rows *sql.Rows) error {
		var s Sum
		if err := rows.Scan(&s.Row, &s.Column, &s.Count, &s.Added); err != nil {
			return fmt.Errorf("add up work items: %w", err)
		}
		each(s)
		return nil
	})
}

// added is the statement of Sums.
func (r *Reported) added(c Counting) (sq.SelectBuilder, error) {
	from, keep := r.figure(c, At{})
	row, column, added := from.key(c.Row), from.key(c.Column), sq.Expr("0::numeric")
	if c.Sum != nil {
		added = from.attribute(c.Sum, "number_value")
	}
	items, err := from.over(r.SQL, keep).Items(r.req, sq.ConcatExpr(row, " AS down, ", column, " AS across, ", added, " AS added"))
	if err != nil {
		return items, fmt.Errorf("add up work items: %w", err)
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("down", "across", "count(*)", "COALESCE(SUM(added), 0)::text").
		FromSelect(items, "items").GroupBy("down", "across"), nil
}

// Currencies is the currencies the items' amounts are in.
func (r *Reported) Currencies(ctx context.Context, of *Held) ([]string, error) {
	q, err := r.differing(of)
	if err != nil {
		return nil, err
	}
	out := []string{}
	return out, r.Read(ctx, r.s.DB, q, func(rows *sql.Rows) error {
		var c string
		if err := rows.Scan(&c); err != nil {
			return fmt.Errorf("read the currencies of work items: %w", err)
		}
		out = append(out, c)
		return nil
	})
}

// differing is the statement of Currencies.
func (r *Reported) differing(of *Held) (sq.SelectBuilder, error) {
	from, keep := r.figure(Counting{}, At{})
	in := from.attribute(of, "currency")
	items, err := from.over(r.SQL, keep).Items(r.req, sq.ConcatExpr("COALESCE(", in, ", '') AS currency"))
	if err != nil {
		return items, fmt.Errorf("read the currencies of work items: %w", err)
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("DISTINCT currency").FromSelect(items, "items").Where("currency <> ''").OrderBy("currency"), nil
}

// Page is some of the items a figure counts, in the order of the list, and how
// many there are.
func (r *Reported) Page(ctx context.Context, c Counting, at At, skip, limit int) (items []workitem.Item, total int, err error) {
	from, keep := r.figure(c, at)
	list := from.over(r.SQL, keep)
	n, err := list.Items(r.req, sq.Expr("count(*)"))
	if err != nil {
		return nil, 0, fmt.Errorf("count work items: %w", err)
	}
	var ids []string
	both, bctx := errgroup.WithContext(ctx)
	both.Go(func() error {
		return r.Read(bctx, r.s.DB, n.PlaceholderFormat(sq.Dollar), func(rows *sql.Rows) error { return rows.Scan(&total) })
	})
	both.Go(func() (err error) {
		ids, err = r.some(bctx, list, skip, limit)
		return err
	})
	if err := both.Wait(); err != nil {
		return nil, 0, fmt.Errorf("read the work items a report counts: %w", err)
	}
	items, err = r.ByID(ctx, ids)
	return items, total, err
}

// IDs is every item the report counts, in the order of the list.
func (r *Reported) IDs(ctx context.Context, c Counting) ([]string, error) {
	from, keep := r.figure(c, At{})
	return r.some(ctx, from.over(r.SQL, keep), 0, math.MaxInt32)
}

func (r *Reported) some(ctx context.Context, list listquery.SQL, skip, limit int) ([]string, error) {
	req := r.req
	req.Page, req.PerPage, req.Skip = 1, limit, max(skip, 0)
	return r.s.ids(ctx, list, req)
}

// ByID is the items with ids, as the list shows them, in that order.
func (r *Reported) ByID(ctx context.Context, ids []string) ([]workitem.Item, error) {
	return r.w.Page(ctx, ids)
}
