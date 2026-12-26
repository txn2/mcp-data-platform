package filelist

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var (
	day    = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	signed = &access.User{UserID: "u-ann", Email: "ann@example.com"}
)

// ann is a member with the persona analyst.
func ann() Caller {
	return Caller{Claims: resource.Claims{Sub: "u-ann", Email: "ann@example.com", Personas: []string{"analyst"}}, Key: "u-ann", Persona: "analyst"}
}

// boss is an administrator, who sees the files of guests too.
func boss() Caller {
	return Caller{
		Claims:  resource.Claims{Sub: "u-bo", Email: "bo@example.com", IsAdmin: true, ManageExternalFiles: true, ExternalFolder: func(string) bool { return false }},
		Key:     "u-bo",
		Outside: []string{"u-gus", "gus@client.example"},
	}
}

// stored holds a file of ann's, one for everyone, and one of bob's.
type stored map[string]*resource.Resource

func (s stored) Get(_ context.Context, id string) (*resource.Resource, error) {
	if id == "broken" {
		return nil, errors.New("secret of the database")
	}
	if f, ok := s[id]; ok {
		return f, nil
	}
	return nil, fmt.Errorf("reading a file: %w", sql.ErrNoRows)
}

var kinds = stored{
	"mine":   {ID: "mine", Scope: resource.ScopeUser, ScopeID: "u-ann", UploaderSub: "u-ann"},
	"global": {ID: "global", Scope: resource.ScopeGlobal},
	"theirs": {ID: "theirs", Scope: resource.ScopeUser, ScopeID: "u-bob", UploaderSub: "u-bob"},
}

// opens records what was opened.
type opens struct {
	by, what string
	err      error
}

func (o *opens) RecordOpen(_ context.Context, userID string, kind library.Kind, id string) error {
	o.by, o.what = userID, string(kind)+" "+id
	return o.err
}

type who struct{}

func (who) WriteFile(w http.ResponseWriter, _ *http.Request, c resource.Claims, f *resource.Resource) {
	_, _ = w.Write([]byte(c.Sub + " asks about " + f.ID))
}

type site struct {
	mock   sqlmock.Sqlmock
	mux    *http.ServeMux
	store  *Store
	opens  *opens
	caller Caller
	refuse error
	routes *single
}

func newSite(t *testing.T, c Caller) *site {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	s := &site{mock: mock, mux: http.NewServeMux(), store: &Store{DB: db}, opens: &opens{}, caller: c, routes: &single{}}
	Mount(Config{
		Store: s.store, Files: kinds, Opens: s.opens, Who: who{}, Routes: s.routes, Undo: undo.New(db),
		Caller: func(*http.Request, *access.User) (Caller, error) { return s.caller, s.refuse },
	})(s.mux, nil)
	return s
}

func (s *site) ask(t *testing.T, method, target, body string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, base+target, strings.NewReader(body))
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	return w
}

func (s *site) get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	return s.ask(t, http.MethodGet, target, "", signed)
}

func into[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var out T
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func refused(t *testing.T, w *httptest.ResponseRecorder, code int, says string) {
	t.Helper()
	assert.Equal(t, code, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), says)
	assert.NotContains(t, w.Body.String(), "secret")
}

func TestEveryRouteAsksWhoItIs(t *testing.T) {
	for _, route := range []struct{ method, target string }{
		{http.MethodGet, "/list"},
		{http.MethodGet, "/libraries"},
		{http.MethodGet, "/folders?library=mine"},
		{http.MethodGet, "/people?of=outside"},
		{http.MethodGet, "/mine/place"},
		{http.MethodGet, "/mine/who-can-open"},
		{http.MethodGet, "/mine/uses"},
		{http.MethodGet, "/mine/ended-share"},
		{http.MethodPost, "/mine/opened"},
		{http.MethodPost, "/bulk"},
	} {
		s := newSite(t, ann())
		refused(t, s.ask(t, route.method, route.target, "{}", nil), http.StatusUnauthorized, "authentication required")
		s.refuse = resource.ErrForbidden
		refused(t, s.ask(t, route.method, route.target, "{}", signed), http.StatusForbidden, "your persona does not have access to Resources")
		s.refuse = errors.New("secret")
		refused(t, s.ask(t, route.method, route.target, "{}", signed), http.StatusInternalServerError, "could not be read")
		assert.NoError(t, s.mock.ExpectationsWereMet())
	}
}

