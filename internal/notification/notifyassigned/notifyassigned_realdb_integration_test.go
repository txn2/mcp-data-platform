//go:build integration

package notifyassigned_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyassigned"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const base = "https://platform.example.com"

// world is a project whose work service tells people of what is assigned to them.
type world struct {
	*logtest.World
	t      *testing.T
	teller *notifyassigned.Teller
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{World: logtest.New(t), t: t}
	enqueuer := notification.NewEnqueuer(notifyprefs.NewPostgresStore(w.DB), notifyqueue.NewPostgresStore(w.DB), notification.DailyAt{Hour: 8})
	t.Cleanup(enqueuer.Close)
	w.teller = &notifyassigned.Teller{
		DB: w.DB, Projects: w, Notify: enqueuer, BaseURL: base,
		As: func(_ context.Context, email string) ([]project.Actor, error) {
			return []project.Actor{{Email: email}}, nil
		},
	}
	w.Work.Assigned = func(ctx context.Context, by string, people []string) (workitem.Told, error) {
		return w.teller.Ready(ctx, by, people)
	}
	return w
}

func (w *world) exec(q string, args ...any) {
	w.t.Helper()
	_, err := w.DB.ExecContext(w.t.Context(), q, args...)
	require.NoError(w.t, err)
}

// row is a queued notice, with whether the Inbox shows it now and whether it is
// emailed.
type row struct {
	notification.Notification
	shown, unread bool
}

func (w *world) rows() []row {
	w.t.Helper()
	got, err := w.DB.QueryContext(w.t.Context(), `SELECT id, recipient, category, status, digest, payload, visible_at <= clock_timestamp(), read_at IS NULL FROM notifications ORDER BY id`)
	require.NoError(w.t, err)
	defer func() { _ = got.Close() }()
	var out []row
	for got.Next() {
		var r row
		var raw []byte
		require.NoError(w.t, got.Scan(&r.ID, &r.Recipient, &r.Category, &r.Status, &r.Digest, &raw, &r.shown, &r.unread))
		require.NoError(w.t, json.Unmarshal(raw, &r.Payload))
		out = append(out, r)
	}
	require.NoError(w.t, got.Err())
	return out
}

// says is each notice as its reader sees it: who, the line, what it quotes and
// where it leads.
func (w *world) says() []string {
	w.t.Helper()
	out := []string{}
	for _, r := range w.rows() {
		assert.Equal(w.t, notification.CategoryAssigned, r.Category)
		out = append(out, strings.Join([]string{strings.TrimSuffix(r.Recipient, "@example.com"), notifyrender.Subject(r.Notification), notifyrender.Excerpt(r.Notification), strings.TrimPrefix(r.Payload.Link, base+"/portal")}, " | "))
	}
	return out
}

func (w *world) assign(ctx context.Context, by project.Actor, it *workitem.Item, to string) {
	w.t.Helper()
	_, err := w.Work.UpdateItem(ctx, by, it.ID, "", workitem.ItemChange{Assignee: &to})
	require.NoError(w.t, err)
}

func (w *world) mayTell(n notification.Notification) bool {
	w.t.Helper()
	may, err := w.teller.MayTell(w.t.Context(), n)
	require.NoError(w.t, err)
	return may
}

// inbox is how many notices the Inbox of a person who opens these projects shows.
func (w *world) inbox(who project.Actor) int {
	w.t.Helper()
	open := []string{}
	list, err := w.List(w.t.Context(), who, project.ListFilter{})
	require.NoError(w.t, err)
	for _, p := range list {
		open = append(open, p.ID)
	}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess { return knowledgepage.ProjectAccess{Projects: open} })
	defer knowledgepage.SetProjectScope(nil)
	n, err := notifyqueue.NewPostgresStore(w.DB).Count(w.t.Context(), notification.HistoryFilter{Recipient: who.Email, Opened: true})
	require.NoError(w.t, err)
	return n
}

