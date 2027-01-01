//go:build integration

package notifyqueue

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestQueueStoreRealDB exercises the full queue lifecycle against real
// Postgres: enqueue, immediate claim (FOR UPDATE SKIP LOCKED subquery),
// digest batch claim, retry scheduling, permanent failure, and the
// expired-lease reclaim clause.
func TestQueueStoreRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	lease := time.Minute

	// Immediate row lifecycle: enqueue -> claim -> sent.
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "a@example.com", Category: notification.CategoryShare,
		Payload: notification.Payload{Kind: notification.KindAsset, ItemTitle: "Report", Actor: "o@example.com"},
	}))
	claimed, err := store.ClaimImmediate(ctx, lease, allTransports)
	require.NoError(t, err)
	require.Equal(t, "a@example.com", claimed.Recipient)
	require.Equal(t, notification.StatusSending, claimed.Status)
	require.Equal(t, 1, claimed.Attempts)
	require.Equal(t, "Report", claimed.Payload.ItemTitle)

	// A second claim finds nothing (the row is leased).
	_, err = store.ClaimImmediate(ctx, lease, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork)

	require.NoError(t, store.MarkSent(ctx, []int64{claimed.ID}))
	var status string
	var sentAt *time.Time
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT status, sent_at FROM notifications WHERE id = $1`, claimed.ID).
		Scan(&status, &sentAt))
	require.Equal(t, notification.StatusSent, status)
	require.NotNil(t, sentAt)

	// Digest batch: two due rows for one recipient claim together; a not-yet-due
	// row for another recipient stays untouched.
	past := time.Now().UTC().Add(-time.Minute)
	future := time.Now().UTC().Add(time.Hour)
	for _, title := range []string{"One", "Two"} {
		require.NoError(t, store.Enqueue(ctx, notification.Notification{
			Recipient: "d@example.com", Category: notification.CategoryShare, Digest: true,
			ScheduledFor: past, Payload: notification.Payload{Kind: notification.KindAsset, ItemTitle: title},
		}))
	}
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "later@example.com", Category: notification.CategoryShare, Digest: true,
		ScheduledFor: future, Payload: notification.Payload{Kind: notification.KindAsset, ItemTitle: "Later"},
	}))

	batch, err := store.ClaimDigest(ctx, lease, allTransports)
	require.NoError(t, err)
	require.Len(t, batch, 2)
	for _, n := range batch {
		require.Equal(t, "d@example.com", n.Recipient)
	}
	_, err = store.ClaimDigest(ctx, lease, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork, "future-scheduled digest must not be claimable")

	// Retry returns the batch to pending with a future schedule.
	require.NoError(t, store.Retry(ctx, []int64{batch[0].ID, batch[1].ID}, "smtp down", time.Hour))
	_, err = store.ClaimDigest(ctx, lease, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork, "retried rows are scheduled in the future")

	// Fail marks rows permanently failed with the error recorded.
	require.NoError(t, store.Fail(ctx, []int64{batch[0].ID}, "gave up"))
	var lastErr string
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT status, last_error FROM notifications WHERE id = $1`, batch[0].ID).
		Scan(&status, &lastErr))
	require.Equal(t, notification.StatusFailed, status)
	require.Equal(t, "gave up", lastErr)

	// Expired-lease reclaim: a sending row whose locked_until passed is
	// claimable again.
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "crash@example.com", Category: notification.CategoryShare,
		Payload: notification.Payload{Kind: notification.KindAsset, ItemTitle: "Orphan"},
	}))
	orphan, err := store.ClaimImmediate(ctx, lease, allTransports)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`UPDATE notifications SET locked_until = NOW() - INTERVAL '1 second' WHERE id = $1`, orphan.ID)
	require.NoError(t, err)
	reclaimed, err := store.ClaimImmediate(ctx, lease, allTransports)
	require.NoError(t, err)
	require.Equal(t, orphan.ID, reclaimed.ID)
	require.Equal(t, 2, reclaimed.Attempts)
}

// TestANoticeIsPartOfAChangeRealDB (#3738): it is there when the change is, and
// is not when the change was taken back.
func TestANoticeIsPartOfAChangeRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()
	notice := notification.Notification{Recipient: "a@example.com", Category: notification.CategoryBudget, Payload: notification.Payload{Kind: notification.KindBudget, ItemTitle: "Report"}}
	for _, end := range []func(*sql.Tx) error{(*sql.Tx).Rollback, (*sql.Tx).Commit} {
		_, err := store.ClaimImmediate(ctx, time.Minute, allTransports)
		require.ErrorIs(t, err, notification.ErrNoWork)
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		require.NoError(t, EnqueueIn(ctx, tx, notice))
		require.NoError(t, end(tx))
		require.Error(t, EnqueueIn(ctx, tx, notice), "it ended")
	}
	got, err := store.ClaimImmediate(ctx, time.Minute, allTransports)
	require.NoError(t, err)
	require.Equal(t, "Report", got.Payload.ItemTitle)
}

