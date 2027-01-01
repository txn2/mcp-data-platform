// Package notifyassigned tells a person that somebody else made them the assignee
// of work (#3756).
//
// The notice is queued in the transaction of the assignment, so there is none for
// an assignment that was not made, and none is lost. What one call assigns to a
// person, in however many transactions, is one notice: it waits a moment before the
// Inbox shows it, and each later item of the call joins it.
//
// A notice holds an item's title. MayTell asks again before it is emailed or alerts
// a computer whether its reader is still the assignee and opens the project, and
// the Inbox asks with every list and count whether they open it.
package notifyassigned

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// allWork is the page of all work a person opens.
const allWork = "/work"

// Teller tells people.
type Teller struct {
	DB *sql.DB
	// Projects lists the projects a person opens.
	Projects interface {
		List(ctx context.Context, actor project.Actor, f project.ListFilter) ([]project.Summary, error)
	}
	// As is who a person is to the projects, once for each set of roles they
	// hold.
	As func(ctx context.Context, email string) ([]project.Actor, error)
	// Notify prepares what people are told, nil on a deployment that sends no
	// notices.
	Notify *notification.Enqueuer
	// BaseURL is the portal's address, "" for a notice without a link.
	BaseURL string
}

// Queue queues, in the transaction of a change, what people are told of the
// assignments among its events.
type Queue func(ctx context.Context, tx *sql.Tx, events []projectevent.Event) error

// Ready reads how each of people is told that actor assigned work to them, and is
// asked before the change begins: a transaction that waited for a second connection
// could wait for one that waits for it. The person who assigns is told nothing, and
// neither is somebody whose agent or automation does.
func (t *Teller) Ready(ctx context.Context, actor string, people []string) (Queue, error) {
	q := queue{Teller: t, told: map[string]told{}, call: callOf(ctx)}
	for _, email := range people {
		p := notification.Payload{Kind: notification.KindAssigned, Actor: actor, Link: t.link(allWork)}
		n, tell, err := t.Notify.Prepare(ctx, email, notification.CategoryAssigned, p)
		if err != nil {
			return nil, fmt.Errorf("prepare a notice about assigned work: %w", err)
		}
		if tell {
			q.told[n.Recipient] = told{Notification: n, opens: n.Payload.Link == p.Link}
		}
	}
	return q.in, nil
}

func (t *Teller) link(path string) string { return notification.PortalLink(t.BaseURL, path) }

// call is what makes assignments one notice. The calls that a run of an automation
// makes one after the other are one too.
type call struct {
	id  string
	run bool
}

func callOf(ctx context.Context) call {
	if run := producedby.RunID(ctx); run != "" {
		return call{id: "run-" + run, run: true}
	}
	return call{id: producedby.CallID(ctx)}
}

// told is the notice to one person. opens is false for a person whose portal has no
// page for work, whose notice leads to their Inbox.
type told struct {
	notification.Notification
	opens bool
}

type queue struct {
	*Teller
	told map[string]told
	call call
}

func (q queue) in(ctx context.Context, tx *sql.Tx, events []projectevent.Event) error {
	items, err := q.given(ctx, tx, events)
	if err != nil || len(items) == 0 {
		return err
	}
	works, err := worksOf(ctx, tx, slices.Concat(slices.Collect(maps.Values(items))...))
	if err != nil {
		return err
	}
	// Two transactions of one call take the people in the same order.
	for _, email := range slices.Sorted(maps.Keys(items)) {
		if own := pick(works, items[email]); len(own) > 0 {
			if err := q.tell(ctx, tx, q.told[email], own); err != nil {
				return err
			}
		}
	}
	return nil
}

// given is the items that events assign to each person who is told of it.
func (q queue) given(ctx context.Context, tx *sql.Tx, events []projectevent.Event) (map[string][]string, error) {
	items := map[string][]string{}
	for i := range events {
		e := &events[i]
		to := notification.NormalizeAddress(e.To)
		if _, tell := q.told[to]; !tell || e.Action != projectevent.WorkAssigned {
			continue
		}
		back, err := takenBack(ctx, tx, e)
		if err != nil {
			return nil, err
		}
		if !back {
			items[to] = append(items[to], e.SubjectID)
		}
	}
	return items, nil
}

// tell queues the notice to one person about works, or adds them to the one that
// the call queued before.
func (q queue) tell(ctx context.Context, tx *sql.Tx, n told, works []work) error {
	if q.call.id == "" {
		n.Payload.Assigned = &notification.AssignedWork{}
		q.add(&n, works)
		return insert(ctx, tx, n.Notification)
	}
	at, err := lock(ctx, tx, n.Recipient, q.call)
	if err != nil {
		return err
	}
	before, found, err := waiting(ctx, tx, n.Notification, q.call)
	if err != nil {
		return err
	}
	if found {
		n.ID, n.Payload = before.ID, before.Payload
		q.add(&n, works)
		return join(ctx, tx, n.Notification)
	}
	n.VisibleAt = at.Add(together)
	if n.Status == notification.StatusPending && !n.Digest {
		n.ScheduledFor = n.VisibleAt
	}
	n.Payload.Assigned = &notification.AssignedWork{Call: q.call.id}
	q.add(&n, works)
	return insert(ctx, tx, n.Notification)
}

// add adds works to what a notice says, which names one item, or how many.
func (q queue) add(n *told, works []work) {
	p, a := &n.Payload, n.Payload.Assigned
	for _, w := range works {
		if slices.Contains(a.Items, w.id) {
			continue
		}
		a.Items = append(a.Items, w.id)
		p.ItemID, p.ItemTitle, a.Reference = w.id, w.title, w.reference
		p.About = &notification.About{Kind: projectevent.SubjectWorkItem, ID: w.id}
		if !slices.Contains(a.Projects, w.project) {
			a.Projects = append(a.Projects, w.project)
			a.Project = w.projectName
		}
	}
	path := allWork
	if len(a.Projects) == 1 {
		path = "/projects/" + url.PathEscape(a.Projects[0]) + allWork
	} else {
		a.Project = ""
	}
	item := ""
	if len(a.Items) == 1 {
		item = "/" + url.PathEscape(a.Reference)
	} else {
		p.ItemID, p.ItemTitle, p.About, a.Reference = "", "", nil, ""
	}
	if n.opens {
		p.Link = q.link(path + item)
	}
}

// MayTell reports whether the person a notice is addressed to is still told of it:
// they are the assignee of an item it is about, and open its project. A notice about
// anything else is not judged here. An error is no answer, neither yes nor no.
func (t *Teller) MayTell(ctx context.Context, n notification.Notification) (bool, error) {
	if n.Payload.Kind != notification.KindAssigned {
		return true, nil
	}
	if n.Payload.Assigned == nil {
		return false, nil
	}
	in, err := t.stillTheirs(ctx, n.Recipient, n.Payload.Assigned.Items)
	if err != nil || len(in) == 0 {
		return false, err
	}
	who, err := t.As(ctx, n.Recipient)
	if err != nil {
		return false, fmt.Errorf("read who one person is: %w", err)
	}
	for _, a := range who {
		opens, err := t.Projects.List(ctx, a, project.ListFilter{})
		if err != nil {
			return false, fmt.Errorf("read what one person opens: %w", err)
		}
		if slices.ContainsFunc(opens, func(p project.Summary) bool { return slices.Contains(in, p.ID) }) {
			return true, nil
		}
	}
	return false, nil
}
