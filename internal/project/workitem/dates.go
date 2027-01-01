package workitem

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/worklock"
	"github.com/txn2/mcp-data-platform/internal/project/workversion"
)

// dates is when an epic or a work item is planned (#3591): the day it starts and
// the day it is due, each "" for none. What is late is the due date alone.
type dates struct{ start, due string }

func (d dates) both() [2]string { return [2]string{d.start, d.due} }

// check reads the dates of a new epic or work item in their one form, and refuses
// a start after the due date.
func (d *dates) check() error {
	start, due := &d.start, &d.due
	if err := formedDays(&start, &due); err != nil {
		return err
	}
	d.start, d.due = *start, *due
	return d.inOrder(dates{})
}

// formedDays puts the start and due dates a change names in their one form.
func formedDays(start, due **string) error {
	if err := formed(start, "start"); err != nil {
		return err
	}
	return formed(due, "due")
}

// formed puts a date a change names in its one form, and leaves out one it does
// not name.
func formed(day **string, which string) error {
	if *day == nil {
		return nil
	}
	s, err := parseDate(**day, which)
	*day = &s
	return err
}

// inOrder refuses a change of the dates since was that leaves the start after the
// due date. One that changes neither is not refused, so work whose dates are the
// wrong way round is still closed, renamed and assigned.
func (d dates) inOrder(was dates) error {
	if d != was && d.start != "" && d.due != "" && d.start > d.due {
		return refused(fmt.Sprintf("The start date, %s, is after the due date, %s.", d.start, d.due))
	}
	return nil
}

// dateChange is a change of the dates of a page, by the attributes they are held
// in: the ones it names, nil for one it leaves out, and both before it and after.
type dateChange struct {
	page, startAttr, dueAttr string
	start, due               *string
	was, now                 *dates
}

// settle raises the page's version for the change made answers, and answers its
// history, or false when it changes nothing any more. The dates are first read
// under the page's lock: another change, or a server of a release that knows no
// start date, may have moved one since the page was read.
func (c *dateChange) settle(ctx context.Context, tx *sql.Tx, base int, made func() ([]projectevent.Event, workversion.Change, bool)) (events []projectevent.Event, changed bool, err error) {
	if c.start != nil || c.due != nil {
		if c.was.start, c.was.due, err = worklock.Dates(ctx, tx, c.page, c.startAttr, c.dueAttr); err != nil {
			return nil, false, err
		}
		*c.now = *c.was
		apply(&c.now.start, c.start)
		apply(&c.now.due, c.due)
	}
	events, last, changed := made()
	if !changed {
		return nil, false, nil
	}
	if err := bump(ctx, tx, c.page, base, last); err != nil {
		return nil, false, err
	}
	return events, true, c.now.inOrder(*c.was)
}

// parseDate is a date in its one form, "" for none. which names it in a refusal.
func parseDate(raw, which string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if t, err := time.Parse(dateForm, raw); err == nil {
		return t.Format(dateForm), nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().Format(dateForm), nil
	}
	return "", refused("a " + which + " date is written as YYYY-MM-DD")
}