// A file that is not the caller's to open answers like one that is not there.
func TestAFileThatIsNotTheirs(t *testing.T) {
	for _, route := range []struct{ method, rest string }{{http.MethodGet, "/who-can-open"}, {http.MethodGet, "/uses"}, {http.MethodPost, "/opened"}} {
		s := newSite(t, ann())
		theirs, gone := s.ask(t, route.method, "/theirs"+route.rest, "", signed), s.ask(t, route.method, "/gone"+route.rest, "", signed)
		refused(t, theirs, http.StatusNotFound, "not found")
		assert.Equal(t, gone.Body.String(), theirs.Body.String())
		assert.Empty(t, s.opens.what)
		refused(t, s.ask(t, route.method, "/broken"+route.rest, "", signed), http.StatusInternalServerError, "could not be read")
	}
}

func TestOneFile(t *testing.T) {
	s := newSite(t, ann())
	assert.Equal(t, "u-ann asks about global", s.get(t, "/global/who-can-open").Body.String())

	assert.Equal(t, http.StatusNoContent, s.ask(t, http.MethodPost, "/mine/opened", "", signed).Code)
	assert.Equal(t, opens{by: "u-ann", what: "resource mine"}, *s.opens)
	s.opens.err = errors.New("secret")
	refused(t, s.ask(t, http.MethodPost, "/mine/opened", "", signed), http.StatusInternalServerError, "")

	s.mock.ExpectQuery("script_resource_pins").WithArgs("mine").WillReturnRows(sqlmock.NewRows([]string{"kind", "id"}).AddRow("prompt", "p"))
	assert.JSONEq(t, `{"used_by":{"data":[],"total":1,"hidden":1}}`, s.get(t, "/mine/uses").Body.String())
}

// Somebody who lost a file is told who ended the share, and only they are.
func TestAnEndedShare(t *testing.T) {
	cols := []string{"name", "by", "at"}
	s := newSite(t, ann())
	s.mock.ExpectQuery("JOIN LATERAL").WillReturnRows(sqlmock.NewRows(cols).AddRow("Prices.xlsx", "bob@example.com", day))
	assert.Equal(t, EndedShare{Name: "Prices.xlsx", EndedBy: "bob@example.com", EndedAt: day}, into[EndedShare](t, s.get(t, "/theirs/ended-share")))

	guest := ann()
	guest.External = true
	out := newSite(t, guest)
	out.mock.ExpectQuery("JOIN LATERAL").WillReturnRows(sqlmock.NewRows(cols).AddRow("Prices.xlsx", "bob@example.com", day))
	assert.Equal(t, EndedShare{Name: "Prices.xlsx", EndedAt: day}, into[EndedShare](t, out.get(t, "/theirs/ended-share")), "a person from outside is not told who")

	s.mock.ExpectQuery("JOIN LATERAL").WillReturnRows(sqlmock.NewRows(cols))
	never := s.get(t, "/theirs/ended-share")
	refused(t, never, http.StatusNotFound, "not found")
	assert.Equal(t, never.Body.String(), s.get(t, "/gone/ended-share").Body.String())
	refused(t, s.get(t, "/mine/ended-share"), http.StatusNotFound, "not found")
	s.mock.ExpectQuery("JOIN LATERAL").WillReturnError(errors.New("secret"))
	refused(t, s.get(t, "/theirs/ended-share"), http.StatusInternalServerError, "could not be read")
}
