package planned

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// The parts of the statements. $1 is the projects, which the caller has found the
// reader opens, so a row is one they may read.
const (
	workFrom = `
	  FROM project_work w
	  JOIN projects pr ON pr.id = w.project_id
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL`
	itemWhere = `
	 WHERE w.kind = 'work_item' AND w.archived_at IS NULL AND w.project_id = ANY($1)`

	// started and due are the days of a row, NULL for none, as itemHeld and
	// epicHeld join them.
	started = "NULLIF(beg.text_value, '')"
	due     = "NULLIF(due.text_value, '')"

	openItem = "COALESCE(st.text_value, '') <> '" + worksql.Closed + "'"
	openEpic = "COALESCE(st.text_value, '') NOT IN ('" + worksql.EpicClosed + "', '" + worksql.EpicArchived + "')"

	byStart = `
	 ORDER BY COALESCE(` + started + ", " + due + ", '9999'), " + due + " NULLS LAST, w.number, w.page_id"
)

var (
	itemHeld = worksql.Values("w.page_id",
		worksql.Held{Alias: "st", Attr: worksql.State}, worksql.Held{Alias: "asg", Attr: worksql.Assignee},
		worksql.Held{Alias: "beg", Attr: worksql.Start}, worksql.Held{Alias: "due", Attr: worksql.Due})
	epicHeld = worksql.Values("w.page_id",
		worksql.Held{Alias: "st", Attr: worksql.EpicStatus}, worksql.Held{Alias: "asg", Attr: worksql.EpicOwner},
		worksql.Held{Alias: "beg", Attr: worksql.EpicStart}, worksql.Held{Alias: "due", Attr: worksql.EpicDue})
)

// inTime is a row with a day in the time a asks for. One that starts and has no
// due date goes on while it is open, and has the day it starts alone once it is
// closed. The two days are taken by their order, which a server of a release that
// knows no start date can turn around.
func inTime(st *worksql.Statement, a *Ask, open string) string {
	first, last := st.Arg(a.First), st.Arg(a.Last)
	return "(LEAST(" + started + ", " + due + ") <= " + last + " AND (GREATEST(" + started + ", " + due + ") >= " + first + " OR (" + due + " IS NULL AND " + open + ")))"
}

// ownOnly keeps the work of the person in asks for alone, if it does.
func (in *within) ownOnly(st *worksql.Statement, theirs string) {
	if in.own != "" {
		st.Where(theirs, in.own, worksql.EndHeld)
	}
}

func itemsSQL(in *within, a *Ask) (stmt string, values []any) {
	st := &worksql.Statement{Args: []any{pq.Array(in.work)}}
	in.ownOnly(st, worksql.AssignedTo)
	st.Keep(inTime(st, a, openItem))
	return `SELECT w.page_id, w.project_id, pr.name, pr.work_key, w.number, COALESCE(w.epic_id, ''), pg.title, ` + worksql.StateKey + `,
	       COALESCE(asg.text_value, ''), COALESCE(` + started + `, ''), COALESCE(` + due + `, '')` + workFrom + itemHeld + itemWhere + st.And() + byStart, st.Args
}

// epicsSQL is the epics in the time and the ones with these ids. An archived item
// is counted as the epic's page counts it: only where it was closed, in an epic
// that has an end.
func epicsSQL(in *within, a *Ask, ids []string) (stmt string, values []any) {
	st := &worksql.Statement{Args: []any{pq.Array(in.work)}}
	in.ownOnly(st, worksql.OwnedBy)
	st.Keep("(" + inTime(st, a, openEpic) + " OR w.page_id = ANY(" + st.Arg(pq.Array(ids)) + "))")
	return `SELECT w.page_id, w.project_id, pr.name, pr.work_key, w.number, pg.title, w.perpetual, NOT ` + openEpic + `,
	       COALESCE(asg.text_value, ''), COALESCE(` + started + `, ''), COALESCE(` + due + `, ''), c.closed, c.n` + workFrom + epicHeld + `
	  LEFT JOIN LATERAL (
	       SELECT COUNT(*) AS n, COUNT(*) FILTER (WHERE i.archived_closed OR s.text_value = '` + worksql.Closed + `') AS closed
	         FROM project_work i
	         JOIN portal_knowledge_pages ip ON ip.id = i.page_id` + worksql.Value("s", "i.page_id", worksql.State) + `
	        WHERE i.epic_id = w.page_id AND i.kind = 'work_item'
	          AND ((i.archived_at IS NULL AND ip.deleted_at IS NULL) OR (i.archived_closed AND NOT w.perpetual))) c ON TRUE
	 WHERE w.kind = 'epic' AND w.project_id = ANY($1)` + st.And() + byStart, st.Args
}

