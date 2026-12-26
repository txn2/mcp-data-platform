// Package workarchive puts a project's work items in its archive and takes
// them out (#3575). Archived is a mark on the item, not a state: it keeps its
// state, outcome, epic, reference, text and history, is out of the board and
// every list and count that does not ask for it, and is only read until a Lead
// restores it.
//
// Only a Lead of the project, or an administrator, archives or restores, and
// each is an entry of the project's history naming who did it. The items are
// decided under their row locks, so none is archived on a state it no longer
// has.
package workarchive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// MaxItems is how many work items one call names.
const MaxItems = 200

// What each change is called in a refusal.
const (
	archiving = "archiving"
	restoring = "restoring"
)

// Service archives and restores work items.
type Service struct {
	DB   *sql.DB
	Work *workitem.Service
	// Undo keeps what a person archived in the portal for a few minutes; nil
	// keeps nothing.
	Undo *Undo
}

// Archive archives the work items refs name, each Closed or in Backlog, and
// answers each one's result in its place: one refused leaves the others
// archived. in is the project the references are read in, "" for any.
func (s *Service) Archive(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, error) {
	list, _, err := s.ArchiveKept(ctx, actor, refs, in)
	return list, err
}

// ArchiveKept is Archive with the ticket that takes it back.
func (s *Service) ArchiveKept(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, *undo.Ticket, error) {
	var kept *undo.Ticket
	c := call{kept: &kept, what: archiving, may: archivable, late: changedMeanwhile, write: func(ctx context.Context, tx *sql.Tx, ids []string) ([]marked, error) {
		return archive(ctx, tx, ids, actor.Email, nil)
	}}
	list, err := s.each(ctx, actor, refs, in, c)
	return list, kept, err
}

// Restore returns the archived work items refs name to the end of the column
// each was in, and answers each one's result in its place.
func (s *Service) Restore(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, error) {
	c := call{what: restoring, may: restorable, late: notRestored, write: func(ctx context.Context, tx *sql.Tx, ids []string) ([]marked, error) {
		return restore(ctx, tx, ids, actor.Email)
	}}
	return s.each(ctx, actor, refs, in, c)
}

// call is one of the two changes.
type call struct {
	what string
	// may refuses an item as it was read, and late says why one it let
	// through was not changed once its row was locked.
	may, late func(*workitem.Item) error
	write     func(ctx context.Context, tx *sql.Tx, ids []string) ([]marked, error)
	// kept takes the ticket of a change that can be taken back; nil keeps none.
	kept **undo.Ticket
}

// marked is an item a statement changed, at the version it has since.
type marked struct {
	id, project string
	version     int
}

func (s *Service) each(ctx context.Context, actor project.Actor, refs []string, in string, c call) ([]workitem.Changed, error) {
	if len(refs) == 0 {
		return nil, refused("name the work items, as WEB-42")
	}
	if len(refs) > MaxItems {
		return nil, refused(fmt.Sprintf("name at most %d work items at once", MaxItems))
	}
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := w.Led(ctx, refs, in, c.what)
	ids := allowed(out, c.may)
	if len(ids) == 0 {
		return out, nil
	}
	done := map[string]bool{}
	err = s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		list, err := c.write(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			done[m.id] = true
		}
		if c.kept != nil {
			err = s.Undo.keep(ctx, tx, actor.Email, list, c.kept)
		}
		return events(c.what, actor.Email, list), err
	})
	if err != nil {
		return nil, err
	}
	return out, s.reread(ctx, w, c, out, done)
}

// allowed is the ids of the items may lets through; the others get its error.
func allowed(list []workitem.Changed, may func(*workitem.Item) error) []string {
	ids := []string{}
	for i := range list {
		if list[i].Err == nil {
			list[i].Err = may(list[i].Item)
		}
		if list[i].Err == nil {
			ids = append(ids, list[i].Item.ID)
		}
	}
	return ids
}

// reread answers each item changed as it now reads, and refuses the ones that
// were not.
func (*Service) reread(ctx context.Context, w *workitem.Writer, c call, out []workitem.Changed, done map[string]bool) error {
	ids := []string{}
	for _, x := range out {
		if x.Err == nil {
			ids = append(ids, x.Item.ID)
		}
	}
	now, err := w.ByID(ctx, ids)
	if err != nil {
		return err
	}
	for i := range out {
		if out[i].Err != nil {
			continue
		}
		was := out[i].Item
		it, ok := now[was.ID]
		switch {
		case !ok:
			out[i].Err = &workitem.NotFoundError{Ref: was.Reference}
		case !done[was.ID]:
			out[i].Err = c.late(it)
		default:
			out[i].Item = it
		}
	}
	return nil
}

// refused is a refusal in the words a person reads.
func refused(msg string) error { return &workitem.RefusedError{Msg: msg} }

// archivable refuses an item still in hand, or archived already.
func archivable(it *workitem.Item) error {
	if it.ArchivedAt != nil {
		return refused(it.Reference + " is already archived")
	}
	switch it.State {
	case workitem.StateClosed, workitem.StateBacklog:
		return nil
	case workitem.StateBlocked:
		return refused(it.Reference + " is Blocked, which is still work in hand: close it or move it to Backlog, then archive it")
	}
	return refused(it.Reference + " is in To Do, which is still work in hand: close it or move it to Backlog, then archive it")
}

