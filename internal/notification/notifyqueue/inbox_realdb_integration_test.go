//go:build integration

package notifyqueue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// TestInboxRealDB proves the portal's unread list (#2512) and the retraction
// of a deleted message (#2514) against real Postgres: one person's ids never
// change another's rows, and a retracted message's text leaves every row.
func TestInboxRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()

	enqueue := func(recipient, eventID, message string) {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: recipient, Category: notification.CategoryComment,
			Payload: notification.Payload{Kind: notification.KindComment, ItemID: "thr_1", Message: message, EventID: eventID},
		}))
	}
	enqueue("b@example.com", "evt_1", "the secret number is 42")
	enqueue("b@example.com", "evt_2", "second")
	enqueue("c@example.com", "evt_1", "the secret number is 42")

	unreadOf := func(recipient string) int {
		n, err := store.Count(ctx, notification.HistoryFilter{Recipient: recipient, Unread: true, Inbox: true})
		require.NoError(t, err)
		return n
	}
	require.Equal(t, 2, unreadOf("b@example.com"))

	rows, err := store.List(ctx, notification.HistoryFilter{Recipient: "b@example.com", Unread: true})
	require.NoError(t, err)
	require.Len(t, rows, 2)

	cRows, err := store.List(ctx, notification.HistoryFilter{Recipient: "c@example.com"})
	require.NoError(t, err)
	require.Len(t, cRows, 1)
	marked, err := store.MarkRead(ctx, "b@example.com", []int64{cRows[0].ID})
	require.NoError(t, err)
	require.Zero(t, marked, "another person's id changes nothing")

	unread, err := store.UnreadAmong(ctx, "b@example.com", []int64{rows[0].ID, rows[1].ID, cRows[0].ID})
	require.NoError(t, err)
	require.True(t, unread[rows[0].ID])
	require.False(t, unread[cRows[0].ID])

	var evt2 int64
	for _, r := range rows {
		if r.Payload.EventID == "evt_2" {
			evt2 = r.ID
		}
	}
	marked, err = store.MarkRead(ctx, "b@example.com", []int64{evt2})
	require.NoError(t, err)
	require.EqualValues(t, 1, marked)
	require.Equal(t, 1, unreadOf("b@example.com"))

	// One row for evt_1 is sent and one pending: both stay in their Inboxes
	// with the text removed, and the pending one is never sent (#2906).
	_, err = db.ExecContext(ctx, `UPDATE notifications SET status = 'sent' WHERE recipient = 'c@example.com'`)
	require.NoError(t, err)
	require.NoError(t, store.RetractEvent(ctx, "evt_1"))
	var left int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notifications WHERE payload::text LIKE '%secret number%'`).Scan(&left))
	require.Zero(t, left, "the deleted message's text is in no row")
	var survivors int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notifications WHERE payload ->> 'event_id' = 'evt_1'`).Scan(&survivors))
	require.Equal(t, 2, survivors, "both rows stay in their Inboxes")
	var unreadLeft, pendingLeft int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FILTER (WHERE read_at IS NULL), COUNT(*) FILTER (WHERE status = 'pending')
		   FROM notifications WHERE payload ->> 'event_id' = 'evt_1'`).Scan(&unreadLeft, &pendingLeft))
	require.Zero(t, unreadLeft, "a retracted row no longer counts as unread")
	require.Zero(t, pendingLeft, "a retracted row is never sent")

	// b's evt_2 row is read and their evt_1 row was retracted: nothing left.
	marked, err = store.MarkRead(ctx, "b@example.com", nil)
	require.NoError(t, err)
	require.Zero(t, marked)
}

// TestDropPendingRealDB holds #2725 on a migrated database: a decided
// approval request's approver notices not sent yet are never sent, and stay
// in the Inbox read (#2906); a sent one and another request's are left alone.
func TestDropPendingRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	enqueue := func(recipient, kind, item string) {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: recipient, Category: notification.CategoryShare,
			Payload: notification.Payload{Kind: kind, ItemID: item},
		}))
	}
	enqueue("a1@example.com", notification.KindApprovalRequest, "apr_1")
	enqueue("a2@example.com", notification.KindApprovalRequest, "apr_1")
	enqueue("a1@example.com", notification.KindApprovalRequest, "apr_2")
	enqueue("j@example.com", notification.KindApprovalDecision, "apr_1")
	sent, err := store.List(ctx, notification.HistoryFilter{Recipient: "a2@example.com"})
	require.NoError(t, err)
	require.Len(t, sent, 1)
	require.NoError(t, store.MarkSent(ctx, []int64{sent[0].ID}))

	dropped, err := store.DropPending(ctx, notification.KindApprovalRequest, "apr_1")
	require.NoError(t, err)
	assert.Equal(t, int64(1), dropped, "only the unsent notice of apr_1 is stopped")
	for to, want := range map[string]int{"a1@example.com": 2, "a2@example.com": 1, "j@example.com": 1} {
		rows, err := store.List(ctx, notification.HistoryFilter{Recipient: to})
		require.NoError(t, err)
		assert.Len(t, rows, want, to)
	}
	var status string
	var read bool
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT status, read_at IS NOT NULL FROM notifications
		  WHERE recipient = 'a1@example.com' AND payload ->> 'item_id' = 'apr_1'`).Scan(&status, &read))
	assert.Equal(t, notification.StatusInbox, status)
	assert.True(t, read, "nothing waits on a decided request")
}