// TestQueuePurgeRealDB proves the retention pass against real Postgres
// (#2906): a person's email not sent within its window is marked failed and
// stays in their Inbox, a person's rows go only past the Inbox's retention,
// and a channel destination's rows go as before.
func TestQueuePurgeRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()

	seed := func(recipient, status string, age time.Duration) int64 {
		var id int64
		require.NoError(t, db.QueryRowContext(ctx,
			`INSERT INTO notifications (recipient, category, payload, status, created_at)
			 VALUES ($1, 'share', '{}', $2, NOW() - ($3 || ' seconds')::INTERVAL)
			 RETURNING id`, recipient, status, int(age.Seconds())).Scan(&id))
		return id
	}
	const day = 24 * time.Hour
	person, channel := "p@example.com", notification.Channel{Name: "ops"}.Recipient()
	oldSent := seed(person, notification.StatusSent, 40*day)
	stalePending := seed(person, notification.StatusPending, 10*day)
	oldInbox := seed(person, notification.StatusInbox, 40*day)
	ancient := seed(person, notification.StatusSent, 100*day)
	ancientInbox := seed(person, notification.StatusInbox, 100*day)
	freshPending := seed(person, notification.StatusPending, time.Hour)
	chanOldSent := seed(channel, notification.StatusSent, 40*day)
	chanStale := seed(channel, notification.StatusPending, 10*day)
	chanFresh := seed(channel, notification.StatusPending, time.Hour)

	purged, err := store.PurgeOld(ctx, notification.Retention{Resolved: 30 * day, PendingTTL: 7 * day, Inbox: 90 * day})
	require.NoError(t, err)
	require.Equal(t, int64(4), purged)

	count := func(ids ...int64) int {
		var n int
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM notifications WHERE id = ANY($1)`, pq.Array(ids)).Scan(&n))
		return n
	}
	require.Zero(t, count(ancient, ancientInbox, chanOldSent, chanStale), "rows past their retention are purged")
	require.Equal(t, 5, count(oldSent, stalePending, oldInbox, freshPending, chanFresh), "the Inbox keeps a person's rows")

	status := func(id int64) (string, string) {
		var st, lastErr string
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT status, last_error FROM notifications WHERE id = $1`, id).Scan(&st, &lastErr))
		return st, lastErr
	}
	st, lastErr := status(stalePending)
	require.Equal(t, notification.StatusFailed, st, "an email not sent within its window is not sent later")
	require.Equal(t, "not sent within 7 days", lastErr)
	st, _ = status(freshPending)
	require.Equal(t, notification.StatusPending, st)
	st, _ = status(oldInbox)
	require.Equal(t, notification.StatusInbox, st, "an Inbox row was never to be sent")
}

// TestInboxRowsAreNeverClaimedRealDB: a row its recipient chose not to have
// emailed is never claimed, and a row not yet visible is in no Inbox read
// (#2906).
func TestInboxRowsAreNeverClaimedRealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	ctx := context.Background()

	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "p@example.com", Category: notification.CategoryComment, Status: notification.StatusInbox,
		Payload: notification.Payload{Kind: notification.KindComment, ItemID: "thr_1"},
	}))
	_, err := store.ClaimImmediate(ctx, time.Minute, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork)
	_, err = store.ClaimDigest(ctx, time.Minute, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork)

	later := time.Now().Add(10 * time.Minute)
	require.NoError(t, store.Enqueue(ctx, notification.Notification{
		Recipient: "p@example.com", Category: notification.CategoryComment, VisibleAt: later, ScheduledFor: later,
		Payload: notification.Payload{Kind: notification.KindComment, ItemID: "thr_2"},
	}))
	_, err = store.ClaimImmediate(ctx, time.Minute, allTransports)
	require.ErrorIs(t, err, notification.ErrNoWork, "a held notice is not emailed before it is visible")
	rows, err := store.List(ctx, notification.HistoryFilter{Recipient: "p@example.com", Inbox: true})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "thr_1", rows[0].Payload.ItemID)
	n, err := store.Count(ctx, notification.HistoryFilter{Recipient: "p@example.com", Unread: true, Inbox: true})
	require.NoError(t, err)
	require.Equal(t, 1, n, "a held notice is not counted unread before it is visible")

	delivery, err := store.Count(ctx, notification.HistoryFilter{Recipient: "p@example.com", Emails: true})
	require.NoError(t, err)
	require.Equal(t, 1, delivery, "the delivery history leaves the Inbox row out")

	marked, err := store.MarkReadAbout(ctx, "p@example.com", "thr_1")
	require.NoError(t, err)
	require.EqualValues(t, 1, marked)
	marked, err = store.MarkReadAbout(ctx, "other@example.com", "thr_2")
	require.NoError(t, err)
	require.Zero(t, marked, "another person's rows are not theirs to mark")
}
