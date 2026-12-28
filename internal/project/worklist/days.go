package worklist

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Days asks for the open work that is due between two days, both included. The
// days are texts such as 2026-12-27: a due date is a day and has no time zone.
type Days struct {
	From, To string
	// Mine is what is assigned to the reader, Team the other open work items,
	// and Epics the open epics.
	Mine, Team, Epics bool
	// Late adds what is assigned to the reader and was due before From.
	Late bool
	// Project keeps one project; "" is every active project the reader is on.
	Project string
}

// Dated is an open work item or epic with its due date.
type Dated struct {
	ID        string
	Reference string
	Title     string
	Project   project.Ref
	// Person has it: who a work item is assigned to, or who owns an epic.
	Person string
	Day    string
}

// Due is what Days asks for, each part in the order of its days.
type Due struct {
	Mine, Team, Epics []Dated
}

// DueBetween reads the open work due in a time. It holds active projects alone: the
// ones the reader is on the team of, or the one asked for, when they open it. A
// project they do not open is project.ErrNotFound.
func (s *Service) DueBetween(ctx context.Context, actor project.Actor, in Days) (*Due, error) {
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	ids, err := in.projects(w.Projects())
	if err != nil {
		return nil, err
	}
	out := &Due{}
	if len(ids) == 0 {
		return out, nil
	}
	me := strings.ToLower(actor.Email)
	from := in.From
	if in.Late {
		from = ""
	}
	g, ctx := errgroup.WithContext(ctx)
	read := func(asked bool, into *[]Dated, stmt string, args ...any) {
		if asked {
			g.Go(func() (err error) { *into, err = s.dated(ctx, stmt, append([]any{pq.Array(ids)}, args...)); return err })
		}
	}
	read(in.Mine && me != "", &out.Mine, workDays("="), from, in.To, me)
	read(in.Team, &out.Team, workDays("<>"), in.From, in.To, me)
	read(in.Epics, &out.Epics, epicDays, in.From, in.To)
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("read what is due: %w", err)
	}
	return out, nil
}

// projects is the ids of the projects of opens that are asked for.
func (in Days) projects(opens []project.Summary) ([]string, error) {
	if in.Project != "" && !slices.ContainsFunc(opens, func(p project.Summary) bool { return p.ID == in.Project }) {
		return nil, project.ErrNotFound
	}
	ids := []string{}
	for _, p := range opens {
		asked := p.Role != "" // an administrator opens every project, and is on some
		if in.Project != "" {
			asked = p.ID == in.Project
		}
		if asked && p.Status == project.StatusActive {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}

func (s *Service) dated(ctx context.Context, stmt string, args []any) ([]Dated, error) {
	rows, err := s.DB.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanDated(rows)
}

func scanDated(rows *sql.Rows) ([]Dated, error) {
	out := []Dated{}
	for rows.Next() {
		var d Dated
		var key string
		var number int
		if err := rows.Scan(&d.ID, &key, &number, &d.Title, &d.Project.ID, &d.Project.Name, &d.Person, &d.Day); err != nil {
			return nil, fmt.Errorf("row: %w", err)
		}
		d.Reference = workref.New(key, number)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("row: %w", err)
	}
	return out, nil
}

// datedFrom starts from the due dates of a time, $2 to $3, which the index on a
// value's text finds, and keeps the ones of the projects in $1.
const datedFrom = `SELECT w.page_id, pr.work_key, w.number, pg.title, w.project_id, pr.name, COALESCE(who.text_value, ''), d.text_value
	  FROM item_attribute_values d
	  JOIN project_work w ON w.page_id = d.item_id AND w.archived_at IS NULL
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL`

const datedWhere = `
	 WHERE d.item_kind = 'knowledge_page' AND d.position = 0 AND d.text_value <> '' AND d.text_value >= $2 AND d.text_value <= $3
	   AND w.project_id = ANY($1::text[])`

const datedOrder = ` ORDER BY d.text_value, pr.name, w.number`

// workDays is the open work items due in a time whose person is $4, or is not.
func workDays(is string) string {
	return datedFrom + worksql.Value("st", "w.page_id", worksql.State) + worksql.Value("who", "w.page_id", worksql.Assignee) + datedWhere +
		" AND d.attribute_id = '" + worksql.Due + "' AND w.kind = 'work_item' AND " + isOpen + " AND COALESCE(who.text_value, '') " + is + " $4" + datedOrder
}

// epicDays is the open epics due in a time.
var epicDays = datedFrom + worksql.Value("st", "w.page_id", worksql.EpicStatus) + worksql.Value("who", "w.page_id", worksql.EpicOwner) + datedWhere +
	" AND d.attribute_id = '" + worksql.EpicDue + "' AND w.kind = 'epic' AND COALESCE(st.text_value, '') NOT IN ('" + worksql.EpicClosed + "', '" + worksql.EpicArchived + "')" + datedOrder
