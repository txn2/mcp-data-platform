package homewire

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/platform/calllist"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

func database(t *testing.T) *sql.DB {
	t.Helper()
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type log struct{}

func (log) RetentionDays() int { return 90 }

func (log) SessionsFilled(context.Context) (bool, error) { return true, nil }

// behind answers 418 in place of the route, by which a test sees whose
// sign-in it is behind.
func behind(name string) func(http.Handler) http.Handler {
	return func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Behind", name)
			w.WriteHeader(http.StatusTeapot)
		})
	}
}

func asks(mux *http.ServeMux, path string) string {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody))
	if w.Code == http.StatusNotFound {
		return "not there"
	}
	return w.Header().Get("Behind")
}

// Every page is behind the sign-in of the portal, and everybody's sessions and
// calls behind the administrators'.
func TestEachPageIsBehindItsSignIn(t *testing.T) {
	db := database(t)
	mux := http.NewServeMux()
	mountPages(mux, source{db: db, audit: log{}, calls: callrecord.NewPostgresStore(db, callrecord.Config{})},
		Deps{Wrap: behind("portal"), AdminWrap: behind("administration"), Steps: undo.New(db), Notify: &notifydelivery.Handle{}})
	for path, want := range map[string]string{
		"/api/v1/portal/notifications/list": "portal",
		"/api/v1/portal/sessions/list":      "portal",
		"/api/v1/portal/sessions/s/steps":   "portal",
		"/api/v1/portal/activity/summary":   "portal",
		"/api/v1/portal/calls/list":         "portal",
		"/api/v1/admin/sessions/list":       "administration",
		"/api/v1/admin/calls/list":          "administration",
	} {
		assert.Equal(t, want, asks(mux, path), path)
	}
}

// A page whose source is off is not there.
func TestAPageWithoutItsSource(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "homewire-test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	mux := http.NewServeMux()
	Mount(mux, p, Deps{Wrap: behind("portal")})
	assert.Equal(t, "not there", asks(mux, "/api/v1/portal/activity/summary"), "no database")

	db := database(t)
	mux = http.NewServeMux()
	mountPages(mux, source{db: db}, Deps{Wrap: behind("portal"), Steps: undo.New(db)})
	for _, path := range []string{"/api/v1/portal/sessions/list", "/api/v1/portal/activity/summary", "/api/v1/portal/calls/list", "/api/v1/portal/notifications/list"} {
		assert.Equal(t, "not there", asks(mux, path), path)
	}
}

func TestWhoAsks(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	assert.Empty(t, callerID(r))
	assert.Empty(t, callerEmail(r))
	r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: "u-ann", Email: "ann@example.com"}))
	assert.Equal(t, "u-ann", callerID(r))
	assert.Equal(t, "ann@example.com", callerEmail(r))
}

type operations struct {
	apibrowse.None
	err error
}

func (o operations) Service(context.Context) (apibrowse.Service, error) {
	return apibrowse.Service{Ops: []apibrowse.Op{{ID: "get_order", Spec: "shop", Method: "GET", Path: "/orders/{id}", Summary: "Reads one order"}}}, o.err
}

// A call says what its operation is only for an operation its reader may use.
func TestTheOperationOfACall(t *testing.T) {
	reader := operations{}
	apis := &apibrowse.API{
		Reach: func(r *http.Request) (context.Context, []apibrowse.Connection, bool) {
			return r.Context(), []apibrowse.Connection{{Name: "shop", Kind: apigateway.Kind}}, true
		},
		Open: func(context.Context, apibrowse.Connection) (apibrowse.Reader, bool) { return reader, true },
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	got, ok := asked(apis)(r, "shop", "get_order", false)
	assert.True(t, ok)
	assert.Equal(t, calllist.Asked{OperationID: "get_order", Spec: "shop", Method: "GET", Path: "/orders/{id}", Summary: "Reads one order"}, got)
	for _, tc := range []struct {
		connection, operation string
		whole                 bool
	}{{"payroll", "get_order", false}, {"shop", "drop_all", false}, {"shop", "get_order", true}} {
		got, ok = asked(apis)(r, tc.connection, tc.operation, tc.whole)
		assert.False(t, ok, tc)
		assert.Empty(t, got, tc)
	}
	reader.err = errors.New("down")
	_, ok = asked(apis)(r, "shop", "get_order", false)
	assert.False(t, ok)
}
