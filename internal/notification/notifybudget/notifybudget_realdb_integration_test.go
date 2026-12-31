//go:build integration

package notifybudget_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/notification/notifybudget"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

var ctx = context.Background()

// pat holds the persona Managers.
const pat = "pat@example.com"

// world is a deployment whose hours are compared with an estimate, and what
// tells its people.
type world struct {
	*logtest.World
	t      *testing.T
	teller *notifybudget.Teller
	audit  []map[string]any
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{World: logtest.New(t), t: t}
	w.Projects.Persona = func(string) (known, external bool) { return true, false }
	w.Group("Planning", attribute.Attribute{Label: "Estimate", Type: attribute.TypeDuration})
	w.connect(w.Time(), &logdef.Budget{Field: "hours", Attribute: "planning.estimate"})
	w.teller = w.another()
	return w
}

// another is the same on another replica.
func (w *world) another() *notifybudget.Teller {
	enqueuer := notification.NewEnqueuer(notifyprefs.NewPostgresStore(w.DB), notifyqueue.NewPostgresStore(w.DB), notification.DailyAt{})
	w.t.Cleanup(enqueuer.Close)
	return &notifybudget.Teller{
		DB: w.Logs.DB, Logs: w.Logs, Leads: w.Projects.LeadLines, Notify: enqueuer, BaseURL: "https://platform.example.com",
		People: func(context.Context) ([]roster.Person, error) {
			return []roster.Person{{Email: pat, Personas: []string{"managers"}}, {Email: logtest.Dana.Email}, {Email: "gone@example.com", Out: true}}, nil
		},
		As: func(_ context.Context, email string) ([]project.Actor, error) {
			a := project.Actor{Email: email}
			if email == pat {
				a.Personas = []string{"managers"}
			}
			return []project.Actor{a}, nil
		},
		Record: func(_ context.Context, detail map[string]any) { w.audit = append(w.audit, detail) },
	}
}

func (w *world) connect(l *logdef.Log, b *logdef.Budget) *logdef.Log {
	w.t.Helper()
	fields := make([]logdef.Field, 0, len(l.Fields))
	for _, f := range l.Fields {
		fields = append(fields, logdef.Field{Attribute: f})
	}
	out, err := w.Defs.Save(ctx, attribute.Who(logtest.Admin), l.Key, logdef.Input{Label: l.Label, On: l.On, EveryProject: true, Fields: fields, Budget: b}, false)
	require.NoError(w.t, err)
	return out
}

func (w *world) hours(id, n string) worklog.Entry {
	w.t.Helper()
	return w.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: id, Values: logtest.Values(`{"hours":"` + n + `"}`)})
}

func (w *world) exec(q string, args ...any) {
	w.t.Helper()
	_, err := w.DB.ExecContext(ctx, q, args...)
	require.NoError(w.t, err)
}

// later is a minute after every change there was.
func (w *world) later() {
	w.t.Helper()
	w.exec(`UPDATE project_budget_changes SET changed_at = changed_at - INTERVAL '1 minute'`)
	w.exec(`UPDATE project_budget_due SET last_at = last_at - INTERVAL '1 minute', first_at = first_at - INTERVAL '1 minute'`)
}

// told is what each person got since it was asked last, after a pass a minute
// later: who, what the Inbox says, and what it quotes.
func (w *world) told() []string {
	w.t.Helper()
	w.later()
	require.NoError(w.t, w.teller.Pass(ctx))
	return w.got()
}

func (w *world) got() []string {
	w.t.Helper()
	out := []string{}
	for _, n := range w.taken() {
		assert.Equal(w.t, notification.CategoryBudget, n.Category)
		out = append(out, strings.TrimSuffix(n.Recipient, "@example.com")+": "+notifyrender.Subject(n)+" | "+notifyrender.Excerpt(n))
	}
	slices.Sort(out)
	return out
}