// undatedSQL is how many open work items of each of the projects have no date.
func undatedSQL(projects []string) (stmt string, values []any) {
	return "SELECT w.project_id, COUNT(*)" + workFrom + itemHeld + itemWhere + " AND " + openItem + " AND " + started + " IS NULL AND " + due + " IS NULL GROUP BY 1 ORDER BY 1", []any{pq.Array(projects)}
}

// lastDaySQL is the last day after today of the open work.
func lastDaySQL(in *within, today string) (stmt string, values []any) {
	st := &worksql.Statement{Args: []any{pq.Array(in.work)}}
	after := st.Arg(today)
	last := func(kind, held, open, theirs string) string {
		one := &worksql.Statement{Args: st.Args}
		in.ownOnly(one, theirs)
		st.Args = one.Args
		return `SELECT GREATEST(` + started + ", " + due + `) AS day` + workFrom + held + `
		 WHERE w.kind = '` + kind + `' AND w.archived_at IS NULL AND w.project_id = ANY($1) AND ` + open + one.And()
	}
	return "SELECT COALESCE(MAX(day), '') FROM (" + last(KindItem, itemHeld, openItem, worksql.AssignedTo) + `
		UNION ALL ` + last(KindEpic, epicHeld, openEpic, worksql.OwnedBy) + ") x WHERE day > " + after, st.Args
}

// read runs a statement and gives each of its rows to one. With a project's
// thousand items Postgres takes longer to compile one than to run it.
func (s *Service) read(ctx context.Context, what, stmt string, values []any, one func(rows *sql.Rows) error) error {
	err := listquery.Interpreted(ctx, s.DB, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, stmt, values...)
		if err != nil {
			return fmt.Errorf("ask for it: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := one(rows); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("read its rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read %s: %w", what, err)
	}
	return nil
}

func (s *Service) items(ctx context.Context, in *within, a *Ask) ([]Line, error) {
	out, today := []Line{}, s.today()
	stmt, values := itemsSQL(in, a)
	err := s.read(ctx, "planned work items", stmt, values, func(rows *sql.Rows) error {
		l, key, number := Line{Kind: KindItem}, "", 0
		if err := rows.Scan(&l.ID, &l.Project, &l.ProjectName, &key, &number, &l.Epic, &l.Title, &l.State, &l.Assignee, &l.Start, &l.Due); err != nil {
			return fmt.Errorf("read a work item: %w", err)
		}
		l.named(key, number)
		l.Late = l.State != stateClosed && l.Due != "" && l.Due < today
		out = append(out, l)
		return nil
	})
	return out, err
}

func (s *Service) epics(ctx context.Context, in *within, a *Ask, over map[string]bool) ([]Line, error) {
	out, today := []Line{}, s.today()
	stmt, values := epicsSQL(in, a, slices.Sorted(maps.Keys(over)))
	err := s.read(ctx, "planned epics", stmt, values, func(rows *sql.Rows) error {
		l, key, number := Line{Kind: KindEpic, Counts: &Counts{}}, "", 0
		if err := rows.Scan(&l.ID, &l.Project, &l.ProjectName, &key, &number, &l.Title, &l.Ongoing, &l.Closed, &l.Assignee, &l.Start, &l.Due, &l.Counts.Closed, &l.Counts.Total); err != nil {
			return fmt.Errorf("read an epic: %w", err)
		}
		l.named(key, number)
		l.Late = !l.Closed && l.Due != "" && l.Due < today
		out = append(out, l)
		return nil
	})
	return out, err
}

// named gives a line its reference and where it opens.
func (l *Line) named(key string, number int) {
	l.Reference = workref.New(key, number)
	l.Path = "/portal/projects/" + url.PathEscape(l.Project) + "/work/" + url.PathEscape(l.Reference)
}

func (s *Service) undated(ctx context.Context, projects []string) (n int, in []string, err error) {
	stmt, values := undatedSQL(projects)
	err = s.read(ctx, "work without dates", stmt, values, func(rows *sql.Rows) error {
		var id string
		var some int
		if err := rows.Scan(&id, &some); err != nil {
			return fmt.Errorf("read a project's: %w", err)
		}
		n, in = n+some, append(in, id)
		return nil
	})
	return n, in, err
}

func (s *Service) lastDay(ctx context.Context, in *within, today string) (day string, err error) {
	stmt, values := lastDaySQL(in, today)
	err = s.one(ctx, "how far work is planned", stmt, values, &day)
	return day, err
}

func (s *Service) one(ctx context.Context, what, stmt string, values []any, into any) error {
	return s.read(ctx, what, stmt, values, func(rows *sql.Rows) error {
		if err := rows.Scan(into); err != nil {
			return fmt.Errorf("read its only value: %w", err)
		}
		return nil
	})
}
