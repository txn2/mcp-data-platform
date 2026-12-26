package webhookwire

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpg"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

func deployment(t *testing.T, admin bool) *platform.Platform {
	t.Helper()
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Admin: platform.AdminConfig{Enabled: &admin},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// Every route of the sources is behind the administrators' sign-in.
func TestMountAdmin(t *testing.T) {
	refuse := func(*platform.Platform) func(http.Handler) http.Handler {
		return func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
		}
	}
	nobody := func(*http.Request) string { return "" }
	w := &Webhooks{Service: whadmin.New(whadmin.Deps{})}
	code := func(mux *http.ServeMux, path string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		return rec.Code
	}
	mux := http.NewServeMux()
	w.MountAdmin(mux, deployment(t, true), refuse, nobody)
	for _, path := range []string{"/api/v1/admin/webhooks/sources", "/api/v1/admin/webhooks/status"} {
		assert.Equal(t, http.StatusForbidden, code(mux, path), path)
	}
	mux = http.NewServeMux()
	w.MountAdmin(mux, deployment(t, false), refuse, nobody)
	(*Webhooks)(nil).MountAdmin(mux, deployment(t, true), refuse, nobody)
	assert.Equal(t, http.StatusNotFound, code(mux, "/api/v1/admin/webhooks/sources"))
	assert.Empty(t, trinoConnections(deployment(t, true)))
}

// mailbox is one source that waits for a person's password.
type mailbox struct {
	whadmin.Sources
	setter    string
	takenBack int
}

func (m *mailbox) Get(context.Context, string) (whsource.Source, error) {
	src := whsource.Source{Name: "inbox", Config: whsource.Config{Input: whsource.InputIMAP, IMAP: &whsource.IMAP{Host: "mail.example.com"}}}
	src.Auth.SecretSetter, src.Auth.Username = m.setter, "stock@example.com"
	return src, nil
}

func (*mailbox) Reminded(context.Context, string, time.Time, time.Duration) (bool, error) {
	return true, nil
}

func (m *mailbox) NotReminded(context.Context, string) error { m.takenBack++; return nil }

// outbox keeps what was written, or fails.
type outbox struct {
	notification.QueueStore
	sent []notification.Notification
	err  error
}

func (o *outbox) Enqueue(_ context.Context, n notification.Notification) error {
	o.sent = append(o.sent, n)
	return o.err
}

func (o *outbox) EnqueueChannel(_ context.Context, rows []notification.Notification, _ notification.ChannelGate) (notification.ChannelOutcome, error) {
	o.sent = append(o.sent, rows...)
	return notification.ChannelOutcome{}, o.err
}

type asUsual struct{ notification.PrefsStore }

func (asUsual) Get(_ context.Context, email string) (notification.Prefs, error) {
	return notification.DefaultPrefs(email), nil
}

func TestARemindedPersonGetsAMessage(t *testing.T) {
	src, out := &mailbox{setter: "lee@example.com"}, &outbox{}
	enq := notification.NewEnqueuer(asUsual{}, out, notification.DailyAt{Zone: time.UTC})
	t.Cleanup(enq.Close)
	w := &Webhooks{Service: whadmin.New(whadmin.Deps{Sources: src})}
	_, err := w.Service.Remind(t.Context(), "inbox", "dana@example.com")
	require.ErrorIs(t, err, whadmin.ErrNoMessages)

	w.EnableReminders(enq, "https://portal.example.com/")
	to, err := w.Service.Remind(t.Context(), "inbox", "dana@example.com")
	require.NoError(t, err)
	assert.Equal(t, "lee@example.com", to)
	require.NotEmpty(t, out.sent)
	assert.Equal(t, "lee@example.com", out.sent[0].Recipient)

	out.err = errors.New("down")
	_, err = w.Service.Remind(t.Context(), "inbox", "dana@example.com")
	require.Error(t, err)
	assert.Equal(t, 1, src.takenBack, "one that was not written does not hold back the next")
}

func TestAlertState(t *testing.T) {
	for _, w := range []*Webhooks{nil, {}} {
		_, on, err := w.AlertState(t.Context())
		require.NoError(t, err)
		assert.False(t, on, "a platform without webhooks has no state")
	}
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery(".").WillReturnError(errors.New("down"))
	w := &Webhooks{alertDeps: whalert.Deps{DB: db, Settings: whalert.NewSettingsStore(db), Reader: whstore.New(db), Sources: whsource.NewStore(db, nil)}}
	w.EnableAlerts(nil, "https://portal.example.com", nil)
	_, on, err := w.AlertState(t.Context())
	require.ErrorContains(t, err, "the webhook alerts")
	assert.False(t, on)
}

func TestSourceDatabase_WithoutOne(t *testing.T) {
	none := sourceDatabase{appdb: func() whpg.Database { return nil }}
	_, _, err := none.Tables(t.Context(), "orders")
	require.ErrorIs(t, err, errNoAppDB)
	_, err = none.Waiting(t.Context(), whsource.Source{})
	assert.ErrorIs(t, err, errNoAppDB)
}