func restorable(it *workitem.Item) error {
	if it.ArchivedAt == nil {
		return refused(it.Reference + " is not archived")
	}
	return nil
}

func changedMeanwhile(it *workitem.Item) error {
	if err := archivable(it); err != nil {
		return err
	}
	return refused(it.Reference + " was changed at the same moment; archive it again")
}

// notRestored is why an archived item stayed archived: an open item does not go
// into an epic that is closed or archived.
func notRestored(it *workitem.Item) error {
	if err := restorable(it); err != nil {
		return err
	}
	return refused(it.Reference + " is in Backlog and its epic, " + it.EpicRef + " " + it.EpicTitle + ", is closed or archived: reopen the epic first")
}

// events is the history of a change to list.
func events(what, by string, list []marked) []projectevent.Event {
	action := projectevent.WorkArchived
	if what == restoring {
		action = projectevent.WorkRestored
	}
	out := make([]projectevent.Event, len(list))
	for i, m := range list {
		out[i] = projectevent.Event{Project: m.project, Action: action, Actor: by, SubjectKind: projectevent.SubjectWorkItem, SubjectID: m.id}
	}
	return out
}

// change runs fn in one transaction, with the project events it returns.
func (s *Service) change(ctx context.Context, fn func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin archive change: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	list, err := fn(tx)
	if err != nil {
		return err
	}
	if err := projectevent.Write(ctx, tx, list...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit archive change: %w", err)
	}
	return nil
}

