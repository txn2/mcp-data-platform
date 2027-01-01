//go:build integration

package deliveryapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

type kept struct{ rows []middleware.AuditEvent }

func (k *kept) Log(_ context.Context, e middleware.AuditEvent) error {
	k.rows = append(k.rows, e)
	return nil
}

type mail struct {
	smtp.SettingsStore
	set *smtp.Settings
}

func (m *mail) Get(context.Context) (*smtp.Settings, error) {
	if m.set == nil {
		return nil, smtp.ErrNotFound
	}
	return m.set, nil
}

type fixture struct {
	t     *testing.T
	db    *sql.DB
	queue *notifyqueue.PostgresStore
	mux   *http.ServeMux
	log   kept
	mail  mail
}

func start(t *testing.T) *fixture {
	f := &fixture{t: t, db: testdb.New(t), mux: http.NewServeMux()}
	f.queue = notifyqueue.NewPostgresStore(f.db)
	Register(f.mux, func(h http.Handler) http.Handler { return h }, &Config{
		DB: f.db, Mail: &f.mail, Trail: adminchange.Trail{Audit: &f.log}, Admin: func(*http.Request) string { return "alex@example.com" },
		People: 90 * 24 * time.Hour, Channels: 30 * 24 * time.Hour,
	})
	f.exec(`INSERT INTO users (email, first_name, last_name, no_access) VALUES ('priya@example.com', 'Priya', 'Patel', FALSE), ('kim@example.com', 'Kim', 'Lee', TRUE)`)
	f.exec(`INSERT INTO notification_channels (name, kind, enabled) VALUES ('ops-alerts', 'slack', TRUE), ('quiet', 'slack', FALSE)`)
	return f
}

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	_, err := f.db.ExecContext(f.t.Context(), query, args...)
	require.NoError(f.t, err)
}

// add queues a message made hours ago, failed with problem when there is one.
func (f *fixture) add(hours int, n notification.Notification, problem string) string {
	f.t.Helper()
	require.NoError(f.t, f.queue.Enqueue(f.t.Context(), n))
	var id int64
	require.NoError(f.t, f.db.QueryRowContext(f.t.Context(), `UPDATE notifications SET created_at = NOW() - make_interval(hours => $1)
		WHERE id = (SELECT MAX(id) FROM notifications) RETURNING id`, hours).Scan(&id))
	if problem != "" {
		require.NoError(f.t, f.queue.Fail(f.t.Context(), []int64{id}, problem))
	}
	return strconv.FormatInt(id, 10)
}

