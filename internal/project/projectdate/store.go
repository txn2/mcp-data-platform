package projectdate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kindPage is what a link is to that is no epic and no work item.
const kindPage = "page"

// stored is a date as its row has it.
type stored struct {
	ID, Project, Name, First, Last, Note string
	// Link is the page it is about.
	Link    string
	Version int
	// By changed it last, at At.
	By      string
	At      time.Time
	Deleted bool
}

// days is its day or days as an entry of the history has them.
func (d *stored) days() string { return projectevent.Days(d.First, d.Last) }

// ofSQL is the dates of the projects $1, each with what it is about where that
// is still a page of the date's own project. $2 and $3 are the first and the
// last day of a time, each "" for no end.
const ofSQL = `
	SELECT d.id, d.name, to_char(d.first_day, 'YYYY-MM-DD'), COALESCE(to_char(d.last_day, 'YYYY-MM-DD'), ''), d.note, d.project_id, pr.name, d.version,
	       COALESCE(pg.id, ''), COALESCE(pg.title, ''), COALESCE(w.kind, ''), pr.work_key, COALESCE(w.number, 0)
	  FROM project_dates d
	  JOIN projects pr ON pr.id = d.project_id
	  LEFT JOIN portal_knowledge_pages pg ON d.link_page <> '' AND pg.id = d.link_page AND pg.project_id = d.project_id AND pg.deleted_at IS NULL
	  LEFT JOIN project_work w ON w.page_id = pg.id
	 WHERE d.project_id = ANY($1) AND d.deleted_at IS NULL
	   AND ($2 = '' OR COALESCE(d.last_day, d.first_day) >= NULLIF($2, '')::date)
	   AND ($3 = '' OR d.first_day <= NULLIF($3, '')::date)`

const byDay = ` ORDER BY d.first_day, d.name, d.id`

// Of is the dates of the projects with these ids that are in the days from first
// to last, each "" for no end, by day. The caller has decided that the reader
// opens the projects.
func (s *Service) Of(ctx context.Context, projects []string, first, last string) ([]Date, error) {
	return s.read(ctx, ofSQL+byDay, pq.Array(projects), first, last)
}

func (s *Service) read(ctx context.Context, q string, args ...any) ([]Date, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("read dates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Date{}
	for rows.Next() {
		var d Date
		var l Link
		var key string
		var number int
		if err := rows.Scan(&d.ID, &d.Name, &d.First, &d.Last, &d.Note, &d.Project, &d.ProjectName, &d.Version, &l.ID, &l.Title, &l.Kind, &key, &number); err != nil {
			return nil, fmt.Errorf("read dates: %w", err)
		}
		d.Link = l.at(d.Project, key, number)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read dates: %w", err)
	}
	return out, nil
}

// at is l with where it opens in a project, nil for a link to nothing.
func (l *Link) at(projectID, key string, number int) *Link {
	if l.ID == "" {
		return nil
	}
	base := "/portal/projects/" + url.PathEscape(projectID)
	if l.Kind == "" {
		l.Kind, l.Path = kindPage, base+"/knowledge/"+url.PathEscape(l.ID)
		return l
	}
	l.Reference = workref.New(key, number)
	l.Path = base + "/work/" + url.PathEscape(l.Reference)
	return l
}

// one is a date of a project as its readers see it.
func (s *Service) one(ctx context.Context, projectID, id string) (*Date, error) {
	found, err := s.read(ctx, ofSQL+" AND d.id = $4", pq.Array([]string{projectID}), "", "", id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrDeleted
	}
	return &found[0], nil
}

// NextDay is the last day of any date of the projects, "" when all of them are
// before the day after.
func (s *Service) NextDay(ctx context.Context, projects []string, after string) (string, error) {
	var day string
	err := s.DB.QueryRowContext(ctx, `
		SELECT COALESCE(to_char(max(COALESCE(last_day, first_day)), 'YYYY-MM-DD'), '') FROM project_dates
		 WHERE project_id = ANY($1) AND deleted_at IS NULL AND COALESCE(last_day, first_day) > $2::date`, pq.Array(projects), after).Scan(&day)
	if err != nil {
		return "", fmt.Errorf("read the last date: %w", err)
	}
	return day, nil
}

// pageOf is the page of a project a link names, "" for no link.
func (s *Service) pageOf(ctx context.Context, projectID, link string) (string, error) {
	if link == "" {
		return "", nil
	}
	kind, id, named := strings.Cut(link, ":")
	if !named {
		kind, id = "", link
	}
	key, number, _ := workref.Split(id)
	var page string
	err := s.DB.QueryRowContext(ctx, `
		SELECT pg.id FROM portal_knowledge_pages pg
		  JOIN projects pr ON pr.id = pg.project_id
		  LEFT JOIN project_work w ON w.page_id = pg.id
		 WHERE pg.project_id = $1 AND pg.deleted_at IS NULL
		   AND (pg.id = $2 OR (w.number = $3 AND pr.work_key = $4)) AND $5 IN ('', COALESCE(w.kind, 'page'))
		 ORDER BY pg.id = $2 DESC LIMIT 1`, projectID, id, number, key, kind).Scan(&page)
	if errors.Is(err, sql.ErrNoRows) {
		return "", refused("this project has no epic, work item or page %s to link", workref.Quoted(id))
	}
	if err != nil {
		return "", fmt.Errorf("read what a date is about: %w", err)
	}
	return page, nil
}

// inTx runs do in a transaction.
func (s *Service) inTx(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin a change of dates: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit a change of dates: %w", err)
	}
	return nil
}