// TestSomebodyElseAssignsWorkRealDB (#3756): the person is told when an item is
// given to them and when it is made for them, with its title, its project and who
// did it, and it opens the item. Nobody is told what they gave themselves, an item
// that was theirs already, or a change of something else.
func TestSomebodyElseAssignsWorkRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	it := w.Item(logtest.Website, "", "Order the tills")
	w.assign(ctx, logtest.Dana, it, logtest.Mia.Email)
	want := `mia | dana@example.com assigned “Order the tills” to you | ` + it.Reference + ` in Website | /projects/` + logtest.Website + `/work/` + it.Reference
	assert.Equal(t, []string{want}, w.says())
	first := w.rows()[0]
	assert.Equal(t, notification.StatusPending, first.Status, "emailed at once, as a mention is")
	assert.True(t, first.shown, "a change outside a call waits for no other")
	assert.Equal(t, it.ID, first.Payload.ItemID)

	due, same := "2027-02-01", logtest.Mia.Email
	_, err := w.Work.UpdateItem(ctx, logtest.Dana, it.ID, "", workitem.ItemChange{Due: &due, Assignee: &same})
	require.NoError(t, err)
	assert.Len(t, w.says(), 1, "it was hers already")

	w.exec(`DELETE FROM notifications`)
	_, err = w.Work.CreateItem(ctx, logtest.Dana, workitem.ItemInput{Project: logtest.Website, Title: "Print the signs", Assignee: logtest.Noor.Email})
	require.NoError(t, err)
	own, err := w.Work.CreateItem(ctx, logtest.Mia, workitem.ItemInput{Project: logtest.Website, Title: "Mine", Assignee: logtest.Mia.Email})
	require.NoError(t, err)
	none := ""
	w.assign(ctx, logtest.Mia, own, none)
	w.assign(ctx, logtest.Mia, own, logtest.Mia.Email)
	got := w.says()
	require.Len(t, got, 1, "%v", got)
	assert.Contains(t, got[0], "noor | dana@example.com assigned “Print the signs” to you")

	// A change that is refused tells nobody: the notice is part of it.
	w.exec(`DELETE FROM notifications`)
	stale := 1
	_, err = w.Work.UpdateItem(ctx, logtest.Dana, own.ID, "", workitem.ItemChange{Assignee: &[]string{logtest.Noor.Email}[0], BaseVersion: stale})
	require.Error(t, err)
	assert.Empty(t, w.says())
}

// TestAnAssignmentTakenBackRealDB (#3756): the person who had the item before is not
// told of it as new, and the one it was given to by mistake gets no email.
func TestAnAssignmentTakenBackRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	it := w.Item(logtest.Website, "", "Order the tills")
	w.assign(ctx, logtest.Dana, it, logtest.Mia.Email)
	w.exec(`DELETE FROM notifications`)
	w.assign(ctx, logtest.Dana, it, logtest.Noor.Email)
	w.assign(ctx, logtest.Dana, it, logtest.Mia.Email)
	got := w.rows()
	require.Len(t, got, 1, "%v", w.says())
	assert.Equal(t, logtest.Noor.Email, got[0].Recipient)
	assert.False(t, w.mayTell(got[0].Notification), "it is not hers any more")

	w.exec(`UPDATE project_events SET created_at = created_at - INTERVAL '1 hour'`)
	w.assign(ctx, logtest.Dana, it, logtest.Noor.Email)
	w.exec(`UPDATE project_events SET created_at = created_at - INTERVAL '1 hour'`)
	w.assign(ctx, logtest.Dana, it, logtest.Mia.Email)
	assert.Len(t, w.rows(), 3, "an hour later it is news again")
}