func (w *world) taken() []notification.Notification {
	w.t.Helper()
	var out []notification.Notification
	err := worklog.Reading{DB: w.DB, What: "what was queued"}.Each(ctx, `DELETE FROM notifications RETURNING recipient, category, payload`, func(scan func(...any) error) error {
		var n notification.Notification
		var raw []byte
		if err := scan(&n.Recipient, &n.Category, &raw); err != nil {
			return err
		}
		out = append(out, n)
		return json.Unmarshal(raw, &out[len(out)-1].Payload)
	})
	require.NoError(w.t, err)
	return out
}

func (w *world) mayRead(n notification.Notification) bool {
	w.t.Helper()
	may, err := w.teller.MayRead(ctx, n)
	require.NoError(w.t, err)
	return may
}

func (w *world) assign(ref, email string) {
	w.t.Helper()
	_, err := w.Work.UpdateItem(ctx, logtest.Admin, ref, "", workitem.ItemChange{Assignee: &email})
	require.NoError(w.t, err)
}

func (w *world) member(in, who, role string) {
	w.t.Helper()
	m := project.MemberInput{Email: who, Role: role}
	if !strings.Contains(who, "@") {
		m = project.MemberInput{Persona: who, Role: role}
	}
	_, err := w.Projects.SetMember(ctx, logtest.Admin, in, m, nil)
	require.NoError(w.t, err)
}

// TestEachLeadAndTheAssigneeAreToldOnceRealDB (#3738): the Leads the team names,
// those of a persona too, and the person the work item is of.
func TestEachLeadAndTheAssigneeAreToldOnceRealDB(t *testing.T) {
	w := newWorld(t)
	w.member(logtest.Website, "managers", project.RoleLead)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.hours(item.ID, "7h 59m")
	assert.Empty(t, w.told())

	w.hours(item.ID, "1m")
	says := item.Reference + " has used 80% of its hours budget | 8h of 10h, 2h left. Build the page"
	assert.Equal(t, []string{"dana: " + says, "mia: " + says, "pat: " + says}, w.told())
	require.Len(t, w.audit, 1)
	assert.Equal(t, map[string]any{
		"log": "time", "budget": "planning.estimate", "kind": "work_item", "id": item.ID, "project": logtest.Website, "percent": 80, "people": 3,
	}, w.audit[0], "never a figure")

	w.hours(item.ID, "1h")
	assert.Empty(t, w.told(), "they know")
	w.hours(item.ID, "1h 30m")
	says = item.Reference + " has used 100% of its hours budget | 10h 30m of 10h. Build the page"
	assert.Equal(t, []string{"dana: " + says, "mia: " + says, "pat: " + says}, w.told())
	w.hours(item.ID, "9h")
	assert.Empty(t, w.told())

	// The one it is given to is told how it stands, with the next change.
	w.assign(item.Reference, logtest.Noor.Email)
	assert.Empty(t, w.told())
	w.hours(item.ID, "30m")
	assert.Equal(t, []string{"noor: " + item.Reference + " has used 100% of its hours budget | 20h of 10h. Build the page"}, w.told())

	// A Lead whose item it is gets one notice.
	own := w.Item(logtest.Website, "", "Write the text")
	w.assign(own.Reference, logtest.Dana.Email)
	w.Set("work_item", own.ID, `{"planning":{"estimate":"1h"}}`)
	w.hours(own.ID, "1h")
	says = own.Reference + " has used 100% of its hours budget | 1h of 1h. Write the text"
	assert.Equal(t, []string{"dana: " + says, "pat: " + says}, w.told(), "passing both percentages is one notice")

	w.hours(own.ID, "1h")
	w.later()
	require.NoError(t, w.teller.Pass(ctx))
	w.member(logtest.Website, "gone@example.com", project.RoleLead)
	w.hours(own.ID, "1h")
	assert.Empty(t, w.told(), "an administrator gave them no access")
}

