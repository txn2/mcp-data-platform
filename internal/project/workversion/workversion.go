// Package workversion holds the version of an epic or a work item (#3259): a
// change raises it and records who made it and when, and a change made against
// an older one is refused with what the other person did.
package workversion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
)

// Actions a change records as the last one besides the history's: a new place
// in a column, an edit of the title or text, what a Blocked item waits for, and
// the project an epic became.
const (
	Ranked = "ranked"
	Edited = "edited"
	Waits  = "waits"
	LedTo  = "led_to"
)

// Change is the change a version records: who made it, what and to what.
type Change struct{ By, Action, To string }

// Last is the change a save records: its first event, else the first of the
// others it makes. ok is false when the save changes nothing.
func Last(by string, events []projectevent.Event, others ...string) (last Change, ok bool) {
	if len(events) > 0 {
		return Change{By: by, Action: events[0].Action, To: events[0].To}, true
	}
	for _, action := range others {
		if action != "" {
			return Change{By: by, Action: action}, true
		}
	}
	return Change{}, false
}

// When is action when a save makes it, "" otherwise.
func When(made bool, action string) string {
	if made {
		return action
	}
	return ""
}

// StaleError is a change made against a version that is no longer the current
// one, or to an item archived since.
type StaleError struct {
	Change
	At       time.Time
	Archived bool
}

func (e *StaleError) Error() string {
	who := e.By
	if who == "" {
		who = "someone"
	}
	return "The item has changed since you opened the board: " + who + " " + e.words() + "."
}

// Bump raises a page's version for a change, recording it as the last one. A
// base other than 0 that is no longer the version refuses the change with
// StaleError, and so does an item archived since it was read. A page that is
// not there is sql.ErrNoRows.
func Bump(ctx context.Context, tx *sql.Tx, page string, base int, c Change) error {
	var n int
	err := tx.QueryRowContext(ctx, `
		UPDATE project_work SET version = version + 1, changed_by = $3, changed_action = $4, changed_to = $5, changed_at = NOW()
		 WHERE page_id = $1 AND archived_at IS NULL AND ($2 = 0 OR version = $2)
		RETURNING version`, page, base, c.By, c.Action, c.To).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return stale(ctx, tx, page)
	}
	if err != nil {
		return fmt.Errorf("version work: %w", err)
	}
	return nil
}

// stale is the refusal of a change made against an older version. An item last
// changed before its time was kept has the time its page was saved.
func stale(ctx context.Context, tx *sql.Tx, page string) error {
	out := &StaleError{}
	if err := tx.QueryRowContext(ctx, `
		SELECT w.changed_by, w.changed_action, w.changed_to, COALESCE(w.changed_at, pg.updated_at), w.archived_at IS NOT NULL
		  FROM project_work w JOIN portal_knowledge_pages pg ON pg.id = w.page_id WHERE w.page_id = $1`, page).
		Scan(&out.By, &out.Action, &out.To, &out.At, &out.Archived); err != nil {
		return fmt.Errorf("read work version: %w", err)
	}
	return out
}

// edited is a change of an item's title or text.
const edited = "edited it"

// plainWords is what a change did, where that names no value.
var plainWords = map[string]string{
	projectevent.WorkMoved: "moved it to another epic", Ranked: "moved it in its column", Waits: "changed its blocker",
	projectevent.WorkRestored: "restored it from the archive", Edited: edited, projectevent.AttributeSet: "changed its attributes",
	projectevent.WorkRenamed: edited, projectevent.WorkDescribed: edited, projectevent.EpicRenamed: edited, projectevent.EpicDescribed: edited,
}

