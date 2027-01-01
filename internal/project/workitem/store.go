package workitem

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
	"github.com/txn2/mcp-data-platform/internal/project/workpage"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// change runs fn in one transaction, with the project events it returns
// written in it.
func (s *Service) change(ctx context.Context, fn func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	return s.changeAssigning(ctx, "", nil, fn)
}

// changeAssigning is change for one in which by may make people the assignees of
// work: they are told of it in the same transaction, after everything else in it.
func (s *Service) changeAssigning(ctx context.Context, by string, people []string, fn func(tx *sql.Tx) ([]projectevent.Event, error)) error {
	told := func(context.Context, *sql.Tx, []projectevent.Event) error { return nil }
	if s.Assigned != nil && len(people) > 0 {
		var err error
		if told, err = s.Assigned(ctx, by, people); err != nil {
			return err
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin work change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := producedby.InTx(ctx, tx); err != nil {
		return err
	}
	events, err := fn(tx)
	if err != nil {
		return err
	}
	if err := projectevent.Write(ctx, tx, events...); err != nil {
		return err
	}
	if err := told(ctx, tx, events); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit work change: %w", err)
	}
	return nil
}

// retext saves a page's new title, text or both; one deleted meanwhile is not
// found.
func retext(ctx context.Context, tx *sql.Tx, w workpage.Edit, newTitle, newBody *string) (int, error) {
	n, err := workpage.Retext(ctx, tx, w, newTitle, newBody)
	if errors.Is(err, workpage.ErrNoPage) {
		return 0, &NotFoundError{Ref: w.Page}
	}
	return n, err
}

// bump raises a page's version for a change. One made against an older version
// is a ConflictError saying who changed it since and what they changed.
func bump(ctx context.Context, tx *sql.Tx, pageID string, base int, c workversion.Change) error {
	err := workversion.Bump(ctx, tx, pageID, base, c)
	if stale, ok := errors.AsType[*workversion.StaleError](err); ok {
		if stale.Archived {
			return archivedRefusal("The work item")
		}
		return &ConflictError{Msg: stale.Error(), By: stale.By, At: stale.At}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return &NotFoundError{Ref: pageID}
	}
	return err
}

// openUnder is how many of an epic's work items are open, read under its lock.
func openUnder(ctx context.Context, tx *sql.Tx, epicID string) (int, error) {
	if err := worklock.Epics(ctx, tx, epicID); err != nil {
		return 0, err
	}
	var open int
	if err := tx.QueryRowContext(ctx, worksql.EpicOpenSQL(), epicID).Scan(&open); err != nil {
		return 0, fmt.Errorf("read epic: %w", err)
	}
	return open, nil
}

// takesWork refuses a work item going into an epic closed or archived, as the
// epic stands under its lock.
func takesWork(ctx context.Context, tx *sql.Tx, epicID string) error {
	if err := worklock.Epics(ctx, tx, epicID); err != nil {
		return err
	}
	var id string
	if err := tx.QueryRowContext(ctx, worksql.EpicStatusSQL(), epicID).Scan(&id); err != nil {
		return fmt.Errorf("read epic: %w", err)
	}
	if status := optionKey(worksql.OptionEpic, id, EpicOpen); status == EpicClosed || status == EpicArchived {
		return refused("the epic is " + status + "; reopen it or name another epic")
	}
	return nil
}

// given is the checked value of a field a change names, nil for one it
// leaves out.
func given(named *string, checked string) *string {
	if named == nil {
		return nil
	}
	return &checked
}

// values is what a work item holds besides its text, by key.
type values struct {
	state, assignee, reason, blockedBy, outcome string
	dates
}

// first is the values a new item starts with.
func (v values) first(pageID string) []workpage.Value {
	out := []workpage.Value{}
	for _, x := range []workpage.Value{
		{Attr: worksql.State, Text: worksql.OptionWork + v.state},
		{Attr: worksql.Assignee, Text: v.assignee},
		{Attr: worksql.Start, Text: v.start},
		{Attr: worksql.Due, Text: v.due},
		{Attr: worksql.BlockedReason, Text: v.reason},
		{Attr: worksql.BlockedBy, Text: v.blockedBy},
		{Attr: worksql.Outcome, Text: outcomeID(v.outcome)},
	} {
		if x.Text != "" {
			x.Page = pageID
			out = append(out, x)
		}
	}
	return out
}

// write sets every value of v that differs from was.
func (v values) write(ctx context.Context, tx *sql.Tx, pw workpage.Edit, was values) error {
	for _, w := range []struct{ attr, now, then string }{
		{worksql.State, worksql.OptionWork + v.state, worksql.OptionWork + was.state},
		{worksql.Assignee, v.assignee, was.assignee},
		{worksql.Start, v.start, was.start},
		{worksql.Due, v.due, was.due},
		{worksql.BlockedReason, v.reason, was.reason},
		{worksql.BlockedBy, v.blockedBy, was.blockedBy},
		{worksql.Outcome, outcomeID(v.outcome), outcomeID(was.outcome)},
	} {
		if w.now == w.then && was.state != "" {
			continue
		}
		if err := workpage.SetValue(ctx, tx, pw, w.attr, w.now); err != nil {
			return err
		}
	}
	return nil
}

// outcomeID is the option id of an outcome, "" for none.
func outcomeID(key string) string {
	if key == "" {
		return ""
	}
	return worksql.OptionWork + key
}

// events is the history v's change from was makes: before and after values of
// the state, the assignee and the dates only.
func (v values) events(e projectevent.Event, was values) []projectevent.Event {
	out := []projectevent.Event{}
	for _, c := range []struct{ action, now, then string }{
		{projectevent.WorkState, v.state, was.state},
		{projectevent.WorkAssigned, v.assignee, was.assignee},
	} {
		if c.now != c.then {
			ev := e
			ev.Action, ev.From, ev.To = c.action, c.then, c.now
			out = append(out, ev)
		}
	}
	if ev, changed := projectevent.OfWork.Said(e, was.both(), v.both()); changed {
		out = append(out, ev)
	}
	return out
}

// epicValues is what an epic holds besides its text.
type epicValues struct {
	status, owner string
	dates
}

// write sets every value of v that differs from was, the zero one for a new epic.
func (v epicValues) write(ctx context.Context, tx *sql.Tx, pw workpage.Edit, was epicValues) error {
	for _, w := range []struct{ attr, now, then string }{
		{worksql.EpicStatus, worksql.OptionEpic + v.status, worksql.OptionEpic + was.status},
		{worksql.EpicOwner, v.owner, was.owner},
		{worksql.EpicStart, v.start, was.start},
		{worksql.EpicDue, v.due, was.due},
	} {
		if w.now == w.then {
			continue
		}
		if err := workpage.SetValue(ctx, tx, pw, w.attr, w.now); err != nil {
			return err
		}
	}
	return nil
}

func (v epicValues) events(e projectevent.Event, was epicValues) []projectevent.Event {
	out := []projectevent.Event{}
	for _, c := range []struct{ action, now, then string }{
		{projectevent.EpicStatus, v.status, was.status},
		{projectevent.EpicOwner, v.owner, was.owner},
	} {
		if c.now != c.then {
			ev := e
			ev.Action, ev.From, ev.To = c.action, c.then, c.now
			out = append(out, ev)
		}
	}
	if ev, changed := projectevent.OfEpic.Said(e, was.both(), v.both()); changed {
		out = append(out, ev)
	}
	return out
}
