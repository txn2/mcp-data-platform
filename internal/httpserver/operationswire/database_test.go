package operationswire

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

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// withDatabase is the parts of a platform whose database is mock.
func withDatabase(t *testing.T) (parts, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	mock.MatchExpectationsInOrder(false)
	t.Cleanup(func() { _ = db.Close() })
	notify, err := notifydelivery.New(notifydelivery.Config{DB: db})
	require.NoError(t, err)
	return parts{p: aPlatform(t, nil), db: db, notify: notify, steps: undo.New(db), admin: func(*http.Request) string { return "ada@example.com" }}, mock
}

func status(t *testing.T, mux *http.ServeMux, path string) int {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/"+path, http.NoBody))
	return w.Code
}

func TestWhenConnectionsWereDeleted(t *testing.T) {
	of, mock := withDatabase(t)
	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM config_changelog").WithArgs("connection", `{"api/shop","graphql/shop"}`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "at"}).AddRow("shop", at))
	got, err := of.deleted(context.Background(), []string{"shop"})
	require.NoError(t, err)
	assert.Equal(t, map[string]time.Time{"shop": at}, got)
	mock.ExpectQuery("FROM config_changelog").WillReturnError(errors.New("db down"))
	_, err = of.deleted(context.Background(), []string{"shop"})
	require.ErrorContains(t, err, "db down")
}

// What needs a database is served with one, and says so when it does not
// answer; an empty list would read as nothing to do.
func TestADatabaseThatDoesNotAnswer(t *testing.T) {
	of, _ := withDatabase(t)
	mux := http.NewServeMux()
	open := func(next http.Handler) http.Handler { return next }
	of.dashboard(mux, open)
	of.deliveries(mux, open)
	of.indexing(mux, open)
	of.feedback(mux, open)
	of.events(mux, open)
	for _, path := range []string{"dashboard/attention", "notifications/list", "index-jobs/failed/list", "platform-feedback/posts/list"} {
		assert.Equal(t, http.StatusInternalServerError, status(t, mux, path), path)
	}
	assert.Equal(t, http.StatusNotFound, status(t, mux, "audit/events/list"), "the platform records no events")
}

func TestHowLongWhatWasSentIsKept(t *testing.T) {
	of, _ := withDatabase(t)
	of.p.Config().Notifications.InboxRetentionDays = new(45)
	sent := of.sent()
	assert.Equal(t, 45*24*time.Hour, sent.People)
	assert.Equal(t, notifydelivery.HistoryRetention, sent.Channels)
	assert.NotNil(t, sent.Mail)
}