// words is what a change did, as the refusal of a stale one says it.
func (c Change) words() string {
	if done, ok := plainWords[c.Action]; ok {
		return done
	}
	switch c.Action {
	case projectevent.WorkState:
		return "moved it to " + State(c.To)
	case projectevent.EpicStatus:
		return "marked it " + State(c.To)
	case projectevent.WorkAssigned:
		return set("assigned it to ", "unassigned it", c.To)
	case projectevent.EpicOwner:
		return set("set the owner to ", "removed its owner", c.To)
	case projectevent.WorkStart, projectevent.EpicStart:
		return set("set its start date to ", "cleared its start date", c.To)
	case projectevent.WorkDue, projectevent.EpicDue:
		return set("set its due date to ", "cleared its due date", c.To)
	case projectevent.WorkDates, projectevent.EpicDates:
		return bothDates(c.To)
	}
	return "changed it"
}

// bothDates is a change of both dates to what a Dates value holds.
func bothDates(to string) string {
	start, due := projectevent.SplitDates(to)
	if start == "" && due == "" {
		return "cleared its dates"
	}
	return set("set its start date to ", "cleared its start date", start) + " and " + set("its due date to ", "cleared its due date", due)
}

func set(done, cleared, to string) string {
	if to == "" {
		return cleared
	}
	return done + to
}

// State is a state or an epic's status as the board names it. History written
// before v1.197 may name Doing.
func State(s string) string {
	switch s {
	case "":
		return "none"
	case "todo":
		return "To Do"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Text is the history of a save of an epic's or a work item's text as the
// page's version n: a change of its title, of its text, or both. subject is the
// change's project, person and item.
func Text(subject projectevent.Event, n int, title, text bool) []projectevent.Event {
	renamed, described := projectevent.WorkRenamed, projectevent.WorkDescribed
	if subject.SubjectKind == projectevent.SubjectEpic {
		renamed, described = projectevent.EpicRenamed, projectevent.EpicDescribed
	}
	subject.From, subject.To = strconv.Itoa(n-1), strconv.Itoa(n)
	out := []projectevent.Event{}
	for _, c := range []struct {
		changed bool
		action  string
	}{{title, renamed}, {text, described}} {
		if c.changed {
			subject.Action = c.action
			out = append(out, subject)
		}
	}
	return out
}

// MoveOpen moves the open work items of one epic to another and raises their
// versions, the epics and then the items locked first. It answers the items it
// moved.
func MoveOpen(ctx context.Context, tx *sql.Tx, from, to, by string) ([]string, error) {
	if err := worklock.Epics(ctx, tx, from, to); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM project_work WHERE epic_id = $1 AND archived_at IS NULL ORDER BY page_id FOR UPDATE`, from); err != nil {
		return nil, fmt.Errorf("lock work items: %w", err)
	}
	rows, err := tx.QueryContext(ctx, moveOpenSQL, from, to, by)
	if err != nil {
		return nil, fmt.Errorf("move open work: %w", err)
	}
	defer func() { _ = rows.Close() }() // read to the end below
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("move open work: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("move open work: %w", err)
	}
	return ids, nil
}

// Moved is the history of the work items MoveOpen moved. move is the change's
// project, person and the two epics.
func Moved(move projectevent.Event, ids []string) []projectevent.Event {
	out := make([]projectevent.Event, len(ids))
	for i, id := range ids {
		move.Action, move.SubjectKind, move.SubjectID = projectevent.WorkMoved, projectevent.SubjectWorkItem, id
		out[i] = move
	}
	return out
}

const moveOpenSQL = `
	UPDATE project_work w
	   SET epic_id = $2, version = version + 1, changed_by = $3, changed_action = 'work_moved', changed_to = $2, changed_at = NOW()
	 WHERE w.epic_id = $1 AND w.kind = 'work_item' AND w.archived_at IS NULL
	   AND EXISTS (SELECT 1 FROM portal_knowledge_pages pg WHERE pg.id = w.page_id AND pg.deleted_at IS NULL)
	   AND NOT EXISTS (SELECT 1 FROM item_attribute_values st WHERE st.item_kind = 'knowledge_page' AND st.item_id = w.page_id
	                      AND st.attribute_id = 'atr_work_state' AND st.position = 0 AND st.text_value = 'ato_work_closed')
	RETURNING w.page_id`
