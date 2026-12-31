// Package notifybudget tells people that what is recorded in a logbook reached a
// percentage of a budget or goal (#3738).
//
// The database notes what a change may touch in the transaction of the change
// (migration 000436), whatever wrote it: an entry, a budget, a move, a deletion.
// A pass works out what that touches, waits until its changes have ended, and
// looks at each budget once, on whichever replica comes first. The notices are
// queued in the transaction that says a budget was looked at, so a platform that
// stops in between tells nobody twice and leaves nobody out.
//
// A notice holds figures. It is made for one person, from what they read now:
// nobody is told of an item they do not open, of a budget or a field that is for
// the Leads of a project they do not lead, or of a percentage that they do not see
// reached, as someone who opens a part of a project does not. MayRead asks the same
// again when an email is sent, and the Inbox asks it with every list and count.
package notifybudget

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const every = 5 * time.Second

// everything is how a pass itself reads: whether a budget reached a percentage
// at all does not depend on who is told.
var everything = project.Actor{Admin: true}

// Teller tells people.
type Teller struct {
	DB   *sql.DB
	Logs *worklog.Service
	// Leads is the people and personas a project's team names as its Leads, and
	// People everyone who has signed in, to find those behind a persona.
	Leads  func(ctx context.Context, projectID string) ([]project.Member, error)
	People roster.Read
	// As is who a person is to the projects, once for each set of roles they
	// hold.
	As func(ctx context.Context, email string) ([]project.Actor, error)
	// Notify queues what people are told, nil on a deployment that sends no
	// notices: the automations are told there too.
	Notify *notification.Enqueuer
	// BaseURL is the portal's address, "" for a notice without a link.
	BaseURL string
	// Record keeps in the audit log that a percentage was told, never a figure.
	Record func(ctx context.Context, detail map[string]any)
}

// Start tells people until stop is called, which returns once a pass that runs
// has ended. A nil Teller tells nobody.
func (t *Teller) Start(ctx context.Context) (stop func()) {
	if t == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	var done sync.WaitGroup
	done.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameBudgetNotices, Every: every, Immediate: true, Body: t.Pass})
	})
	return func() {
		cancel()
		done.Wait()
	}
}

// due is a budget to look at: what it is on, and what wrote it on the list last.
type due struct {
	log, kind, id, written string
	// run is the run of an automation that made the changes, "" when anybody
	// else made one.
	run string
}

// budget is a budget that is there: its logbook, how much of it is used, and the
// highest of the percentages people are told at that it has reached.
type budget struct {
	due
	book    *logdef.Log
	st      *worklog.Standing
	percent int
}

// pass is what one pass reads once.
type pass struct {
	*Teller
	// call is what the automations are told is one thing: an entry that reaches a
	// percentage of a work item, its epic and its project starts one run.
	call   string
	people *roster.Roster
	as     map[string][]*worklog.Reader
}

// Pass looks at the budgets whose changes have ended. One that fails is looked at
// again by the next pass.
func (t *Teller) Pass(ctx context.Context) error {
	if _, err := t.DB.ExecContext(ctx, gatherSQL); err != nil {
		return fmt.Errorf("gather the budgets that changed: %w", err)
	}
	list, err := t.due(ctx)
	if err != nil || len(list) == 0 {
		return err
	}
	r, err := t.Logs.Read(ctx, everything)
	if err != nil {
		return fmt.Errorf("read the logbooks: %w", err)
	}
	p := &pass{Teller: t, call: "budget-" + rand.Text(), as: map[string][]*worklog.Reader{}}
	var failed []error
	for from := 0; from < len(list); {
		to := from
		for to < len(list) && list[to].log == list[from].log && list[to].kind == list[from].kind {
			to++
		}
		failed = append(failed, p.lookAt(ctx, r, list[from:to])...)
		from = to
	}
	if err := errors.Join(failed...); err != nil {
		return fmt.Errorf("look at the budgets: %w", err)
	}
	return nil
}

func (t *Teller) due(ctx context.Context) ([]due, error) {
	var out []due
	err := worklog.Reading{DB: t.DB, What: "the budgets to look at"}.Each(ctx, dueSQL, func(scan func(dest ...any) error) error {
		var d due
		err := scan(&d.log, &d.kind, &d.id, &d.written, &d.run)
		out = append(out, d)
		return err
	})
	return out, err
}