// Clearing is the closed work items of a project closed before a date.
type Clearing struct {
	// ClosedBefore is the date, YYYY-MM-DD: an item closed on it stays.
	ClosedBefore string `json:"closed_before" example:"2026-12-01"`
	// Count is how many there are, or how many were archived.
	Count    int  `json:"count" example:"128"`
	Archived bool `json:"archived"`
	// Undo takes the archiving back for a few minutes (#3318).
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// ClosedBefore counts the work items of a project closed before a date and not
// archived. Lead.
func (s *Service) ClosedBefore(ctx context.Context, actor project.Actor, projectID, date string) (*Clearing, error) {
	before, err := s.clearing(ctx, actor, projectID, date)
	if err != nil {
		return nil, err
	}
	out := &Clearing{ClosedBefore: before.Format(time.DateOnly)}
	if err := s.DB.QueryRowContext(ctx, countClosedSQL, projectID, before).Scan(&out.Count); err != nil {
		return nil, fmt.Errorf("count closed work: %w", err)
	}
	return out, nil
}

// ArchiveClosedBefore archives the work items ClosedBefore counts. shown is the
// number the Lead was shown: when it is no longer the number there are, none is
// archived and the refusal says how many there are now. Lead.
func (s *Service) ArchiveClosedBefore(ctx context.Context, actor project.Actor, projectID, date string, shown int) (*Clearing, error) {
	before, err := s.clearing(ctx, actor, projectID, date)
	if err != nil {
		return nil, err
	}
	out := &Clearing{ClosedBefore: before.Format(time.DateOnly), Archived: true}
	err = s.change(ctx, func(tx *sql.Tx) ([]projectevent.Event, error) {
		ids, err := lockClosed(ctx, tx, projectID, before)
		if err != nil {
			return nil, err
		}
		list, err := archive(ctx, tx, ids, actor.Email, &before)
		if err != nil {
			return nil, err
		}
		if len(list) != shown {
			return nil, &workitem.ConflictError{Msg: fmt.Sprintf(
				"The number of work items closed before %s is now %d, not %d. Nothing was archived.", out.ClosedBefore, len(list), shown)}
		}
		out.Count = len(list)
		err = s.Undo.keep(ctx, tx, actor.Email, list, &out.Undo)
		return events(archiving, actor.Email, list), err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// clearing checks who asks and the date, which is the start of a day in UTC.
func (s *Service) clearing(ctx context.Context, actor project.Actor, projectID, date string) (time.Time, error) {
	w, err := s.Work.Writing(ctx, actor)
	if err != nil {
		return time.Time{}, err
	}
	if err := w.LeadOf(projectID, archiving); err != nil {
		return time.Time{}, err
	}
	before, err := time.Parse(time.DateOnly, strings.TrimSpace(date))
	if err != nil {
		return time.Time{}, refused("a date is written as YYYY-MM-DD")
	}
	return before, nil
}

// stateJoin reads an item's state; w is its project_work row.
const stateJoin = ` LEFT JOIN item_attribute_values st ON st.item_kind = 'knowledge_page' AND st.item_id = w.page_id
	      AND st.attribute_id = 'atr_work_state' AND st.position = 0`

// closedBefore keeps the closed items of the project $1 closed before $2.
const closedBefore = `
	  FROM project_work w
	  JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` + stateJoin + `
	 WHERE w.project_id = $1 AND w.kind = 'work_item' AND w.archived_at IS NULL
	   AND st.text_value = 'ato_work_closed' AND st.set_at < $2`

const (
	countClosedSQL = `SELECT COUNT(*)` + closedBefore
	lockClosedSQL  = `SELECT w.page_id` + closedBefore + ` ORDER BY w.page_id FOR UPDATE OF w`

	// archiveSQL marks the items $1 archived by $2. The state is read again
	// here, under the locks: an item no longer Closed or in Backlog stays, and
	// when $3 is a time, so does one not closed before it.
	archiveSQL = `
	UPDATE project_work u
	   SET archived_at = NOW(), archived_by = $2, archived_closed = f.closed, version = u.version + 1,
	       changed_by = $2, changed_action = 'work_archived', changed_to = '', changed_at = NOW()
	  FROM (SELECT w.page_id, COALESCE(st.text_value, '') = 'ato_work_closed' AS closed
	          FROM project_work w` + stateJoin + `
	         WHERE w.page_id = ANY($1) AND w.kind = 'work_item'
	           AND COALESCE(st.text_value, 'ato_work_backlog') IN ('ato_work_closed', 'ato_work_backlog')
	           AND ($3::timestamptz IS NULL OR (st.text_value = 'ato_work_closed' AND st.set_at < $3))) f
	 WHERE u.page_id = f.page_id AND u.archived_at IS NULL
	RETURNING u.page_id, u.project_id, u.version`

	// lockEpicsOfSQL locks the epics of the items $1, so that one is not closed
	// while an open item goes back into it. An archived item stays in its epic.
	lockEpicsOfSQL = `
	SELECT page_id FROM project_work
	 WHERE page_id IN (SELECT epic_id FROM project_work WHERE page_id = ANY($1))
	 ORDER BY page_id FOR UPDATE`

	// restoreSQL returns the items $1 to the end of their columns, in the
	// order they had, for $2. One archived from Backlog stays when its epic no
	// longer takes work.
	restoreSQL = `
	WITH back AS (
	    SELECT w.page_id, w.project_id, ROW_NUMBER() OVER (PARTITION BY w.project_id ORDER BY w.rank, w.number) AS place
	      FROM project_work w
	      LEFT JOIN item_attribute_values es ON es.item_kind = 'knowledge_page' AND es.item_id = w.epic_id
	           AND es.attribute_id = 'atr_epic_status' AND es.position = 0
	     WHERE w.page_id = ANY($1) AND w.archived_at IS NOT NULL
	       AND (w.archived_closed OR COALESCE(es.text_value, '') NOT IN ('ato_epic_closed', 'ato_epic_archived'))
	), top AS (
	    SELECT project_id, MAX(rank) AS rank FROM project_work
	     WHERE project_id IN (SELECT project_id FROM back) GROUP BY project_id
	)
	UPDATE project_work u
	   SET archived_at = NULL, archived_by = '', archived_closed = FALSE, rank = top.rank + back.place, version = u.version + 1,
	       changed_by = $2, changed_action = 'work_restored', changed_to = '', changed_at = NOW()
	  FROM back JOIN top ON top.project_id = back.project_id
	 WHERE u.page_id = back.page_id
	RETURNING u.page_id, u.project_id, u.version`
)

func lockClosed(ctx context.Context, tx *sql.Tx, projectID string, before time.Time) ([]string, error) {
	rows, err := tx.QueryContext(ctx, lockClosedSQL, projectID, before)
	if err != nil {
		return nil, fmt.Errorf("lock closed work: %w", err)
	}
	defer func() { _ = rows.Close() }() // read to the end below
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("lock closed work: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lock closed work: %w", err)
	}
	return ids, nil
}

// archive marks ids archived, and before, when set, keeps the ones not closed
// before it.
func archive(ctx context.Context, tx *sql.Tx, ids []string, by string, before *time.Time) ([]marked, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := worklock.Items(ctx, tx, ids...); err != nil {
		return nil, err
	}
	return mark(ctx, tx, archiveSQL, pq.Array(ids), by, before)
}

func restore(ctx context.Context, tx *sql.Tx, ids []string, by string) ([]marked, error) {
	if err := lockArchived(ctx, tx, ids); err != nil {
		return nil, err
	}
	return mark(ctx, tx, restoreSQL, pq.Array(ids), by)
}

// lockArchived locks archived items that go back, after their epics.
func lockArchived(ctx context.Context, tx *sql.Tx, ids []string) error {
	if _, err := tx.ExecContext(ctx, lockEpicsOfSQL, pq.Array(ids)); err != nil {
		return fmt.Errorf("lock epics: %w", err)
	}
	return worklock.Items(ctx, tx, ids...)
}

// mark runs a statement that changes items and answers them, in the order of
// their ids.
func mark(ctx context.Context, tx *sql.Tx, q string, args ...any) (list []marked, err error) {
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("change the archive: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m marked
		if err := rows.Scan(&m.id, &m.project, &m.version); err != nil {
			return nil, fmt.Errorf("change the archive: %w", err)
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("change the archive: %w", err)
	}
	slices.SortFunc(list, func(a, b marked) int { return strings.Compare(a.id, b.id) })
	return list, nil
}
