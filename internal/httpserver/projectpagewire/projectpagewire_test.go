package projectpagewire

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	platformpeople "github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

func personas(t *testing.T) *persona.Registry {
	t.Helper()
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "analyst", Roles: []string{"dp_analyst"}}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "client", Roles: []string{"dp_client"}, External: true}))
	return reg
}

func asStored(who platformpeople.Person) []string { return who.Roles }

const everyone = `FROM users u LEFT JOIN user_notification_prefs`

type entry struct {
	email, first, last, roles string
	confirmed, noAccess       bool
}

func (e entry) row() []driver.Value {
	return []driver.Value{e.email, e.first, e.last, []byte(e.roles), e.confirmed, time.Now(), "", e.noAccess, "", nil, "", nil}
}

func rowsOf(entries ...entry) *sqlmock.Rows {
	out := sqlmock.NewRows([]string{"email", "first", "last", "roles", "confirmed", "seen", "primary", "no_access", "by", "at", "notify", "verified"})
	for _, e := range entries {
		out.AddRow(e.row()...)
	}
	return out
}

func TestWhoIsInTheDirectory(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	read := confirmedPeople(platformpeople.NewStore(db), asStored, personas(t))
	mock.ExpectQuery(everyone).WillReturnRows(rowsOf(
		entry{"dana@example.com", "Dana", "Reyes", `["dp_analyst"]`, true, false},
		entry{"sam@example.com", "", "Ortiz", `[]`, true, false},
		entry{"new@example.com", "New", "Person", `["dp_analyst"]`, false, false},
		entry{"left@example.com", "Left", "Behind", `["dp_analyst"]`, true, true},
		entry{"client@example.org", "Cleo", "Client", `["dp_client"]`, true, false},
	))
	got, err := read(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []roster.Person{
		{Email: "dana@example.com", Name: "Dana Reyes", Personas: []string{"analyst"}},
		{Email: "sam@example.com", Name: "Ortiz", Personas: []string{}},
		{Email: "left@example.com", Name: "Left Behind", Personas: []string{"analyst"}, Out: true, Closed: true},
		{Email: "client@example.org", Name: "Cleo Client", Personas: []string{"client"}, Out: true},
	}, got, "one who has never signed in is left out; a client and one without access count as out")

	mock.ExpectQuery(everyone).WillReturnError(errors.New("db down"))
	_, err = read(context.Background())
	require.ErrorContains(t, err, "db down")
}

// The roles a sign-in would give now decide, not the ones that are stored.
func TestThePersonasAreThoseOfTheNextSignIn(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery(everyone).WillReturnRows(rowsOf(entry{"dana@example.com", "Dana", "", `["dp_client"]`, true, false}))
	assigned := func(platformpeople.Person) []string { return []string{"dp_analyst"} }
	got, err := confirmedPeople(platformpeople.NewStore(db), assigned, personas(t))(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []roster.Person{{Email: "dana@example.com", Name: "Dana", Personas: []string{"analyst"}}}, got)
}

func TestThePagesAreForThoseSignedIn(t *testing.T) {
	p, err := platform.New(platform.WithConfig(&platform.Config{Server: platform.ServerConfig{Name: "test"}}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mux, wrapped := http.NewServeMux(), 0
	Mount(mux, p, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrapped++; next.ServeHTTP(w, r) })
	}, Deps{
		Service: &project.Service{}, Store: projectstore.New(db), Work: &workitem.Service{},
		Actor: func(context.Context) (project.Actor, bool) { return project.Actor{}, false },
	})
	for path, want := range map[string]int{
		"/api/v1/portal/projects/list":             http.StatusUnauthorized,
		"/api/v1/portal/projects/prj_1/items/list": http.StatusUnauthorized,
		"/api/v1/portal/work/list":                 http.StatusUnauthorized,
		"/api/v1/portal/work/summary":              http.StatusUnauthorized,
		"/api/v1/portal/projects/prj_1/pages/list": http.StatusNotFound, // no knowledge store, no pages
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody))
		assert.Equal(t, want, rec.Code, path)
	}
	assert.Equal(t, 4, wrapped, "every route is behind the sign-in")
}

// The topics of a project are counted for whoever reads discussions, and for
// nobody of an external persona, for whom nothing is asked (#3597).
func TestTopicsOf(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	assert.Nil(t, topicsOf(db, nil))
	for name, c := range map[string]struct{ reads, sharedOnly bool }{"no discussions": {}, "external": {true, true}} {
		_, counted, err := topicsOf(db, func(project.Actor) (reads, sharedOnly bool) { return c.reads, c.sharedOnly })(t.Context(), project.Actor{Email: "dana@example.com"}, "prj_1")
		require.NoError(t, err)
		assert.False(t, counted, name)
	}
	count := topicsOf(db, func(who project.Actor) (reads, sharedOnly bool) { return who.Email == "Dana@example.com", false })
	mock.ExpectQuery(`count.*portal_threads`).WillReturnRows(sqlmock.NewRows([]string{"open", "new"}).AddRow(12, 3))
	got, counted, err := count(t.Context(), project.Actor{Email: "Dana@example.com"}, "prj_1")
	require.NoError(t, err)
	assert.True(t, counted)
	assert.Equal(t, projectlist.Topics{Open: 12, New: 3}, got)
	mock.ExpectQuery(`count.*portal_threads`).WillReturnError(errors.New("db down"))
	_, counted, err = count(t.Context(), project.Actor{Email: "Dana@example.com"}, "prj_1")
	require.ErrorContains(t, err, "db down")
	assert.False(t, counted)
}