// lookAt looks at the budgets of one logbook on items of one kind, and answers
// what went wrong with each.
func (p *pass) lookAt(ctx context.Context, r *worklog.Reader, list []due) (failed []error) {
	standings := map[string]*worklog.Standing{}
	at := slices.IndexFunc(r.Logs, func(l logdef.Log) bool { return l.ID == list[0].log })
	if at >= 0 {
		ids := make([]string, 0, len(list))
		for _, d := range list {
			ids = append(ids, d.id)
		}
		var err error
		if standings, err = p.Logs.Standings(ctx, r, &r.Logs[at], list[0].kind, ids); err != nil {
			return []error{fmt.Errorf("read what the budgets have used: %w", err)}
		}
	}
	for _, d := range list {
		if st := standings[d.id]; st != nil {
			failed = append(failed, p.settle(ctx, &budget{due: d, book: &r.Logs[at], st: st}))
			continue
		}
		failed = append(failed, p.finish(ctx, d, func(tx *sql.Tx) error { return forget(ctx, tx, d) }))
	}
	return failed
}

// settle tells everyone who is to be told of a budget.
func (p *pass) settle(ctx context.Context, b *budget) error {
	b.percent = reached(b.book.Budget.Tell, b.st)
	if b.percent == 0 {
		return p.finish(ctx, b.due, func(tx *sql.Tx) error { return forget(ctx, tx, b.due) })
	}
	notices, err := p.notices(ctx, b)
	if err != nil {
		return err
	}
	told := 0
	err = p.finish(ctx, b.due, func(tx *sql.Tx) (err error) {
		if err := lower(ctx, tx, b); err != nil {
			return err
		}
		if err := p.tellAutomations(ctx, tx, b); err != nil {
			return err
		}
		told, err = queue(ctx, tx, b, notices)
		return err
	})
	if err == nil && told > 0 && p.Record != nil {
		p.Record(ctx, map[string]any{
			"log": b.book.Key, "budget": b.book.Budget.Attribute, "kind": b.kind, "id": b.id, "project": b.st.Place.Project, "percent": b.percent, "people": told,
		})
	}
	return err
}

// queue sends the notices to the people who were not told before, and counts
// them.
func queue(ctx context.Context, tx *sql.Tx, b *budget, notices []notification.Notification) (told int, err error) {
	for _, n := range notices {
		claimed, err := claim(ctx, tx, b, n.Recipient, n.Payload.Budget.Percent)
		if err != nil {
			return 0, err
		}
		if !claimed {
			continue
		}
		told++
		if err := notifyqueue.EnqueueIn(ctx, tx, n); err != nil {
			return 0, fmt.Errorf("queue a notice: %w", err)
		}
	}
	return told, nil
}

// reached is the highest of the percentages people are told at that st has
// reached, 0 for none.
func reached(tell []int, st *worklog.Standing) int {
	for _, percent := range slices.Backward(tell) {
		if st.Reached(percent) {
			return percent
		}
	}
	return 0
}

// notices are the ones to send about a budget, each as its reader sees it. The
// people who were told of as much already are left out.
func (p *pass) notices(ctx context.Context, b *budget) ([]notification.Notification, error) {
	if p.Notify == nil {
		return nil, nil
	}
	told, err := p.told(ctx, b)
	if err != nil {
		return nil, err
	}
	people, err := p.whose(ctx, b.st.Place)
	if err != nil {
		return nil, err
	}
	var out []notification.Notification
	for _, email := range people {
		if told[email] {
			continue
		}
		own, percent, err := p.asSeenBy(ctx, b.book, b.due, email)
		if err != nil {
			return nil, err
		}
		if own == nil {
			continue
		}
		n, tell, err := p.Notify.Prepare(ctx, email, notification.CategoryBudget, p.payload(b.book, own, percent))
		if err != nil {
			return nil, fmt.Errorf("write a notice about a budget: %w", err)
		}
		if tell {
			out = append(out, n)
		}
	}
	return out, nil
}

// asSeenBy is a budget as a person reads it, with the percentage they see
// reached: nil for someone who does not open the item, may not read the figures,
// or sees none reached.
func (p *pass) asSeenBy(ctx context.Context, l *logdef.Log, d due, email string) (best *worklog.Standing, percent int, err error) {
	readers, ok := p.as[email]
	if !ok {
		if readers, err = p.readers(ctx, email); err != nil {
			return nil, 0, err
		}
		p.as[email] = readers
	}
	for _, r := range readers {
		of, err := p.Logs.Standings(ctx, r, l, d.kind, []string{d.id})
		if err != nil {
			return nil, 0, fmt.Errorf("read a budget as one person: %w", err)
		}
		if st := of[d.id]; st != nil {
			if n := reached(l.Budget.Tell, st); n > percent {
				best, percent = st, n
			}
		}
	}
	return best, percent, nil
}

func (t *Teller) readers(ctx context.Context, email string) ([]*worklog.Reader, error) {
	who, err := t.As(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("read who one person is: %w", err)
	}
	out := make([]*worklog.Reader, 0, len(who))
	for _, a := range who {
		r, err := t.Logs.Read(ctx, a)
		if err != nil {
			return nil, fmt.Errorf("read what one person opens: %w", err)
		}
		out = append(out, r)
	}
	return out, nil
}