// TestTwoReplicasTellOnceRealDB (#3738): two entries at the same moment, and two
// replicas that look at the same budget at the same moment.
func TestTwoReplicasTellOnceRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	other := w.another()
	for i, percent := range []string{"80%", "100%"} {
		hours := []string{"4h", "1h"}[i]
		errs := make(chan error, 2)
		for range 2 {
			go func() {
				_, err := w.Logs.Add(ctx, logtest.Dana, []worklog.NewEntry{{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"` + hours + `"}`)}}, true)
				errs <- err
			}()
		}
		require.NoError(t, <-errs)
		require.NoError(t, <-errs)
		// A change that is still going on puts it on the list, and the replicas
		// find it there together.
		require.NoError(t, w.teller.Pass(ctx))
		w.later()
		for _, err := range testdb.AtOnce(t, w.DB, `SELECT 1 FROM project_budget_due FOR UPDATE`,
			func() error { return w.teller.Pass(ctx) }, func() error { return other.Pass(ctx) }) {
			require.NoError(t, err)
		}
		got := w.got()
		require.Len(t, got, 2, "Dana and Mia, once each")
		for _, says := range got {
			assert.Contains(t, says, "used "+percent)
		}
	}
	assert.Len(t, w.audit, 2)
}

// TestALateChangeIsLookedAtRealDB (#3738): an entry whose transaction began before
// the last change of a budget and ended after the budget was read. The other
// replica gathers it, with its earlier time, before the first one is done.
func TestALateChangeIsLookedAtRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.hours(item.ID, "8h")
	require.NoError(t, w.teller.Pass(ctx))
	gathers := w.another()
	gathers.Logs = &worklog.Service{DB: w.DB, Logs: w.Defs, Projects: stopped{}}
	enqueuer := notification.NewEnqueuer(&lastRead{PrefsStore: notifyprefs.NewPostgresStore(w.DB), then: func() {
		w.hours(item.ID, "2h")
		w.exec(`UPDATE project_budget_changes SET changed_at = changed_at - INTERVAL '1 hour'`)
		require.ErrorIs(t, gathers.Pass(ctx), testdb.ErrStopped)
	}}, notifyqueue.NewPostgresStore(w.DB), notification.DailyAt{})
	t.Cleanup(enqueuer.Close)
	w.teller.Notify = enqueuer
	assert.Empty(t, w.told(), "it was read without the late entry")
	assert.Equal(t, []string{"dana: " + item.Reference + " has used 100% of its hours budget | 10h of 10h. Build the page"}, w.told())
}

// lastRead is how people want to be told, the last a pass reads before it is done
// with a budget. then happens the first time.
type lastRead struct {
	notification.PrefsStore
	then func()
	once sync.Once
}

func (l *lastRead) Get(ctx context.Context, email string) (notification.Prefs, error) {
	l.once.Do(l.then)
	return l.PrefsStore.Get(ctx, email)
}

// stopped is the projects of a replica that stopped.
type stopped struct{}

func (stopped) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return nil, testdb.ErrStopped
}

// TestAChangeThatIsBeingGatheredRealDB (#3738): the replica that is done with a
// budget waits for the one that gathers a change of it, and leaves it on the list.
func TestAChangeThatIsBeingGatheredRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.hours(item.ID, "8h")
	require.NoError(t, w.teller.Pass(ctx))
	w.later()
	require.NoError(t, testdb.Meanwhile(t, w.DB, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE project_budget_due SET first_at = first_at`)
		return err
	}, func() error { return w.teller.Pass(ctx) }))
	assert.Empty(t, w.got())
	assert.Len(t, w.told(), 1)
}

