//go:build integration

package usersapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/usersapi"
)

func body(t *testing.T, v any) string {
	t.Helper()
	out, err := json.Marshal(v)
	require.NoError(t, err)
	return string(out)
}

func TestHowManyUsersGoAtOnce_RealDB(t *testing.T) {
	s := newSite(t)
	emails, users := make([]string, 201), make([]map[string]string, 201)
	for i := range emails {
		emails[i] = fmt.Sprintf("p%d@example.com", i)
		users[i] = map[string]string{"email": emails[i]}
	}
	for path, in := range map[string]any{
		"/known": map[string]any{"emails": emails}, "/new": map[string]any{"users": users}, "/access": map[string]any{"people": emails, "no_access": true},
	} {
		var said problem
		require.Equal(t, 400, s.call("POST", path, body(t, in), "", &said), path)
		assert.Equal(t, "You chose 201 people. Choose up to 200 at once.", said.Detail)
		assert.Equal(t, 400, s.call("POST", path, `{`, "", nil), path)
	}
	assert.Equal(t, 400, s.call("POST", "/access/check", `{`, "", nil))
	assert.Equal(t, 400, s.call("POST", "/access/check", `{"people":["ben@example.com"]}`, "", nil), "a check refuses what a change does")
	assert.Equal(t, 404, s.call("POST", "/access/check", `{"people":["gone@example.com"],"no_access":true}`, "", nil))
	assert.Equal(t, 400, s.call("POST", "/new", `{"users":[{"email":"x@example.com","last_name":"`+strings.Repeat("a", 101)+`"}]}`, "", nil))
	var all usersapi.List
	require.Equal(t, 200, s.call("GET", "/list", "", "", &all))
	assert.Equal(t, 5, all.All, "nobody was added")
}

// An address twice in one list is one user, and only what somebody has can be
// taken from them.
func TestAChangeOfOneUserTwice_RealDB(t *testing.T) {
	s := newSite(t)
	var added usersapi.Added
	require.Equal(t, 201, s.call("POST", "/new", `{"users":[{"email":"New@example.com"},{"email":" new@example.com "}]}`, "", &added))
	assert.Len(t, added.Added, 1)
	var done usersapi.Changed
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["cy@example.com"],"add_personas":["store"],"add_roles":["closing"]}`, "", &done))
	var check usersapi.Check
	require.Equal(t, 200, s.call("POST", "/access/check", `{"people":["cy@example.com"],"remove_personas":["store"],"remove_roles":["closing"]}`, "", &check))
	assert.Equal(t, []string{"trino_query"}, check.Effect.Tools.Loses)
	assert.Equal(t, "closing", check.Effect.Roles[0].Role)
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["cy@example.com"],"remove_personas":["store"],"remove_roles":["closing"]}`, "", &done))
	assert.Equal(t, 1, done.Changed)
	assert.Empty(t, done.Users[0].Personas)
	done = usersapi.Changed{}
	require.Equal(t, 200, s.call("POST", "/access", `{"people":["cy@example.com"],"remove_personas":["store"]}`, "", &done))
	assert.Zero(t, done.Changed)
	assert.Nil(t, done.Undo, "nothing changed, so there is nothing to take back")
}

func TestUsersThatCannotBeRead_RealDB(t *testing.T) {
	s := newSite(t)
	_, err := s.db.ExecContext(context.Background(), `ALTER TABLE users RENAME TO users_gone`)
	require.NoError(t, err)
	for _, c := range [][3]string{
		{"GET", "/list", ""},
		{"GET", "/ben@example.com/page", ""},
		{"GET", "/ben@example.com/use", ""},
		{"POST", "/known", `{"emails":["ben@example.com"]}`},
		{"POST", "/access/check", `{"people":["ben@example.com"],"no_access":true}`},
		{"POST", "/access", `{"people":["ben@example.com"],"no_access":true}`},
		{"POST", "/new", `{"users":[{"email":"x@example.com"}]}`},
	} {
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, httptest.NewRequest(c[0], "/api/v1/admin/people"+c[1], strings.NewReader(c[2])))
		assert.Equal(t, http.StatusInternalServerError, w.Code, c[1])
		assert.NotContains(t, w.Body.String(), "relation", c[1])
	}
	assert.False(t, s.svc.Resolver.NoAccess("ben@example.com"))
}