// ofPage are the attributes that say whose a work item and an epic are.
var ofPage = map[string]string{attribute.KindWorkItem: worksql.Assignee, attribute.KindEpic: worksql.EpicOwner}

const ownerSQL = `SELECT text_value FROM item_attribute_values
	WHERE item_kind = 'knowledge_page' AND item_id = $1 AND attribute_id = $2 AND position = 0 AND text_value <> ''`

// whose is everyone a budget is told to: the Leads of its project, and the person
// a work item or an epic is of. Each is once in it, by their address.
func (p *pass) whose(ctx context.Context, at *worklog.Place) ([]string, error) {
	lines, err := p.Leads(ctx, at.Project)
	if err != nil {
		return nil, fmt.Errorf("read the Leads of a project: %w", err)
	}
	if attr := ofPage[at.Kind]; attr != "" {
		var email string
		err := p.DB.QueryRowContext(ctx, ownerSQL, at.ID, attr).Scan(&email)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("read whose an item is: %w", err)
		}
		if email != "" {
			lines = append(lines, project.Member{Email: email})
		}
	}
	if p.people == nil {
		people, err := p.People(ctx)
		if err != nil {
			return nil, fmt.Errorf("read the people of a deployment: %w", err)
		}
		p.people = roster.Of(people)
	}
	out := []string{}
	for _, who := range p.people.On(lines) {
		out = append(out, strings.ToLower(who.Email))
	}
	return out, nil
}

// payload is what a notice says to the one person st is of.
func (t *Teller) payload(l *logdef.Log, st *worklog.Standing, percent int) notification.Payload {
	at, b := st.Place, st.Budget
	mark := &notification.BudgetMark{
		Percent: percent, Goal: l.Budget.Goal(), Of: inSentence(b.Used.Label), Used: b.Used.Text, Budget: b.Budget.Text,
		LogID: l.ID, FieldID: l.Field(l.Budget.Field).ID, AttributeID: l.Budget.Of.ID,
	}
	if b.Left != nil && b.Left.Value != 0 {
		mark.Left = b.Left.Text
	}
	if at.Kind == attribute.KindWorkItem {
		mark.Reference = at.Reference
	}
	return notification.Payload{
		Kind: notification.KindBudget, ItemID: at.ID, ItemTitle: at.Title, About: &notification.About{Kind: at.Kind, ID: at.ID},
		Budget: mark, Link: notification.PortalLink(t.BaseURL, at.Path()),
	}
}

// inSentence is a label inside a sentence: Hours is hours, and GPU hours stays.
func inSentence(label string) string {
	runes := []rune(label)
	if len(runes) > 1 && unicode.IsUpper(runes[1]) {
		return label
	}
	if len(runes) > 0 {
		runes[0] = unicode.ToLower(runes[0])
	}
	return string(runes)
}

// MayRead reports whether the person a budget's notice is addressed to still
// reads it: they open the item, and read both what is recorded and what it is
// compared with. A notice about anything else is not judged here. An error is no
// answer, neither yes nor no.
func (t *Teller) MayRead(ctx context.Context, n notification.Notification) (bool, error) {
	p := n.Payload
	if p.Kind != notification.KindBudget {
		return true, nil
	}
	if p.Budget == nil || p.About == nil {
		return false, nil
	}
	readers, err := t.readers(ctx, n.Recipient)
	if err != nil {
		return false, err
	}
	for _, r := range readers {
		if reads, err := t.reads(ctx, r, p); err != nil || reads {
			return reads, err
		}
	}
	return false, nil
}

// reads reports whether r reads the budget a notice is about.
func (t *Teller) reads(ctx context.Context, r *worklog.Reader, p notification.Payload) (bool, error) {
	at := slices.IndexFunc(r.Logs, func(l logdef.Log) bool { return l.ID == p.Budget.LogID })
	if at < 0 || !compares(&r.Logs[at], p.Budget) {
		return false, nil
	}
	of, err := t.Logs.Standings(ctx, r, &r.Logs[at], p.About.Kind, []string{p.About.ID})
	if err != nil {
		return false, fmt.Errorf("read the budget a notice is about: %w", err)
	}
	return of[p.About.ID] != nil, nil
}

// compares reports whether a logbook still compares what a notice is about.
func compares(l *logdef.Log, m *notification.BudgetMark) bool {
	if l.Budget == nil || l.Budget.Of.ID != m.AttributeID {
		return false
	}
	f := l.Field(l.Budget.Field)
	return f != nil && f.ID == m.FieldID
}