// TestLessOrAnotherBudgetTellsAgainRealDB (#3738): what was told is taken back when
// the budget changed or less is recorded.
func TestLessOrAnotherBudgetTellsAgainRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	w.hours(item.ID, "7h")
	more := w.hours(item.ID, "1h")
	says := func(percent, figures string) []string {
		return []string{"dana: " + item.Reference + " has used " + percent + " of its hours budget | " + figures + ". Build the page"}
	}
	assert.Equal(t, says("80%", "8h of 10h, 2h left"), w.told())

	w.Set("work_item", item.ID, `{"planning":{"estimate":"20h"}}`)
	assert.Empty(t, w.told())
	w.hours(item.ID, "8h")
	assert.Equal(t, says("80%", "16h of 20h, 4h left"), w.told(), "of the higher budget")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"16h"}}`)
	assert.Equal(t, says("100%", "16h of 16h"), w.told(), "a lower one is reached at once")

	// Below 100 again, it is told again; at 80 it was told already.
	w.Caller = logtest.Dana
	gone, err := w.Logs.Remove(ctx, logtest.Dana, more.ID)
	require.NoError(t, err)
	assert.Empty(t, w.told())
	require.NoError(t, undotest.Take(w.Steps, gone.Undo.ID, w.Caller.Email))
	assert.Equal(t, says("100%", "16h of 16h"), w.told(), "a restored entry counts again")

	w.Set("work_item", item.ID, `{"planning":{"estimate":null}}`)
	assert.Empty(t, w.told())
	w.Set("work_item", item.ID, `{"planning":{"estimate":"16h"}}`)
	assert.Equal(t, says("100%", "16h of 16h"), w.told())
}

// TestEachBudgetAboveTellsItsOwnPeopleRealDB (#3738): a work item, its epic, its
// project and the project above, each with a budget and people of its own, and an
// item that goes to another epic.
func TestEachBudgetAboveTellsItsOwnPeopleRealDB(t *testing.T) {
	w := newWorld(t)
	one, two := w.Epic(logtest.Shop, "Launch"), w.Epic(logtest.Shop, "Later")
	for epic, who := range map[string]string{one.Reference: logtest.Mia.Email, two.Reference: logtest.Noor.Email} {
		_, err := w.Work.UpdateEpic(ctx, logtest.Admin, epic, "", workitem.EpicChange{Owner: &who})
		require.NoError(t, err)
	}
	item := w.Item(logtest.Shop, one.Reference, "Stock the shop")
	w.assign(item.Reference, logtest.Vic.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"4h"}}`)
	w.Set("epic", one.ID, `{"planning":{"estimate":"5h"}}`)
	w.Set("epic", two.ID, `{"planning":{"estimate":"4h"}}`)
	w.Set("project", logtest.Shop, `{"planning":{"estimate":"5h"}}`)
	w.Set("project", logtest.Website, `{"planning":{"estimate":"8h"}}`)
	w.hours(item.ID, "4h")
	w.member(logtest.Shop, logtest.Olu.Email, project.RoleLead)
	w.member(logtest.Shop, logtest.Dana.Email, project.RoleViewer)
	itemSays := item.Reference + " has used 100% of its hours budget | 4h of 4h. Stock the shop"
	assert.Equal(t, []string{
		"mia: The epic Launch has used 80% of its hours budget | 4h of 5h, 1h left",
		"olu: " + itemSays,
		"olu: Shop has used 80% of its hours budget | 4h of 5h, 1h left",
		"olu: The epic Launch has used 80% of its hours budget | 4h of 5h, 1h left",
		"vic: " + itemSays,
	}, w.told(), "Website is at 50%, and its Lead is not told of Shop")

	w.hours(logtest.Website, "2h 24m")
	assert.Equal(t, []string{"dana: Website has used 80% of its hours budget | 6h 24m of 8h, 1h 36m left"}, w.told())

	_, err := w.Work.UpdateItem(ctx, logtest.Admin, item.Reference, "", workitem.ItemChange{Epic: &two.Reference})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"noor: The epic Later has used 100% of its hours budget | 4h of 4h",
		"olu: The epic Later has used 100% of its hours budget | 4h of 4h",
	}, w.told(), "the item brought its hours")
	_, err = w.Work.UpdateItem(ctx, logtest.Admin, item.Reference, "", workitem.ItemChange{Epic: &one.Reference})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"mia: The epic Launch has used 80% of its hours budget | 4h of 5h, 1h left",
		"olu: The epic Launch has used 80% of its hours budget | 4h of 5h, 1h left",
	}, w.told(), "and takes them back")

	// Shop under another project takes its hours out of Website.
	_, err = w.Projects.Update(ctx, logtest.Admin, logtest.Shop, project.Patch{Parent: new(string)})
	require.NoError(t, err)
	assert.Empty(t, w.told())
	back := logtest.Website
	_, err = w.Projects.Update(ctx, logtest.Admin, logtest.Shop, project.Patch{Parent: &back})
	require.NoError(t, err)
	assert.Equal(t, []string{"dana: Website has used 80% of its hours budget | 6h 24m of 8h, 1h 36m left"}, w.told())
}

