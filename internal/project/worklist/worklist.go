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
	"net/http"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// The values of the due filter beside a day range: an open item past its day,
// due today, in the next 7 or 30 days counted from today, and one without a day.
const (
	dueLate  = "late"
	dueToday = "today"
	dueWeek  = "7d"
	dueMonth = "30d"
	dueNone  = "none"

	person = "person"
	me     = "me"

	week  = 7
	month = 30
)

// Service lists work items.
type Service struct {
	DB   *sql.DB
	Work *workitem.Service
	Now  func() time.Time
}

// Place is a project whose work is on the page.
type Place struct {
	Name string `json:"name" example:"Harbor Street"`
	// Status is active or archived: the work of an archived project is listed.
	Status string `json:"status" example:"active"`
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
}

// Scope is which work items a list is of.
type Scope struct {
	// Project is one project; "" is every project the reader opens.
	Project string
	// Archived lists the archive in place of the work in hand.
	Archived bool
}

// List is the page r asks for. A project the reader does not open is
// project.ErrNotFound.
func (s *Service) List(ctx context.Context, actor project.Actor, in Scope, r *http.Request) (*Page, error) {
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	opens := w.Projects()
	if in.Project != "" {
		opens = slices.DeleteFunc(opens, func(p project.Summary) bool { return p.ID != in.Project })
		if len(opens) == 0 {
			return nil, project.ErrNotFound
		}
	}
	list := s.items(in, opens)
	req, err := listquery.Read(r, list.Fields())
	if err != nil {
		return nil, err
	}
	for i, who := range req.Filters[person] {
		if who == me {
			req.Filters[person][i] = strings.ToLower(actor.Email)
		}
	}
	out := &Page{Projects: map[string]Place{}}
	if out.Counts, err = list.Count(ctx, s.DB, req); err != nil {
		return nil, err
	}
	ids, err := s.ids(ctx, list, req)
	if err != nil {
		return nil, err
	}
	if out.Items, err = w.Page(ctx, ids); err != nil {
		return nil, err
	}
	name(out, w, opens)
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
		out.Projects[it.Project] = Place{Name: names[it.Project].Name, Status: names[it.Project].Status, CanWrite: write, CanArchive: archive}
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
	worksql.Value("st", "w.page_id", worksql.State) + worksql.Value("asg", "w.page_id", worksql.Assignee) +
	worksql.Value("due", "w.page_id", worksql.Due) + worksql.Value("oc", "w.page_id", worksql.Outcome)

const (
	closedAt = "(CASE WHEN st.text_value = '" + worksql.Closed + "' THEN st.set_at END)"
	isOpen   = "COALESCE(st.text_value, '') <> '" + worksql.Closed + "'"
	dueText  = "COALESCE(due.text_value, '')"
	// order is the board's: Blocked first and Closed last, each column in its own.
	order = "array_position(ARRAY['blocked', 'todo', 'backlog', 'closed'], " + worksql.StateKey + ")"
	// byProject is the filter and the order by project.
	byProject = "project"
	// discussion is what was said on the item, which only its team reads.
	discussion = `(SELECT string_agg(concat_ws(' ', t.title, ev.body), ' ') FROM portal_threads t
	                 LEFT JOIN portal_thread_events ev ON ev.thread_id = t.id AND ev.deleted_at IS NULL
	                WHERE t.knowledge_page_id = w.page_id AND t.deleted_at IS NULL)`
)

// items is the work items of the projects opens names, as in says.
func (s *Service) items(in Scope, opens []project.Summary) listquery.SQL {
	ids := make([]string, 0, len(opens))
	for _, p := range opens {
		ids = append(ids, p.ID)
	}
	archived := "w.archived_at IS NULL"
	columns := []string{"pr.work_key || '-' || w.number", "pg.title", "pg.body", discussion}
	if in.Project == "" {
		columns = append(columns, "pr.name", "ep.title")
	}
	out := listquery.SQL{
		From: from, Interpreted: true,
		Search: func(text string) sq.Sqlizer { return listquery.Contains(text, columns...) },
		Filters: map[string]listquery.Filter{
			"epic": {Column: "w.epic_id"}, person: {Column: "asg.text_value"}, "state": {Column: worksql.StateKey},
			"due":     {Match: s.due, Fixed: []string{dueLate, dueToday, dueWeek, dueMonth, dueNone}},
			"outcome": {Column: "CASE WHEN " + isOpen + " THEN 'backlog' ELSE replace(oc.text_value, 'ato_work_', '') END"},
			"closed":  {Time: closedAt},
		},
		Sorts: map[string]string{
			"due": "NULLIF(" + dueText + ", '')", "title": "LOWER(pg.title)", "reference": "w.number", "person": listquery.ByName("NULLIF(asg.text_value, '')"),
			"state": order, "epic": "LOWER(ep.title)", "closed": closedAt, "changed": "GREATEST(pg.updated_at, w.changed_at)",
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
	out.Reach = sq.Expr("w.kind = 'work_item' AND w.project_id = ANY(?::text[]) AND "+archived, pq.Array(ids))
	return out
}

// due is the condition of the due filter's values: any of them.
func (s *Service) due(values []string) (sq.Sqlizer, error) {
	now := s.Now().UTC()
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
		default:
			return nil, &listquery.RefusedError{Msg: "due is late, today, 7d, 30d or none"}
		}
	}
	return or, nil
}