// held is a date of a project, locked until tx ends.
func held(ctx context.Context, tx *sql.Tx, projectID, id string) (*stored, error) {
	d := &stored{ID: id, Project: projectID}
	err := tx.QueryRowContext(ctx, `
		SELECT name, to_char(first_day, 'YYYY-MM-DD'), COALESCE(to_char(last_day, 'YYYY-MM-DD'), ''), note, link_page, version, updated_by, updated_at, deleted_at IS NOT NULL
		  FROM project_dates WHERE id = $1 AND project_id = $2 FOR UPDATE`, id, projectID).
		Scan(&d.Name, &d.First, &d.Last, &d.Note, &d.Link, &d.Version, &d.By, &d.At, &d.Deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotThere
	}
	if err != nil {
		return nil, fmt.Errorf("lock a date: %w", err)
	}
	return d, nil
}

// put writes d as by's next version of it.
func (d *stored) put(ctx context.Context, tx *sql.Tx, by string) error {
	d.Version++
	if _, err := tx.ExecContext(ctx, `
		UPDATE project_dates SET name = $2, first_day = $3::date, last_day = NULLIF($4, '')::date, note = $5, link_page = $6, version = $7,
		       updated_by = $8, updated_at = NOW(), deleted_at = CASE WHEN $9 THEN NOW() END WHERE id = $1`,
		d.ID, d.Name, d.First, d.Last, d.Note, d.Link, d.Version, by, d.Deleted); err != nil {
		return fmt.Errorf("write a date: %w", err)
	}
	return nil
}

// tell writes what happened to a date to its project's history.
func (d *stored) tell(ctx context.Context, tx *sql.Tx, action, by, was string) error {
	return projectevent.Write(ctx, tx, projectevent.Event{
		Project: d.Project, Action: action, Actor: by, SubjectKind: projectevent.SubjectDate, SubjectID: d.ID, From: was, To: d.days(),
	})
}

func (s *Service) insert(ctx context.Context, by string, d *stored) (t *undo.Ticket, err error) {
	d.Version = 1
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO project_dates (id, project_id, name, first_day, last_day, note, link_page, created_by, updated_by)
			SELECT $1, $2, $3, $4::date, NULLIF($5, '')::date, $6, $7, $8, $8
			 WHERE (SELECT COUNT(*) FROM project_dates WHERE project_id = $2 AND deleted_at IS NULL) < $9`,
			d.ID, d.Project, d.Name, d.First, d.Last, d.Note, d.Link, by, MaxDates)
		if err != nil {
			return fmt.Errorf("write a date: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, refused("a project has at most %d dates", MaxDates))
		}
		if err := d.tell(ctx, tx, projectevent.DateAdded, by, ""); err != nil {
			return err
		}
		t, err = s.keep(ctx, tx, d.step(kindAdded, by, d.Version))
		return err
	})
	return t, err
}

// write answers no ticket for a change that changes nothing, and back for a date
// that was put back. That and the change are one transaction, so a change that is
// refused leaves the date deleted.
func (s *Service) write(ctx context.Context, by, projectID, id string, in Input) (t *undo.Ticket, back bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		d, err := held(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if back, err = d.ready(ctx, tx, by, in); err != nil {
			return err
		}
		was := *d
		if err := d.take(in); err != nil {
			return err
		}
		if *d == was {
			return nil
		}
		if err := d.put(ctx, tx, by); err != nil {
			return err
		}
		if err := d.tell(ctx, tx, projectevent.DateChanged, by, was.days()); err != nil {
			return err
		}
		t, err = s.keep(ctx, tx, was.step(kindChanged, by, d.Version))
		return err
	})
	return t, back, err
}

// ready puts d back when by deleted it and in asks for that, and otherwise refuses
// a change of a date that was deleted or changed since.
func (d *stored) ready(ctx context.Context, tx *sql.Tx, by string, in Input) (back bool, err error) {
	if in.Restore && d.deletedBy(by) {
		return true, d.putBack(ctx, tx, by)
	}
	return false, d.current(in.BaseVersion)
}

// putBack takes the delete of d back.
func (d *stored) putBack(ctx context.Context, tx *sql.Tx, by string) error {
	d.Deleted = false
	if err := d.put(ctx, tx, by); err != nil {
		return err
	}
	return d.tell(ctx, tx, projectevent.DateRestored, by, d.days())
}

// current refuses a change of a date that was deleted, or changed since the
// version base.
func (d *stored) current(base int) error {
	if d.Deleted {
		return ErrDeleted
	}
	return d.stale(base)
}

func (s *Service) takeAway(ctx context.Context, by, projectID, id string) (t *undo.Ticket, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		d, err := held(ctx, tx, projectID, id)
		if err != nil {
			return err
		}
		if d.Deleted {
			return ErrDeleted
		}
		was := *d
		d.Deleted = true
		if err := d.put(ctx, tx, by); err != nil {
			return err
		}
		if err := d.tell(ctx, tx, projectevent.DateRemoved, by, was.days()); err != nil {
			return err
		}
		t, err = s.keep(ctx, tx, was.step(kindRemoved, by, d.Version))
		return err
	})
	return t, err
}