// TestNobodyIsToldWhatTheyMayNotReadRealDB (#3738): not of an item they do not
// open, not of figures that are for Leads, and not of a percentage that only the
// part of a project they do not open reaches.
func TestNobodyIsToldWhatTheyMayNotReadRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"1h"}}`)
	require.NoError(t, w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Mia.Email, ""))
	w.hours(item.ID, "1h")
	assert.Len(t, w.told(), 1, "Mia is not on the team any more")

	// Dana does not open Shop, which holds most of it: she reads 1h of 5h.
	w.Set("project", logtest.Website, `{"planning":{"estimate":"5h"}}`)
	w.Hidden[logtest.Dana.Email] = []string{logtest.Shop}
	w.Add(logtest.Admin, worklog.NewEntry{Log: "time", ID: logtest.Shop, Values: logtest.Values(`{"hours":"3h"}`)})
	assert.Empty(t, w.told())
	w.hours(logtest.Website, "3h")
	assert.Equal(t, []string{"dana: Website has used 80% of its hours budget | 4h of 5h, 1h left"}, w.told(), "her own figures, once she sees it reached")

	// What is paid is for Leads only, and so is its budget.
	w.Group("Money", attribute.Attribute{Label: "Budget", Type: attribute.TypeMoney, Visibility: attribute.Managers}, attribute.Attribute{Label: "Allowance", Type: attribute.TypeMoney})
	logs, err := w.Defs.All(ctx)
	require.NoError(t, err)
	w.assign(item.Reference, logtest.Noor.Email)
	w.Set("work_item", item.ID, `{"money":{"budget":"100 USD","allowance":"90 USD"}}`)
	for of, figures := range map[string]string{"money.budget": "95.00 USD of 100.00 USD, 5.00 USD left", "money.allowance": "95.00 USD of 90.00 USD"} {
		w.exec(`DELETE FROM project_log_entries`)
		w.connect(&logs[0], &logdef.Budget{Field: "rate", Attribute: of, Tell: []int{80}})
		w.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: item.ID, Values: logtest.Values(`{"hours":"1h","rate":"95 USD"}`)})
		w.later()
		require.NoError(t, w.teller.Pass(ctx))
		got := w.taken()
		require.Len(t, got, 1, "Noor may not read it")
		n := got[0]
		assert.Equal(t, []string{logtest.Dana.Email, figures + ". Build the page"}, []string{n.Recipient, notifyrender.Excerpt(n)})
		assert.True(t, w.mayRead(n))
		n.Recipient = logtest.Noor.Email
		assert.False(t, w.mayRead(n))
	}
	for _, kept := range w.audit {
		assert.NotContains(t, fmt.Sprint(kept), "USD")
	}
}

// TestAnEmailAsksAgainRealDB (#3738): whoever may not read the figures, or the item,
// by the time an email goes out is not sent it.
func TestAnEmailAsksAgainRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"1h"}}`)
	w.hours(item.ID, "1h")
	w.later()
	require.NoError(t, w.teller.Pass(ctx))
	got := w.taken()
	require.Len(t, got, 2)
	at := slices.IndexFunc(got, func(n notification.Notification) bool { return n.Recipient == logtest.Mia.Email })
	n := got[at]
	assert.Equal(t, "https://platform.example.com/portal/projects/prj_website/work/"+item.Reference, n.Payload.Link)
	assert.True(t, w.mayRead(n))
	assert.True(t, w.mayRead(notification.Notification{Recipient: logtest.Olu.Email, Payload: notification.Payload{Kind: notification.KindComment}}), "not one about a budget")

	bare := n
	bare.Payload.Budget = nil
	assert.False(t, w.mayRead(bare), "it does not say what it is about")

	w.exec(`UPDATE attributes SET visibility = 'managers' WHERE key = 'estimate'`)
	assert.False(t, w.mayRead(n), "the estimate is for Leads now")
	w.exec(`UPDATE attributes SET visibility = 'readers' WHERE key = 'estimate'`)
	assert.True(t, w.mayRead(n))
	require.NoError(t, w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Mia.Email, ""))
	assert.False(t, w.mayRead(n), "she left")
	n.Recipient = logtest.Dana.Email
	assert.True(t, w.mayRead(n))
	w.Group("Other", attribute.Attribute{Label: "Hours planned", Type: attribute.TypeDuration})
	logs, err := w.Defs.All(ctx)
	require.NoError(t, err)
	w.connect(&logs[0], &logdef.Budget{Field: "hours", Attribute: "other.hours-planned"})
	assert.False(t, w.mayRead(n), "the logbook compares something else now")
}

