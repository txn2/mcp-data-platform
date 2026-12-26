package filelist

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func everyone(context.Context) ([]Person, error) {
	return []Person{
		{Email: "ann@example.com", Name: "Ann Lind", Subject: "u-ann", Persona: "analyst", PersonaName: "Analyst"},
		{Email: "bo@example.com", Name: "Bo", Subject: "u-bo"},
		{Email: "idle@example.com", Name: "Idle", Subject: "u-idle"},
		{Email: "gus@client.example", Name: "Gus", Subject: "u-gus", Persona: "supplier", PersonaName: "Supplier", Outside: true},
		{Email: "eve@client.example", Subject: "u-eve", Outside: true, Persona: "supplier"},
	}, nil
}

func (s *site) people() {
	s.store.Everyone = everyone
	rows := sqlmock.NewRows(scopeColumns)
	holds(rows, "user", "u-ann", 3, 0)
	holds(rows, "user", "ann@example.com", 1, 0)
	holds(rows, "user", "u-bo", 9, 0)
	holds(rows, "user", "u-gus", 2, 2)
	holds(rows, "user", "left@example.com", 5, 0)
	holds(rows, "user", "u-old", 4, 0)
	holds(rows, "global", "", 8, 0)
	s.scopes(rows)
	s.mock.ExpectQuery("added_by").WillReturnRows(sqlmock.NewRows([]string{"email", "by"}).AddRow("gus@client.example", "sam@example.com"))
}

func shownNames(p PeoplePage) []string {
	out := make([]string, 0, len(p.Items))
	for _, r := range p.Items {
		out = append(out, r.Library)
	}
	return out
}

func TestPeopleFromOutside(t *testing.T) {
	s := newSite(t, boss())
	s.people()
	got := into[PeoplePage](t, s.get(t, "/people?of=outside"))
	assert.Equal(t, []string{"user:gus@client.example", "user:eve@client.example"}, shownNames(got), "one without files too")
	assert.Equal(t, []any{2, 2, "sam@example.com", "Supplier"}, []any{got.Items[0].Files, got.Items[0].New, got.Items[0].Responsible, got.Items[0].PersonaName})
	s.people()
	got = into[PeoplePage](t, s.get(t, "/people?of=outside&f.new=yes&sort=name"))
	assert.Equal(t, []string{"user:gus@client.example"}, shownNames(got))
	assert.Equal(t, []int{1, 2}, []int{got.Total, got.All})
}

// The administrator's own library is not among the colleagues', and files
// whose owner is not in the directory are.
func TestColleagues(t *testing.T) {
	for sort, want := range map[string][]string{
		"":        {"user:left@example.com", "user:u-old", "user:ann@example.com"},
		"name":    {"user:ann@example.com", "user:left@example.com", "user:u-old"},
		"-files":  {"user:left@example.com", "user:u-old", "user:ann@example.com"},
		"size":    {"user:u-old", "user:ann@example.com", "user:left@example.com"},
		"-newest": {"user:left@example.com", "user:u-old", "user:ann@example.com"},
	} {
		s := newSite(t, boss())
		s.people()
		got := into[PeoplePage](t, s.get(t, "/people?of=colleagues&sort="+sort))
		assert.Equal(t, want, shownNames(got), sort)
		for _, p := range got.Items {
			assert.True(t, p.MayChange)
			if p.Library == "user:ann@example.com" {
				assert.Equal(t, 4, p.Files, "by the id and by the address")
			}
			if p.Library == "user:u-old" {
				assert.Equal(t, []string{"u-old", ""}, []string{p.ID, p.Email})
			}
		}
	}
}

func TestPeopleRefusals(t *testing.T) {
	member := ann()
	s := newSite(t, member)
	refused(t, s.get(t, "/people?of=all"), http.StatusBadRequest, "of is outside or colleagues")
	refused(t, s.get(t, "/people?of=outside&sort=age"), http.StatusBadRequest, "this list has no order")
	refused(t, s.get(t, "/people?of=outside"), http.StatusNotFound, "this library is not there")
	s.caller.Claims.ExternalFolder = func(string) bool { return false }
	refused(t, s.get(t, "/people?of=colleagues"), http.StatusNotFound, "this library is not there")

	s = newSite(t, boss())
	s.people()
	s.store.Everyone = func(context.Context) ([]Person, error) { return nil, errors.New("secret") }
	refused(t, s.get(t, "/people?of=outside"), http.StatusInternalServerError, "could not be read")
}

// text is a condition as it is asked, with its values.
func text(t *testing.T, cond sq.Sqlizer) (query string, args []any) {
	t.Helper()
	query, args, err := cond.ToSql()
	require.NoError(t, err)
	return query, args
}

// Each place holds what its name says, and Trash is no library to anybody.
func TestPlaces(t *testing.T) {
	member, admin := ann(), boss()
	outside := ann()
	outside.Outside, outside.Claims.ExternalFolder = []string{"u-gus"}, func(id string) bool { return id == "u-gus" }
	for _, tc := range []struct {
		name    string
		caller  Caller
		place   Place
		has     string
		lacks   string
		refused bool
	}{
		{"mine", member, Place{Library: Mine}, "{\"u-ann\",\"ann@example.com\"}", "analyst", false},
		{"shared", member, Place{Library: SharedWith}, "ps.shared_with_user_id = ?", "scope", false},
		{"global", member, Place{Library: Global}, "[global]", "u-ann", false},
		{"projects", member, Place{Library: Projects}, "[project]", "", false},
		{"a persona of theirs", member, Place{Library: "persona:analyst"}, "{\"analyst\"}", "u-ann", false},
		{"outside", outside, Place{Library: Outside}, "{\"u-gus\"}", "u-ann", false},
		{"nobody from outside", member, Place{Library: Outside}, "(1=0)", "", false},
		{"colleagues", admin, Place{Library: Colleagues}, "NOT ", "", false},
		{"a folder with what is below it", member, Place{Library: Mine, Path: "a"}, "starts_with", "", false},
		{"a folder alone", member, Place{Library: Mine, Path: "a", Direct: true}, "resources.path = ?", "starts_with", false},
		{"another persona", member, Place{Library: "persona:finance"}, "", "", true},
		{"colleagues for a member", member, Place{Library: Colleagues}, "", "", true},
		{"no such kind", admin, Place{Library: "planet:mars"}, "", "", true},
		{"global by a name", admin, Place{Library: "global:x"}, "", "", true},
		{"no name", admin, Place{Library: "persona:"}, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cond, err := tc.caller.at(t.Context(), nil, tc.place, files)
			if tc.refused {
				require.ErrorIs(t, err, ErrNoLibrary)
				return
			}
			require.NoError(t, err)
			query, args := text(t, cond)
			var all strings.Builder
			_, _ = all.WriteString(query)
			for _, a := range args {
				_, _ = all.WriteString(" " + shownArg(a))
			}
			assert.Contains(t, all.String(), tc.has)
			if tc.lacks != "" {
				assert.NotContains(t, all.String(), tc.lacks)
			}
		})
	}
	assert.False(t, admin.opens(resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: libscope.Trash}))
	query, args := text(t, admin.libraries(files))
	assert.Contains(t, query, "NOT (")
	assert.Equal(t, []any{libscope.Trash}, args)
}

func shownArg(a any) string {
	if v, ok := a.(driver.Valuer); ok {
		a, _ = v.Value()
	}
	return fmt.Sprintf("[%v]", a)
}
