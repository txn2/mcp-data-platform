//go:build integration

package notifyqueue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// peopleMessage is one message from dana to the named people.
func peopleMessage(title, runID string, to ...string) notifypeople.Send {
	s := notifypeople.Send{
		Sender: "dana@example.com", SenderName: "Dana Reyes", Script: "scr_1", Automation: "weekly",
		PerHour: 10,
		Document: notification.Document{
			Title: title, Body: "Up 6%.",
			Source: &notification.DocumentSource{Kind: notification.DocumentSourceScript, RunID: runID},
		},
	}
	for _, a := range to {
		s.To = append(s.To, notifypeople.To{Address: a, Access: notifypeople.AccessHeld})
	}
	return s
}

// TestPeopleCap_ConcurrentSendersOfOnePerson_RealDB: a person's automations
// racing on several replicas reach exactly the cap, never past it, and a
// refused message writes no row.
func TestPeopleCap_ConcurrentSendersOfOnePerson_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		sent, refused int
	)
	for i := range 8 {
		wg.Go(func() {
			e := notification.NewEnqueuer(notifyprefs.NewPostgresStore(db), NewPostgresStore(db), notification.DailyAt{Hour: 13})
			defer e.Close()
			s := peopleMessage("Weekly", fmt.Sprintf("run_%d", i), "a@example.com", "b@example.com")
			s.Script = fmt.Sprintf("scr_%d", i)
			res, err := notifypeople.Notify(ctx, e, s)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, notification.ErrChannelOverCap) {
				refused++
				return
			}
			if err != nil {
				t.Errorf("Notify: %v", err)
			}
			sent += len(res.Sent)
		})
	}
	wg.Wait()
	require.Equal(t, 10, sent, "five messages of two people reach the cap of ten")
	require.Equal(t, 3, refused)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE payload->>'kind' = 'message'`).Scan(&rows))
	require.Equal(t, 10, rows)

	// Another person's messages are counted apart.
	e := notification.NewEnqueuer(notifyprefs.NewPostgresStore(db), NewPostgresStore(db), notification.DailyAt{Hour: 13})
	t.Cleanup(e.Close)
	other := peopleMessage("Hi", "", "a@example.com")
	other.Sender = "lee@example.com"
	res, err := notifypeople.Notify(ctx, e, other)
	require.NoError(t, err)
	require.Len(t, res.Sent, 1)
}

// TestPeopleMessages_KeyInboxAndRunPage_RealDB: a key holds back a repeat, a
// recipient's Inbox holds the message whatever they chose for email, and the
// run's posts name every recipient.
func TestPeopleMessages_KeyInboxAndRunPage_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := NewPostgresStore(db)
	prefs := notifyprefs.NewPostgresStore(db)
	ctx := context.Background()
	_, err := prefs.Set(ctx, "off@example.com", notification.PrefsUpdate{Categories: map[string]string{
		notification.CategoryMessage: notification.ModeOff,
	}})
	require.NoError(t, err)
	e := notification.NewEnqueuer(prefs, store, notification.DailyAt{Hour: 13})
	t.Cleanup(e.Close)

	s := peopleMessage("Weekly", "run_1", "dana@example.com", "off@example.com")
	s.AssetID, s.AssetVersion, s.Document.Key = "ast_1", 12, "weekly"
	s.NotSent = []notification.PersonNotSent{{Person: "lee@example.com", Reason: "they cannot open the asset"}}
	res, err := notifypeople.Notify(ctx, e, s)
	require.NoError(t, err)
	require.Equal(t, []notifypeople.Sent{
		{Person: "dana@example.com", Email: notification.ModeImmediate, Access: notifypeople.AccessHeld},
		{Person: "off@example.com", Email: notification.ModeOff, Access: notifypeople.AccessHeld},
	}, res.Sent)

	again, err := notifypeople.Notify(ctx, e, s)
	require.NoError(t, err)
	require.True(t, again.Suppressed)
	s.Script = "scr_2"
	apart, err := notifypeople.Notify(ctx, e, s)
	require.NoError(t, err)
	require.False(t, apart.Suppressed, "another automation's key is its own")

	inbox, err := store.List(ctx, notification.HistoryFilter{Recipient: "off@example.com", Inbox: true})
	require.NoError(t, err)
	require.Len(t, inbox, 2)
	require.Equal(t, notification.CategoryMessage, inbox[0].Category)

	// The worker claims the emailed row: a message is mail to a person.
	claimed, err := store.ClaimImmediate(ctx, time.Minute, allTransports)
	require.NoError(t, err)
	require.Equal(t, "dana@example.com", claimed.Recipient)
	require.NoError(t, store.MarkSent(ctx, []int64{claimed.ID}))

	posts, err := store.RunPosts(ctx, "run_1")
	require.NoError(t, err)
	require.Len(t, posts, 2)
	p := posts[0]
	require.Equal(t, "Weekly", p.Title)
	require.Equal(t, "ast_1", p.AssetID)
	require.Equal(t, 12, p.AssetVersion)
	require.Len(t, p.Recipients, 2)
	require.Equal(t, notification.StatusSent, p.Recipients[0].Status)
	require.Equal(t, notification.StatusInbox, p.Recipients[1].Status)
	require.Equal(t, "lee@example.com", p.NotSent[0].Person)
}