// TestOneCallIsOneNoticeRealDB (#3756): what one call assigns to a person is one
// notice however many transactions it takes, and what another call does is another.
func TestOneCallIsOneNoticeRealDB(t *testing.T) {
	w := newWorld(t)
	items := make([]*workitem.Item, 0, 20)
	for i := range 20 {
		items = append(items, w.Item(logtest.Website, "", fmt.Sprintf("Item %d", i)))
	}
	shop := w.Item(logtest.Shop, "", "Set up the shop")

	call := producedby.InCall(t.Context(), "call-1")
	w.assign(call, logtest.Dana, items[0], logtest.Mia.Email)
	got := w.rows()
	require.Len(t, got, 1)
	assert.False(t, got[0].shown, "it waits for the next of its call")
	assert.Equal(t, items[0].ID, got[0].Payload.ItemID)
	for _, it := range items[1:] {
		w.assign(call, logtest.Dana, it, logtest.Mia.Email)
	}
	assert.Equal(t, []string{"mia | dana@example.com assigned 20 work items to you | In Website | /projects/" + logtest.Website + "/work"}, w.says())
	got = w.rows()
	assert.Empty(t, got[0].Payload.ItemTitle, "one of many is not named")
	assert.Len(t, got[0].Payload.Assigned.Items, 20)
	w.assign(call, logtest.Dana, shop, logtest.Mia.Email)
	assert.Equal(t, []string{"mia | dana@example.com assigned 21 work items to you | In 2 projects | /work"}, w.says())

	// One the reader saw already is theirs to read again, in its place.
	w.exec(`UPDATE notifications SET visible_at = NOW() - INTERVAL '1 minute', read_at = NOW()`)
	w.assign(call, logtest.Dana, w.Item(logtest.Website, "", "One more"), logtest.Mia.Email)
	got = w.rows()
	require.Len(t, got, 1)
	assert.True(t, got[0].shown && got[0].unread)
	assert.Contains(t, w.says()[0], "22 work items")

	// Another call, another person who assigns, and another person are each their own.
	w.assign(producedby.InCall(t.Context(), "call-2"), logtest.Dana, w.Item(logtest.Website, "", "Later"), logtest.Mia.Email)
	w.assign(call, logtest.Noor, w.Item(logtest.Website, "", "By Noor"), logtest.Mia.Email)
	w.assign(call, logtest.Dana, w.Item(logtest.Website, "", "For Noor"), logtest.Noor.Email)
	assert.Len(t, w.rows(), 4)

	// One that was emailed says what was true then.
	w.exec(`UPDATE notifications SET status = 'sent'`)
	w.assign(call, logtest.Dana, w.Item(logtest.Website, "", "After the email"), logtest.Noor.Email)
	assert.Len(t, w.rows(), 5)
}

// TestManyAtOnceRealDB (#3756): items that one call makes together are one notice to
// each person, and changes of one call made at the same time are too.
func TestManyAtOnceRealDB(t *testing.T) {
	w := newWorld(t)
	who, err := w.Work.Writing(t.Context(), logtest.Dana)
	require.NoError(t, err)
	in := []workitem.ItemInput{}
	for i := range 6 {
		to := []string{logtest.Mia.Email, logtest.Noor.Email, logtest.Dana.Email}[i%3]
		in = append(in, workitem.ItemInput{Project: logtest.Website, Title: fmt.Sprintf("Item %d", i), Assignee: to})
	}
	for _, r := range who.CreateItems(t.Context(), in) {
		require.NoError(t, r.Err)
	}
	assert.Equal(t, []string{
		"mia | dana@example.com assigned 2 work items to you | In Website | /projects/" + logtest.Website + "/work",
		"noor | dana@example.com assigned 2 work items to you | In Website | /projects/" + logtest.Website + "/work",
	}, w.says())

	w.exec(`DELETE FROM notifications`)
	call := producedby.InCall(t.Context(), "call-1")
	var done sync.WaitGroup
	for i := range 8 {
		it := w.Item(logtest.Website, "", fmt.Sprintf("Together %d", i))
		done.Go(func() {
			to := logtest.Mia.Email
			_, err := w.Work.UpdateItem(call, logtest.Dana, it.ID, "", workitem.ItemChange{Assignee: &to})
			assert.NoError(t, err)
		})
	}
	done.Wait()
	got := w.rows()
	require.Len(t, got, 1, "%v", w.says())
	assert.Len(t, got[0].Payload.Assigned.Items, 8)
}

// TestARunOfAnAutomationRealDB (#3756): the calls a run makes one after the other are
// one notice until the Inbox shows it. What the run does later is another.
func TestARunOfAnAutomationRealDB(t *testing.T) {
	w := newWorld(t)
	run := producedby.InRun(t.Context(), &producedby.Run{ID: "run-1"})
	for i := range 3 {
		w.assign(producedby.InCall(run, fmt.Sprintf("call-%d", i)), logtest.Dana, w.Item(logtest.Website, "", fmt.Sprintf("Item %d", i)), logtest.Mia.Email)
	}
	require.Len(t, w.rows(), 1)
	assert.Contains(t, w.says()[0], "assigned 3 work items to you")
	w.exec(`UPDATE notifications SET visible_at = NOW()`)
	w.assign(producedby.InCall(run, "call-9"), logtest.Dana, w.Item(logtest.Website, "", "Later"), logtest.Mia.Email)
	assert.Len(t, w.rows(), 2)
}