// TestWhatWasNotReadIsNoAnswerRealDB (#3738): a database that fails while it is
// asked who may read a notice is an error, whichever of the reads it was, and
// never "no", which keeps the email from being sent for good.
func TestWhatWasNotReadIsNoAnswerRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"1h"}}`)
	w.hours(item.ID, "1h")
	w.later()
	require.NoError(t, w.teller.Pass(ctx))
	n := w.taken()[0]
	assert.True(t, w.mayRead(n))
	w.Stops.EachRead(t, "who may read a notice", func() error {
		_, err := w.teller.MayRead(ctx, n)
		return err
	})
	w.teller.As = func(context.Context, string) ([]project.Actor, error) { return nil, testdb.ErrStopped }
	_, err := w.teller.MayRead(ctx, n)
	require.ErrorIs(t, err, testdb.ErrStopped)
}

// inbox is the budgets a person finds in their Inbox, by what each is on. The list
// and the number are of the same ones.
func (w *world) inbox(who project.Actor) []string {
	w.t.Helper()
	reach, err := w.Projects.Reach(ctx, who.Email, who.Personas)
	require.NoError(w.t, err)
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: reach.Read, Leads: reach.Lead}
	})
	w.t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	store, filter := notifyqueue.NewPostgresStore(w.DB), notification.HistoryFilter{Recipient: who.Email, Inbox: true, Opened: true}
	rows, err := store.List(ctx, filter)
	require.NoError(w.t, err)
	n, err := store.Count(ctx, filter)
	require.NoError(w.t, err)
	assert.Equal(w.t, len(rows), n)
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Payload.ItemTitle)
	}
	slices.Sort(out)
	return out
}

// TestTheInboxAsksWhatTheBudgetAsksRealDB (#3738): a figure for Leads only that
// takes in a sub-project is in the Inbox of nobody who does not lead that one, as
// it is not on the project's page and is not emailed, and comes back with the role
// or once nothing is recorded there.
func TestTheInboxAsksWhatTheBudgetAsksRealDB(t *testing.T) {
	w := newWorld(t)
	w.Group("Money", attribute.Attribute{Label: "Budget", Type: attribute.TypeMoney})
	logs, err := w.Defs.All(ctx)
	require.NoError(t, err)
	w.connect(&logs[0], &logdef.Budget{Field: "rate", Attribute: "money.budget"})
	w.Define(logdef.Input{Label: "Visits", EveryProject: true, Fields: []logdef.Field{logtest.Field("Visitors", attribute.TypeNumber)}})
	epic := w.Epic(logtest.Website, "Launch")
	item := w.Item(logtest.Shop, "", "Order the tills")
	pays := func(id, amount string) worklog.Entry {
		return w.Add(logtest.Admin, worklog.NewEntry{Log: "time", ID: id, Values: logtest.Values(`{"hours":"1h","rate":"` + amount + ` USD"}`)})
	}
	for kind, id := range map[string]string{"epic": epic.ID, "project": logtest.Website} {
		w.Set(kind, id, `{"money":{"budget":"10 USD"}}`)
	}
	pays(epic.ID, "9")
	inShop := pays(item.ID, "9")
	w.later()
	require.NoError(t, w.teller.Pass(ctx))

	// agrees asks the Inbox, and what is asked before an email, which reads the
	// budget as the project's page does.
	agrees := func(why string, want ...string) {
		t.Helper()
		assert.Equal(t, want, w.inbox(logtest.Dana), why)
		mailed := []string{}
		require.NoError(t, worklog.Reading{DB: w.DB, What: "what was queued"}.Each(ctx, `SELECT payload FROM notifications ORDER BY payload->>'item_title'`, func(scan func(...any) error) error {
			n, raw := notification.Notification{Recipient: logtest.Dana.Email}, []byte{}
			if err := scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &n.Payload); err != nil {
				return err
			}
			if w.mayRead(n) {
				mailed = append(mailed, n.Payload.ItemTitle)
			}
			return nil
		}))
		assert.Equal(t, want, mailed, "an email: %s", why)
	}
	agrees("she leads both", "Launch", "Website")
	w.member(logtest.Shop, logtest.Olu.Email, project.RoleLead)
	w.member(logtest.Shop, logtest.Dana.Email, project.RoleMember)
	agrees("Shop is in Website's figure, and she is a Member of it", "Launch")

	_, err = w.Logs.Remove(ctx, logtest.Olu, inShop.ID)
	require.NoError(t, err)
	w.Add(logtest.Admin, worklog.NewEntry{Log: "visits", ID: item.ID, Values: logtest.Values(`{"visitors":3}`)})
	agrees("only another logbook has something in Shop", "Launch", "Website")
	pays(logtest.Shop, "1")
	agrees("recorded on Shop itself", "Launch")
	w.exec(`UPDATE attributes SET visibility = 'readers' WHERE key = 'rate'`)
	agrees("the field is for everybody", "Launch", "Website")
	w.exec(`UPDATE attributes SET visibility = 'managers' WHERE key IN ('rate', 'budget')`)
	agrees("the budget too is for Leads", "Launch")
	w.member(logtest.Shop, logtest.Dana.Email, project.RoleLead)
	agrees("she leads Shop again", "Launch", "Website")
}

// TestAnImportIsToldOnceRealDB (#3738): 5,000 entries, sent as an automation sends
// them, are one notice for each person and budget, however often a replica looks.
func TestAnImportIsToldOnceRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"60h"}}`)
	w.Set("project", logtest.Website, `{"planning":{"estimate":"80h"}}`)
	for batch := range 5000 / worklog.MaxAtOnce {
		sent := make([]worklog.NewEntry, worklog.MaxAtOnce)
		for i := range sent {
			sent[i] = worklog.NewEntry{Log: "time", ID: item.ID, Key: fmt.Sprintf("import/%d/%d", batch, i), Values: logtest.Values(`{"hours":"1m"}`)}
		}
		_, err := w.Logs.Add(ctx, logtest.Dana, sent, true)
		require.NoError(t, err)
		require.NoError(t, w.teller.Pass(ctx))
	}
	assert.Empty(t, w.got(), "it is still going on")
	says := item.Reference + " has used 100% of its hours budget | 83h 20m of 60h. Build the page"
	assert.Equal(t, []string{"dana: " + says, "dana: Website has used 100% of its hours budget | 83h 20m of 80h", "mia: " + says}, w.told())
	assert.Empty(t, w.told())
}

