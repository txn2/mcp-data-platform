package accesshttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/siteshare"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// teams shares the shop with the project Spring sale once it is granted.
type teams struct{ *sitetest.Store }

func (s *teams) Grant(_ context.Context, _ sitesvc.Actor, _ string, r siteteam.GrantRequest) (*siteteam.Grant, error) {
	s.TeamList = []teamgrant.Grant{{ProjectID: r.Project, Level: r.Level, Environments: r.Environments}}
	return &siteteam.Grant{}, nil
}

func (s *teams) Revoke(context.Context, sitesvc.Actor, string, string) error {
	s.TeamList = nil
	return nil
}

func (s *teams) List(context.Context, sitesvc.Actor, string) ([]siteteam.Grant, error) {
	out := make([]siteteam.Grant, 0, len(s.TeamList))
	for _, g := range s.TeamList {
		out = append(out, siteteam.Grant{Grant: g, ProjectName: "Spring sale"})
	}
	return out, nil
}

func (*teams) Stands(context.Context, string) (func(string, []string, bool) teamgrant.Standing, error) {
	return func(email string, _ []string, _ bool) teamgrant.Standing {
		if email != sitetest.Joe.Email {
			return teamgrant.Standing{}
		}
		return teamgrant.Standing{ByEmail: true, Role: "member"}
	}, nil
}

func newWorld() *sitetest.World {
	w := sitetest.New()
	tm := &teams{w.Store}
	open := &siteopeners.Service{Store: w.Store, Teams: tm, Admin: func(string) bool { return false }, People: func(context.Context) ([]roster.Person, error) {
		return []roster.Person{{Email: sitetest.Jane.Email, Name: "Jane Doe", Personas: []string{"analyst"}}, {Email: sitetest.Joe.Email, Name: "Joe", Personas: []string{"analyst"}}}, nil
	}}
	Register(w.Mux, Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Openers: open,
		Share: &siteshare.Service{Sites: w.Service, Teams: tm, Openers: open},
		Undo:  &siteundo.Service{Ops: w.Ops, Store: w.Store, Teams: tm, Keep: func(context.Context, undo.Step) (*undo.Ticket, error) { return &undo.Ticket{ID: "undo_1"}, nil }},
	})
	return w
}

func TestAccess(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	do := func(method, path string, body any) (int, string) {
		return w.Do(ctx, sitetest.Jane, method, "/access"+path, body)
	}
	assert.Empty(t, w.Refuses(ctx, "GET /access/list", "GET /access/person?email=a@example.com", "GET /access/team?project=p", "GET /access/without", "POST /access/share", "POST /access/change", "POST /access/remove"))

	status, body := do(http.MethodPost, "/share", siteshare.Request{Project: "prj_a", Level: site.LevelView, Environments: []string{"dev"}})
	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, body, `"undo_1"`)
	status, body = do(http.MethodPost, "/change", siteshare.Change{Persona: "supplier", Level: site.LevelView, Environments: []string{"dev"}})
	require.Equal(t, http.StatusOK, status, body)
	var changed Changed
	require.NoError(t, json.Unmarshal([]byte(body), &changed))
	assert.Equal(t, "supplier", changed.Item.Persona)
	for _, in := range []siteshare.Change{{Organization: true, Environments: []string{"dev"}}, {Email: sitetest.Vi.Email, Level: site.LevelView, Environments: []string{"dev"}}, {Project: "prj_a", Level: site.LevelView, Environments: []string{"stage"}}} {
		_, body = do(http.MethodPost, "/change", in)
		assert.Contains(t, body, `"item"`)
	}

	for query, want := range map[string]int{"": 6, "?f.level=manage": 2, "?f.environment=stage": 3, "?f.state=not_signed_in": 2, "?q=spring": 1, "?sort=name": 6} {
		_, body = do(http.MethodGet, "/list"+query, nil)
		var list List
		require.NoError(t, json.Unmarshal([]byte(body), &list))
		assert.Equal(t, want, list.Total, query)
	}
	_, body = do(http.MethodGet, "/team?project=prj_a", nil)
	assert.Contains(t, body, `"total":1`)
	_, body = do(http.MethodGet, "/without?kind=persona&id=supplier", nil)
	assert.Contains(t, body, `"lose":0`)
	_, body = do(http.MethodGet, "/person?email=joe@example.com", nil)
	assert.Contains(t, body, `"team"`)

	_, body = do(http.MethodPost, "/remove", siteshare.Change{Persona: "supplier"})
	assert.NotContains(t, body, `"item"`)
	for path, want := range map[string]int{
		"/list?sort=none": http.StatusBadRequest, "/person?email=joe": http.StatusUnprocessableEntity, "/team?project=none": http.StatusNotFound, "/without?kind=persona&id=none": http.StatusNotFound,
	} {
		status, _ = do(http.MethodGet, path, nil)
		assert.Equal(t, want, status, path)
	}
	for _, path := range []string{"/share", "/change", "/remove"} {
		status, _ = do(http.MethodPost, path, "{")
		assert.Equal(t, http.StatusBadRequest, status)
		status, _ = do(http.MethodPost, path, "{}")
		assert.Equal(t, http.StatusUnprocessableEntity, status, path)
	}
	w.Store.Err = errors.New("down")
	status, _ = do(http.MethodGet, "/list", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
}