// TestWhatThePersonChoseRealDB (#3756): turning the type off keeps it from email and
// leaves it in the Inbox, and the daily email takes it when that was chosen.
func TestWhatThePersonChoseRealDB(t *testing.T) {
	w := newWorld(t)
	prefs := notifyprefs.NewPostgresStore(w.DB)
	for who, mode := range map[string]string{logtest.Mia.Email: notification.ModeOff, logtest.Noor.Email: notification.ModeDaily} {
		_, err := prefs.Set(t.Context(), who, notification.PrefsUpdate{Categories: map[string]string{notification.CategoryAssigned: mode}})
		require.NoError(t, err)
	}
	call := producedby.InCall(t.Context(), "call-1")
	for _, who := range []string{logtest.Mia.Email, logtest.Noor.Email} {
		for i := range 2 {
			w.assign(call, logtest.Dana, w.Item(logtest.Website, "", fmt.Sprintf("Item %d", i)), who)
		}
	}
	got := w.rows()
	require.Len(t, got, 2)
	assert.Equal(t, notification.StatusInbox, got[0].Status)
	assert.Equal(t, []any{notification.StatusPending, true}, []any{got[1].Status, got[1].Digest})
	var tomorrow bool
	require.NoError(t, w.DB.QueryRowContext(t.Context(), `SELECT scheduled_for = date_trunc('hour', scheduled_for) AND EXTRACT(HOUR FROM scheduled_for AT TIME ZONE 'UTC') = 8 FROM notifications WHERE id = $1`, got[1].ID).Scan(&tomorrow))
	assert.True(t, tomorrow, "the second item does not move the daily email")
}

// TestAFloodIsNotEmailedRealDB (#3756): past thirty in an hour from one person to
// another, notices reach the Inbox and are not emailed.
func TestAFloodIsNotEmailedRealDB(t *testing.T) {
	w := newWorld(t)
	for i := range 32 {
		w.assign(producedby.InCall(t.Context(), fmt.Sprintf("call-%d", i)), logtest.Dana, w.Item(logtest.Website, "", fmt.Sprintf("Item %d", i)), logtest.Mia.Email)
	}
	emailed := map[string]int{}
	for _, r := range w.rows() {
		emailed[r.Status]++
	}
	assert.Equal(t, map[string]int{notification.StatusPending: 30, notification.StatusInbox: 2}, emailed)
}

// TestWhoIsStillToldRealDB (#3756): the email and the alert are judged again when
// they are made, and the Inbox with every read: a person who left the team, an item
// handed on, archived or deleted.
func TestWhoIsStillToldRealDB(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	secret, other := w.Item(logtest.Website, "", "The secret title"), w.Item(logtest.Website, "", "Another")
	call := producedby.InCall(ctx, "call-1")
	w.assign(ctx, logtest.Dana, secret, logtest.Mia.Email)
	w.assign(call, logtest.Dana, other, logtest.Mia.Email)
	w.assign(call, logtest.Dana, secret, logtest.Noor.Email)
	w.assign(call, logtest.Dana, secret, logtest.Mia.Email)
	got := w.rows()
	one := got[0].Notification
	assert.True(t, w.mayTell(one))
	assert.Equal(t, 2, w.inbox(logtest.Mia), "%v", w.says())
	assert.True(t, w.mayTell(notification.Notification{Recipient: logtest.Mia.Email, Payload: notification.Payload{Kind: notification.KindBudget}}), "another kind is another's to judge")
	assert.False(t, w.mayTell(notification.Notification{Recipient: logtest.Mia.Email, Payload: notification.Payload{Kind: notification.KindAssigned}}))

	w.exec(`UPDATE project_work SET archived_at = NOW() WHERE page_id = $1`, secret.ID)
	assert.False(t, w.mayTell(one), "archived")
	w.exec(`UPDATE project_work SET archived_at = NULL WHERE page_id = $1`, secret.ID)
	w.exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = $1`, other.ID)
	assert.False(t, w.mayTell(got[1].Notification), "deleted")
	assert.Equal(t, 1, w.inbox(logtest.Mia), "what is gone opens nothing")
	assert.True(t, w.mayTell(one))

	require.NoError(t, w.Projects.RemoveMember(ctx, logtest.Dana, logtest.Website, logtest.Mia.Email, ""))
	for _, r := range w.rows() {
		if r.Recipient == logtest.Mia.Email {
			assert.False(t, w.mayTell(r.Notification), "she left the team")
		}
	}
	assert.Zero(t, w.inbox(logtest.Mia))

	w.teller.As = func(context.Context, string) ([]project.Actor, error) {
		return nil, errors.New("the directory is away")
	}
	_, err := w.teller.MayTell(ctx, one)
	require.Error(t, err, "an error is no answer")
}