// TestNothingIsLostRealDB (#3738): a platform that stops at any point between an
// entry and its notices tells everyone once when it runs again, and a budget that
// changes all the time is told all the same.
func TestNothingIsLostRealDB(t *testing.T) {
	w := newWorld(t)
	item := w.Item(logtest.Website, "", "Build the page")
	w.assign(item.Reference, logtest.Mia.Email)
	w.Set("work_item", item.ID, `{"planning":{"estimate":"1h"}}`)
	w.hours(item.ID, "1h")
	w.later()
	count := func(of string) string {
		var n int
		require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+of).Scan(&n))
		return fmt.Sprint(n)
	}
	w.Stops.EachStatement(t, func() string { return count("notifications") + " " + count("project_budget_told") }, func() error { return w.teller.Pass(ctx) })
	assert.Len(t, w.got(), 2)
	assert.Equal(t, "0 0", count("project_budget_changes")+" "+count("project_budget_due"))

	w.Set("work_item", item.ID, `{"planning":{"estimate":"2h"}}`)
	w.hours(item.ID, "1h")
	require.NoError(t, w.teller.Pass(ctx))
	w.exec(`UPDATE project_budget_due SET first_at = first_at - INTERVAL '11 minutes'`)
	require.NoError(t, w.teller.Pass(ctx))
	assert.Len(t, w.got(), 2)
}