func (f *fixture) ask(method, path, body string, into any) int {
	f.t.Helper()
	w := httptest.NewRecorder()
	address, batch := strings.CutPrefix(path, "../")
	if !batch {
		address = "notifications/" + path
	}
	f.mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/admin/"+address, strings.NewReader(body)))
	if into != nil && w.Code == http.StatusOK {
		require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func share(to, title string) notification.Notification {
	return notification.Notification{
		Recipient: to, Category: notification.CategoryShare,
		Payload: notification.Payload{Kind: notification.KindAsset, ItemID: "as-1", ItemTitle: title, Actor: "sam@example.com", Message: "For your eyes only"},
	}
}

func post(channel, title string) notification.Notification {
	return notification.Notification{
		Recipient: "channel:" + channel, Channel: channel, Category: notification.CategoryChannel,
		Payload: notification.Payload{Kind: notification.KindChannel, Document: &notification.Document{Title: title, Suppressed: 3}},
	}
}

func TestDeliveryHistory_RealDB(t *testing.T) {
	f := start(t)
	f.exec(`INSERT INTO portal_assets (id, owner_id, name, s3_bucket, s3_key, content_type) VALUES ('as-1', 'u', 'Returns by reason', 'b', 'k', 'text/csv')`)
	down := "sending email to priya@example.com: " + mailfail.Unreachable.Sentence()
	one := f.add(1, share("priya@example.com", "Returns by reason"), down)
	two := f.add(2, share("nobody@example.com", "Weekly sales"), "sending email: 550 5.1.1 The account does not exist: 550 5.1.1")
	three := f.add(3, post("ops-alerts", "Orders arrived late"), "upstream answered HTTP 403: missing_scope: notifychannel: upstream refused the message")
	four := f.add(4, post("late-orders", "Check late orders"), `channel "late-orders" no longer exists`)
	five := f.add(5, share("priya@example.com", "Store hours"), "")
	six := f.add(6, share("kim@example.com", "Prices"), mailfail.SignIn.Sentence())
	inbox := share("priya@example.com", "Only in the Inbox")
	inbox.Status = notification.StatusInbox
	f.add(0, inbox, "")

	for query, want := range map[string][]string{
		"":                       {one, two, three, four, five, six},
		"f.st=failed&f.at=2h":    {one},
		"f.why=no_answer":        {one},
		"f.why=address":          {two},
		"f.why=channel_refused":  {three},
		"f.why=channel_gone":     {four},
		"f.st=pending":           {five},
		"f.ch=ops-alerts":        {three},
		"f.kind=share&sort=at":   {six, five, two, one},
		"f.to=priya@example.com": {one, five},
		"q=patel+returns":        {one},
		"q=arrived+late":         {three},
		"q=with+you":             {one, two, five, six},
		"q=missing_scope":        {three},
		"q=eyes+only":            {},
	} {
		var l List
		require.Equal(t, http.StatusOK, f.ask(http.MethodGet, "list?"+query, "", &l), query)
		ids := []string{}
		for _, it := range l.Items {
			ids = append(ids, it.ID)
		}
		assert.Equal(t, want, ids, query)
		assert.Equal(t, len(want), l.Total, query)
		assert.Equal(t, 6, l.All, query)
	}

	var l List
	f.ask(http.MethodGet, "list", "", &l)
	assert.Equal(t, []any{"none", 90, 30, 5}, []any{l.MailServer, l.KeptDaysPeople, l.KeptDaysChannels, l.MostTries})
	assert.Len(t, l.Reasons, 5)
	assert.Len(t, l.Filters["why"], 5, "a message that waits has no reason")
	first := l.Items[0]
	assert.Equal(t, []any{"Failed", "The mail server did not respond", true, true, "sam@example.com"},
		[]any{statusNames[first.Status], first.ReasonName, first.HasAccount, first.CanResend, first.From})
	assert.False(t, l.Items[1].HasAccount)
	assert.Equal(t, 3, l.Items[2].Repeats)
	assert.Equal(t, "Its channel was deleted.", l.Items[3].WhyNot)
	assert.NotNil(t, l.Items[4].NextAt)
	assert.Equal(t, "The recipient no longer has access.", l.Items[5].WhyNot)

	f.mail.set = &smtp.Settings{Enabled: true}
	f.ask(http.MethodGet, "list", "", &l)
	assert.Equal(t, "ready", l.MailServer)

	var p Page
	require.Equal(t, http.StatusOK, f.ask(http.MethodGet, one+"/page?f.st=failed", "", &p))
	assert.Equal(t, &About{Kind: "asset", ID: "as-1", Name: "Returns by reason"}, p.About)
	assert.Equal(t, []any{"", two, 1, 5}, []any{p.Place.Previous, p.Place.Next, p.Place.Position, p.Place.Total})
	f.exec("UPDATE portal_assets SET deleted_at = NOW()")
	f.ask(http.MethodGet, one+"/page", "", &p)
	assert.True(t, p.About.Gone)
	assert.Equal(t, http.StatusNotFound, f.ask(http.MethodGet, "999999/page", "", nil))
	assert.Equal(t, http.StatusNotFound, f.ask(http.MethodGet, "abc/page", "", nil))
}

func TestSendingMessagesAgain_RealDB(t *testing.T) {
	f := start(t)
	down := mailfail.Unreachable.Sentence()
	old := f.add(20*24, share("priya@example.com", "Returns by reason"), down)
	other := f.add(1, share("nobody@example.com", "Weekly sales"), down)
	gone := f.add(1, post("late-orders", "Check"), `channel "late-orders" no longer exists`)
	off := f.add(1, post("quiet", "Check"), `channel "quiet" is disabled`)
	waits := f.add(1, share("priya@example.com", "Store hours"), "")
	// About a message that was deleted, and a request that was answered.
	comment := share("priya@example.com", "Returns by reason")
	comment.Payload.Kind, comment.Payload.EventID = notification.KindComment, "ev-1"
	deleted := f.add(1, comment, down)
	request := share("priya@example.com", "Publish it")
	request.Payload.Kind, request.Payload.ItemID = notification.KindApprovalRequest, "apr-1"
	answered := f.add(1, request, down)

	assert.Equal(t, http.StatusBadRequest, f.ask(http.MethodPost, "resend", `{}`, nil))
	assert.Equal(t, http.StatusBadRequest, f.ask(http.MethodPost, "resend", `{"reason":"moon"}`, nil))
	assert.Equal(t, http.StatusBadRequest, f.ask(http.MethodPost, "resend", `{"ids":["1"],"reason":"no_answer"}`, nil))
	assert.Empty(t, f.log.rows)

	var out ResendAnswer
	require.Equal(t, http.StatusOK, f.ask(http.MethodPost, "resend", `{"ids":["`+strings.Join([]string{gone, off, waits, "nine", "999999"}, `","`)+`"]}`, &out))
	assert.Empty(t, out.Applied)
	assert.Empty(t, out.Batch)
	why := map[string]string{}
	for _, s := range out.Skipped {
		why[s.ID] = s.Reason
	}
	assert.Equal(t, map[string]string{gone: "Its channel was deleted.", off: "Its channel is turned off.", waits: "The message did not fail.", "nine": goneMessage, "999999": goneMessage}, why)

	require.Equal(t, http.StatusOK, f.ask(http.MethodPost, "resend", `{"reason":"no_answer"}`, &out))
	assert.Equal(t, []int{4, 2}, []int{out.Requested, len(out.Applied)})
	why = map[string]string{}
	for _, s := range out.Skipped {
		why[s.ID] = s.Reason
	}
	assert.Equal(t, map[string]string{deleted: "The original message was deleted.", answered: "The request was already decided."}, why)
	require.Len(t, f.log.rows, 2)
	last := f.log.rows[1]
	assert.Equal(t, []any{"alex@example.com", resendTool, "no_answer", 2}, []any{last.UserEmail, last.ToolName, last.Parameters["reason"], last.Parameters["sent_again"]})

	// It has its days anew: the message of 20 days ago is not given up.
	_, err := f.queue.PurgeOld(t.Context(), notification.Retention{Resolved: 30 * 24 * time.Hour, PendingTTL: 7 * 24 * time.Hour, Inbox: 90 * 24 * time.Hour})
	require.NoError(t, err)
	var state BatchState
	require.Equal(t, http.StatusOK, f.ask(http.MethodGet, "../notification-batches/"+out.Batch, "", &state))
	assert.Equal(t, []int{2, 2, 0, 0}, []int{state.Total, state.Waiting, state.Retrying, state.Failed})

	number := func(id string) []int64 {
		n, err := strconv.ParseInt(id, 10, 64)
		require.NoError(t, err)
		return []int64{n}
	}
	require.NoError(t, f.queue.KeepAddress(t.Context(), number(old), "priya.mobile@example.com"))
	require.NoError(t, f.queue.MarkSent(t.Context(), number(old)))
	require.NoError(t, f.queue.Retry(t.Context(), number(other), down, time.Minute))
	f.ask(http.MethodGet, "../notification-batches/"+out.Batch, "", &state)
	assert.Equal(t, []int{2, 1, 1, 1}, []int{state.Total, state.Waiting, state.Retrying, state.Sent})
	assert.Equal(t, http.StatusNotFound, f.ask(http.MethodGet, "../notification-batches/none", "", nil))

	var l List
	f.ask(http.MethodGet, "list?f.batch="+out.Batch, "", &l)
	require.Len(t, l.Items, 2)
	assert.Equal(t, []any{other, "no_answer", "Waiting"}, []any{l.Items[0].ID, l.Items[0].Reason, statusNames[l.Items[0].Status]})
	assert.Equal(t, "priya.mobile@example.com", l.Items[1].SentTo)
	assert.NotNil(t, l.Items[1].ResentAt)
}

func TestTrouble_RealDB(t *testing.T) {
	f := start(t)
	c := &Config{DB: f.db, Mail: &f.mail}
	f.add(1, share("priya@example.com", "Waits"), "")
	f.add(2, share("priya@example.com", "A"), mailfail.Recipient.Sentence())
	f.add(3, share("priya@example.com", "B"), mailfail.Unreachable.Sentence())
	f.add(4, share("priya@example.com", "C"), mailfail.Unreachable.Sentence())
	f.add(24*8, share("priya@example.com", "Too old"), mailfail.Unreachable.Sentence())
	f.add(5, post("ops-alerts", "Stock"), `channel "ops-alerts" no longer exists`)

	got, err := c.Trouble(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, "none", got.MailServer)
	assert.Equal(t, 1, got.Waiting)
	require.Len(t, got.Emails, 2)
	assert.Equal(t, "no_answer", got.Emails[0].Value)
	assert.Equal(t, 2, got.Emails[0].Count, "one of eight days ago is left out")
	require.Len(t, got.Channels, 1)
	assert.Equal(t, "channel_gone", got.Channels[0].Value)

	f.mail.set = &smtp.Settings{Enabled: true}
	got, err = c.Trouble(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, "ready", got.MailServer)
	f.exec(`UPDATE notifications SET attempts = 2, last_error = $1 WHERE status = 'pending'`, mailfail.Unreachable.Sentence())
	got, err = c.Trouble(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, "not_answering", got.MailServer)
}

// A message leads to what it is about: the item of a comment and not its
// thread, the automation of a run, a connection; and to nothing for a message
// about nothing.
func TestWhatAMessageIsAbout_RealDB(t *testing.T) {
	f := start(t)
	f.exec(`INSERT INTO portal_assets (id, owner_id, name, s3_bucket, s3_key, content_type) VALUES ('as-1', 'u', 'Returns by reason', 'b', 'k', 'text/csv')`)
	f.exec(`INSERT INTO portal_threads (id, kind, target_type, asset_id, title, author_id, author_email) VALUES ('th-1', 'question', 'asset', 'as-1', 'Why?', 'u', 'sam@example.com')`)
	f.exec(`INSERT INTO projects (id, name, created_by) VALUES ('prj-1', 'Harbor Street', 'sam@example.com')`)
	f.exec(`INSERT INTO portal_threads (id, kind, target_type, project_id, title, author_id, author_email) VALUES ('tp-1', 'comment', 'project', 'prj-1', 'Which slate', 'u', 'sam@example.com')`)
	f.exec(`INSERT INTO connection_instances (kind, name, config) VALUES ('mcp', 'chat', '{}')`)
	to := func(p notification.Payload) notification.Notification {
		return notification.Notification{Recipient: "priya@example.com", Category: notification.CategoryShare, Payload: p}
	}
	asset := &About{Kind: "asset", ID: "as-1", Name: "Returns by reason"}
	for name, c := range map[string]struct {
		n    notification.Notification
		want *About
	}{
		"a comment":          {to(notification.Payload{Kind: notification.KindComment, ItemID: "th-1", ItemTitle: "Why?"}), asset},
		"a topic":            {to(notification.Payload{Kind: notification.KindComment, ItemID: "tp-1", ItemTitle: "Which slate"}), &About{Kind: "project", ID: "prj-1", Name: "Harbor Street"}},
		"a message":          {to(notification.Payload{Kind: notification.KindMessage, ItemID: "as-1"}), asset},
		"a connection":       {to(notification.Payload{Kind: notification.KindConnectionAuth, Connection: &notification.ConnectionAuth{Kind: "mcp", Name: "chat"}}), &About{Kind: "connection", ID: "mcp/chat", Name: "chat"}},
		"a run that is gone": {post("ops-alerts", "Stock"), nil},
		"no item":            {to(notification.Payload{Kind: notification.KindMessage}), nil},
	} {
		if name == "a run that is gone" {
			c.n.Payload.Document.Source = &notification.DocumentSource{RunID: "run-1"}
			c.want = &About{Kind: "automation", ID: "run-1", Gone: true}
		}
		var p Page
		require.Equal(t, http.StatusOK, f.ask(http.MethodGet, f.add(1, c.n, "")+"/page", "", &p), name)
		assert.Equal(t, c.want, p.About, name)
	}
	f.mail.set = &smtp.Settings{}
	var l List
	f.ask(http.MethodGet, "list", "", &l)
	assert.Equal(t, "off", l.MailServer)
	assert.Equal(t, http.StatusBadRequest, f.ask(http.MethodPost, "resend", `{`, nil))
	assert.Equal(t, http.StatusBadRequest, f.ask(http.MethodPost, "resend", `{"ids":["1"`+strings.Repeat(`,"1"`, 500)+`]}`, nil), "more than can be named at once")
	assert.Empty(t, f.log.rows)
}