// TestWithdrawStatusRealDB holds #2908 on a migrated database: an undone
// status change's notices, held for its undo window, are deleted for every
// recipient, emailed or not; a sent one, another change's and a comment that
// names the same event are left alone.
func TestWithdrawStatusRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	later := time.Now().Add(10 * time.Minute)
	enqueue := func(recipient, kind, eventID, status string) {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: recipient, Category: notification.CategoryComment, Status: status, VisibleAt: later, ScheduledFor: later,
			Payload: notification.Payload{Kind: kind, ItemID: "thr_1", EventID: eventID, Status: "resolved"},
		}))
	}
	enqueue("author@example.com", notification.KindThreadStatus, "evt_1", notification.StatusPending)
	enqueue("helper@example.com", notification.KindThreadStatus, "evt_1", notification.StatusInbox)
	enqueue("asked@example.com", notification.KindValidationRequest, "evt_1", notification.StatusPending)
	enqueue("asker@example.com", notification.KindValidationAnswer, "evt_1", notification.StatusInbox)
	enqueue("sent@example.com", notification.KindThreadStatus, "evt_1", notification.StatusPending)
	enqueue("author@example.com", notification.KindThreadStatus, "evt_2", notification.StatusPending)
	enqueue("author@example.com", notification.KindComment, "evt_1", notification.StatusPending)
	var sentID int64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT id FROM notifications WHERE recipient = 'sent@example.com'`).Scan(&sentID))
	require.NoError(t, store.MarkSent(ctx, []int64{sentID}))

	withdrawn, err := store.WithdrawStatus(ctx, "evt_1")
	require.NoError(t, err)
	assert.Equal(t, int64(4), withdrawn)
	var left []string
	rows, err := db.QueryContext(ctx, `SELECT recipient || ':' || (payload ->> 'kind') || ':' || (payload ->> 'event_id')
	                                     FROM notifications ORDER BY 1`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		left = append(left, s)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{
		"author@example.com:comment:evt_1",
		"author@example.com:thread_status:evt_2",
		"sent@example.com:thread_status:evt_1",
	}, left)
}

// TestExceptKindsRealDB holds #2907 on a migrated database: a listing that
// leaves out the thread kinds drops a comment and a mention, keeps a share,
// and keeps a row whose payload names no kind at all.
func TestExceptKindsRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	for _, kind := range []string{notification.KindComment, notification.KindMention, notification.KindAsset, ""} {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: "k@example.com", Category: notification.CategoryShare, Payload: notification.Payload{Kind: kind},
		}))
	}
	filter := notification.HistoryFilter{Recipient: "k@example.com", Inbox: true, Unread: true, ExceptKinds: notification.ThreadKinds()}
	rows, err := store.List(ctx, filter)
	require.NoError(t, err)
	kinds := make([]string, 0, len(rows))
	for _, r := range rows {
		kinds = append(kinds, r.Payload.Kind)
	}
	require.ElementsMatch(t, []string{notification.KindAsset, ""}, kinds)
	n, err := store.Count(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, 2, n)
}

// TestWhatIsNoLongerOpenRealDB (#3596): what was said on a page of a project is
// listed and counted for nobody who cannot open the page now, comes back with
// their access, and an email withheld for it leaves the queue.
func TestWhatIsNoLongerOpenRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by, work_key) VALUES ('p1', 'Stores', 'x', 'OPS')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ('kp_in', 'in', 'In', '', 'p1')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('kp_free', 'free', 'Free', '')`,
		`INSERT INTO portal_threads (id, target_type, knowledge_page_id, kind, title, status, author_id, author_email)
			SELECT 'thr_' || id, 'knowledge_page', id, 'comment', '', 'open', 'x', 'x@example.com' FROM portal_knowledge_pages WHERE id IN ('kp_in', 'kp_free')`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	for _, thread := range []string{"thr_kp_in", "thr_kp_free", "thr_gone"} {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: "b@example.com", Category: notification.CategoryComment, Payload: notification.Payload{Kind: notification.KindComment, ItemID: thread, Message: "in " + thread},
		}))
	}
	// The thread is purged some time after it was deleted, and the notice stays.
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "b@example.com", Category: notification.CategoryComment,
		Payload: notification.Payload{Kind: notification.KindComment, ItemID: "purged", About: &notification.About{Kind: "knowledge_page", ID: "kp_in"}},
	}))
	open := knowledgepage.ProjectAccess{Projects: []string{"p1"}}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess { return open })
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })

	filter := notification.HistoryFilter{Recipient: "b@example.com", Inbox: true, Opened: true}
	about := func() []string {
		rows, err := store.List(ctx, filter)
		require.NoError(t, err)
		out := []string{}
		for _, r := range rows {
			out = append(out, r.Payload.ItemID)
		}
		n, err := store.Count(ctx, filter)
		require.NoError(t, err)
		assert.Equal(t, len(out), n)
		return out
	}
	assert.ElementsMatch(t, []string{"thr_kp_in", "thr_kp_free", "thr_gone", "purged"}, about())
	open.Projects = []string{}
	assert.ElementsMatch(t, []string{"thr_kp_free", "thr_gone"}, about())
	open.All = true
	assert.Len(t, about(), 4, "an administrator opens every page")

	rows, err := store.List(ctx, filter)
	require.NoError(t, err)
	require.NoError(t, store.Withhold(ctx, []int64{rows[0].ID}))
	pending := 0
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM notifications WHERE status = 'pending'`).Scan(&pending))
	assert.Equal(t, 3, pending)
	assert.Len(t, about(), 4, "it stays in the Inbox")
	require.NoError(t, db.Close())
	assert.Error(t, store.Withhold(ctx, []int64{1}))
}

// TestPutBack_RealDB: a claimed row that was put back is claimed again once its
// wait is over, and not before, with no attempt counted (#3738).
func TestPutBack_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "a@example.com", Category: notification.CategoryBudget, Payload: notification.Payload{Kind: notification.KindBudget},
	}))
	claim := func() (*notification.Notification, error) {
		return store.ClaimImmediate(ctx, time.Minute, allTransports)
	}
	for range 2 {
		row, err := claim()
		require.NoError(t, err)
		assert.Equal(t, 1, row.Attempts, "what was not tried is not counted")
		require.NoError(t, store.PutBack(ctx, []int64{row.ID}, time.Minute))
		_, err = claim()
		require.ErrorIs(t, err, notification.ErrNoWork, "it waits")
		_, err = db.ExecContext(ctx, `UPDATE notifications SET scheduled_for = scheduled_for - INTERVAL '1 minute'`)
		require.NoError(t, err)
	}
	require.NoError(t, db.Close())
	assert.Error(t, store.PutBack(ctx, []int64{1}, time.Minute))
}