// TestAnAdministratorSetsThePercentagesRealDB (#3738): 80 and 100 for a budget
// that says none, and nobody is told where there are none.
func TestAnAdministratorSetsThePercentagesRealDB(t *testing.T) {
	w := newWorld(t)
	logs, err := w.Defs.All(ctx)
	require.NoError(t, err)
	assert.Equal(t, []int{80, 100}, logs[0].Budget.Tell)
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h"}}`)
	saved := w.connect(&logs[0], &logdef.Budget{Field: "hours", Attribute: "planning.estimate", Tell: []int{}})
	assert.Equal(t, []int{}, saved.Budget.Tell)
	w.hours(item.ID, "6h")
	assert.Empty(t, w.told())
	saved = w.connect(&logs[0], &logdef.Budget{Field: "hours", Attribute: "planning.estimate", Tell: []int{100, 50, 100}})
	assert.Equal(t, []int{50, 100}, saved.Budget.Tell)
	assert.Empty(t, w.told(), "with the next change")
	w.hours(item.ID, "1h")
	assert.Equal(t, []string{"dana: " + item.Reference + " has used 50% of its hours budget | 7h of 10h, 3h left. Build the page"}, w.told())
	saved = w.connect(&logs[0], &logdef.Budget{Field: "hours", Attribute: "planning.estimate"})
	assert.Equal(t, []int{50, 100}, saved.Budget.Tell, "one that says none keeps them")
	for _, tell := range [][]int{{0}, {101}, {-5, 80}} {
		_, err := w.Defs.Save(ctx, attribute.Who(logtest.Admin), "time", logdef.Input{
			Label: "Time", On: logtest.Everything, EveryProject: true,
			Fields: []logdef.Field{{Attribute: logs[0].Fields[0]}}, Budget: &logdef.Budget{Field: "hours", Attribute: "planning.estimate", Tell: tell},
		}, true)
		require.ErrorContains(t, err, "percentages from 1 to 100")
	}
}

// TestAGoalIsReachedRealDB (#3738): what is counted toward a goal is told in the
// words of one.
func TestAGoalIsReachedRealDB(t *testing.T) {
	w := newWorld(t)
	w.Group("Survey", attribute.Attribute{Label: "Goal", Type: attribute.TypeNumber})
	answers := logtest.Field("Answers", attribute.TypeNumber)
	answers.Required = true
	w.connect(w.Define(logdef.Input{Label: "Answers", EveryProject: true, Fields: []logdef.Field{answers}}), &logdef.Budget{Field: "answers", Attribute: "survey.goal"})
	w.Set("project", logtest.Website, `{"survey":{"goal":500}}`)
	w.Add(logtest.Mia, worklog.NewEntry{Log: "answers", ID: logtest.Website, Values: logtest.Values(`{"answers":500}`)})
	assert.Equal(t, []string{"dana: Website has reached 100% of its goal for answers | 500 of 500"}, w.told())
}
