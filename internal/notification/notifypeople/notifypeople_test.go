package notifypeople

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// queue records the rows and gates a message writes.
type queue struct {
	notification.QueueStore
	rows     []notification.Notification
	gates    []notification.ChannelGate
	suppress bool
	err      error
}

func (q *queue) EnqueueChannel(_ context.Context, rows []notification.Notification, gate notification.ChannelGate) (notification.ChannelOutcome, error) {
	q.gates = append(q.gates, gate)
	if q.err != nil || q.suppress {
		return notification.ChannelOutcome{Suppressed: q.suppress}, q.err
	}
	q.rows = append(q.rows, rows...)
	return notification.ChannelOutcome{}, nil
}

// prefs answers each person's choice for message email, immediate when not
// named.
type prefs struct {
	notification.PrefsStore
	modes map[string]string
}

func (p prefs) Get(_ context.Context, email string) (notification.Prefs, error) {
	out := notification.DefaultPrefs(email)
	if mode, ok := p.modes[email]; ok {
		out.Categories = map[string]string{notification.CategoryMessage: mode}
	}
	return out, nil
}

func enqueuer(t *testing.T, modes map[string]string) (*notification.Enqueuer, *queue) {
	t.Helper()
	q := &queue{}
	e := notification.NewEnqueuer(prefs{modes: modes}, q, notification.DailyAt{Hour: 13})
	t.Cleanup(e.Close)
	return e, q
}

func weeklyTo(addrs ...string) Send {
	s := Send{
		Sender: "Dana@Example.com", SenderName: "Dana Reyes", Automation: "weekly-report", Script: "scr_1",
		AssetID: "ast_1", AssetVersion: 12,
		Document: notification.Document{Title: "Weekly store report", Body: "Bookings are up 6%.", Link: "https://x.example.com/portal/assets/ast_1"},
	}
	for _, a := range addrs {
		s.To = append(s.To, To{Address: a, Access: AccessHeld})
	}
	return s
}

func TestNotify_OneRowForEachPersonAsTheyChose(t *testing.T) {
	e, q := enqueuer(t, map[string]string{"priya@example.com": notification.ModeDaily, "sam@example.com": notification.ModeOff})
	s := weeklyTo("dana@example.com", "priya@example.com", "sam@example.com", "key@apikey.local")
	s.NotSent = []notification.PersonNotSent{{Person: "lee@example.com", Reason: "they cannot open the asset"}}

	res, err := Notify(context.Background(), e, s)
	require.NoError(t, err)
	assert.Equal(t, []Sent{
		{"dana@example.com", notification.ModeImmediate, AccessHeld},
		{"priya@example.com", notification.ModeDaily, AccessHeld},
		{"sam@example.com", notification.ModeOff, AccessHeld},
	}, res.Sent, "the sender is sent what names them")
	require.Len(t, res.NotSent, 2)
	assert.Equal(t, "lee@example.com", res.NotSent[0].Person, "the caller's come first")

	row := q.rows[0]
	assert.Empty(t, row.Channel)
	assert.Equal(t, notification.CategoryMessage, row.Category)
	p := row.Payload
	assert.Equal(t, notification.KindMessage, p.Kind)
	assert.Equal(t, "dana@example.com", p.Actor)
	assert.Equal(t, "ast_1", p.ItemID)
	assert.Equal(t, notification.PeopleMessage{
		SenderName: "Dana Reyes", Automation: "weekly-report", Access: AccessHeld, AssetVersion: 12, NotSent: res.NotSent,
	}, *p.People)
	assert.Equal(t, "dana@example.com", p.Document.ReplyTo, "replies go to the sender")
	assert.Equal(t, notification.ReplyToFromSender, p.Document.ReplyToFrom)
	assert.Equal(t, notification.ChannelGate{Channel: "person:dana@example.com:scr_1", Sender: "dana@example.com", MaxPerHour: 100}, q.gates[0])
}

func TestNotify_NobodyLeftWritesNothing(t *testing.T) {
	e, q := enqueuer(t, nil)
	res, err := Notify(context.Background(), e, weeklyTo("key@apikey.local"))
	require.NoError(t, err)
	assert.Empty(t, res.Sent)
	assert.Len(t, res.NotSent, 1)
	assert.Empty(t, q.gates)
}

func TestNotify_TheKeyIsTheSendersAndTheAutomations(t *testing.T) {
	e, q := enqueuer(t, nil)
	s := weeklyTo("priya@example.com")
	s.Document.Key, s.RepeatAfter, s.PerHour = "weekly", 72*time.Hour, 7
	_, err := Notify(context.Background(), e, s)
	require.NoError(t, err)
	assert.Equal(t, notification.ChannelGate{
		Channel: "person:dana@example.com:scr_1", Sender: "dana@example.com", MaxPerHour: 7, Key: "weekly", Window: 72 * time.Hour,
	}, q.gates[0])

	q.suppress = true
	res, err := Notify(context.Background(), e, s)
	require.NoError(t, err)
	assert.True(t, res.Suppressed)
	assert.Empty(t, res.Sent)
}

func TestNotify_Refusals(t *testing.T) {
	e, q := enqueuer(t, nil)
	many := weeklyTo()
	for i := range MaxPerMessage + 1 {
		many.To = append(many.To, To{Address: fmt.Sprintf("p%d@example.com", i)})
	}
	noSender, noTitle := weeklyTo("a@example.com"), weeklyTo("a@example.com")
	noSender.Sender, noTitle.Document.Title = " ", ""
	for name, s := range map[string]Send{"too many": many, "no sender": noSender, "no title": noTitle} {
		_, err := Notify(context.Background(), e, s)
		assert.Error(t, err, name)
	}
	q.err = fmt.Errorf("gate: %w", notification.ErrChannelOverCap)
	_, err := Notify(context.Background(), e, weeklyTo("a@example.com"))
	require.ErrorIs(t, err, notification.ErrChannelOverCap)
	assert.Contains(t, err.Error(), "100 people")
	q.err = errors.New("down")
	_, err = Notify(context.Background(), e, weeklyTo("a@example.com"))
	require.Error(t, err)
	assert.NotErrorIs(t, err, notification.ErrChannelOverCap)
	assert.Empty(t, q.rows)

	res, err := Notify(context.Background(), nil, weeklyTo("a@example.com"))
	require.NoError(t, err)
	assert.True(t, res.Unavailable)
}

func TestPerHour_UnsetIsTheDefault(t *testing.T) {
	for configured, want := range map[int]int{0: 100, -3: 100, 40: 40} {
		assert.Equal(t, want, PerHour(configured))
	}
}
