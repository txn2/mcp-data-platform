package attributehttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
	"github.com/txn2/mcp-data-platform/internal/project/work"
)

// oneProject is a deployment with one project, prj_a, and nothing linked to it.
type oneProject struct{ project.Repo }

func (oneProject) All(context.Context) ([]project.Project, error) {
	return []project.Project{{ID: "prj_a", Name: "Acme website", Status: project.StatusActive}}, nil
}

func (r oneProject) Visible(ctx context.Context, email string, _ []string) ([]project.Project, error) {
	if email == "stranger@example.com" {
		return nil, nil
	}
	return r.All(ctx)
}

func (oneProject) Members(context.Context, []string) (map[string][]project.Member, error) {
	return map[string][]project.Member{"prj_a": {
		{Email: "lead@example.com", Role: project.RoleLead},
		{Email: "member@example.com", Role: project.RoleMember},
		{Email: "viewer@example.com", Role: project.RoleViewer},
	}}, nil
}

func (oneProject) Get(_ context.Context, id string) (*project.Project, error) {
	if id != "prj_a" {
		return nil, project.ErrNotFound
	}
	return &project.Project{ID: "prj_a", Name: "Acme website"}, nil
}

func (oneProject) Chain(context.Context, string) ([]string, error) { return []string{"prj_a"}, nil }

func (oneProject) Links(context.Context, []string) ([]project.Link, error) {
	return []project.Link{{ProjectID: "prj_a", Kind: "site", ItemID: "acme-web"}}, nil
}

type byRole struct{ svc *project.Service }

func (r byRole) Levels(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string]attribute.Level, error) {
	if kind != attribute.KindProject {
		return map[string]attribute.Level{}, nil
	}
	return r.svc.AttributeLevels(ctx, project.Actor(who), ids)
}

func (r byRole) Every(ctx context.Context, _ string) ([]string, error) { return r.svc.EveryID(ctx) }

type server struct {
	t    *testing.T
	mux  *http.ServeMux
	held *attributetest.Memory
}

func newServer(t *testing.T) server {
	t.Helper()
	svc := &project.Service{Repo: oneProject{}, Items: projecttest.Items{Open: map[string][]string{member: {"site/acme-web"}}}}
	attributes, held := attributetest.Service(t, byRole{svc})
	svc.Attributes = attributes
	api := &API{
		Attributes: attributes, Work: &work.Finder{Projects: svc, Attributes: attributes},
		Actor: func(r *http.Request) (project.Actor, bool) {
			who := r.Header.Get("X-Who")
			return project.Actor{Email: who}, who != ""
		},
		Author: func(*http.Request) string { return "admin@example.com" },
	}
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	api.Register(mux, pass, pass)
	return server{t: t, mux: mux, held: held}
}

// do sends one request as who and answers its status and body.
func (s server) do(who, method, path, body string) (code int, answer string) {
	s.t.Helper()
	req := httptest.NewRequestWithContext(s.t.Context(), method, path, bytes.NewReader([]byte(body)))
	req.Header.Set("X-Who", who)
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func (s server) read(who, method, path, body string, v any) {
	s.t.Helper()
	code, text := s.do(who, method, path, body)
	require.Equal(s.t, http.StatusOK, code, text)
	require.NoError(s.t, json.Unmarshal([]byte(text), v), text)
}

const (
	lead, member, viewer, stranger = "lead@example.com", "member@example.com", "viewer@example.com", "stranger@example.com"
	item                           = portal + "item-attributes?kind=project&id=prj_a"
)

func filled(t *testing.T) server {
	t.Helper()
	s := newServer(t)
	code, text := s.do(lead, http.MethodPatch, item, `{"add_group": "client-project", "attributes": {"client-project": {
		"billing-code": "ACME-2041", "email": "dana@example.com", "rate": "185 USD"}}}`)
	require.Equal(t, http.StatusOK, code, text)
	return s
}

// TestItem: the card a reader, a member and a lead get, and who may change it.
func TestItem(t *testing.T) {
	s := filled(t)
	var card attribute.Card
	s.read(lead, http.MethodGet, item, "", &card)
	assert.True(t, card.CanManage)
	_, text := s.do(member, http.MethodGet, item, "")
	assert.NotRegexp(t, `\b185\b`, text, "a whole number, since the digits also turn up inside a random id")
	assert.NotContains(t, text, `"rate"`)
	code, missing := s.do(stranger, http.MethodGet, portal+"item-attributes?kind=project&id=prj_none", "")
	assert.Equal(t, http.StatusNotFound, code)
	code, hidden := s.do(stranger, http.MethodGet, item, "")
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, missing, hidden, "an item the caller cannot open answers as one that does not exist")

	for _, tc := range []struct {
		who, body string
		want      int
	}{
		{member, `{"attributes": {"client-project": {"billing-code": "ACME-2042"}}}`, http.StatusOK},
		{member, `{"attributes": {"client-project": {"rate": "1 USD"}}}`, http.StatusBadRequest},
		{member, `{"remove_group": "client-project"}`, http.StatusForbidden},
		{viewer, `{"attributes": {"client-project": {"billing-code": "X"}}}`, http.StatusForbidden},
		{stranger, `{"attributes": {"client-project": {"billing-code": "X"}}}`, http.StatusNotFound},
		{lead, `{"remove_group": "client-project", "clear_values": true}`, http.StatusOK},
		{lead, `not json`, http.StatusBadRequest},
		{"", `{}`, http.StatusUnauthorized},
	} {
		code, text := s.do(tc.who, http.MethodPatch, item, tc.body)
		assert.Equal(t, tc.want, code, "%s %s: %s", tc.who, tc.body, text)
	}
}

// TestLists: the columns, the filter and the groups a list reads.
func TestLists(t *testing.T) {
	s := filled(t)
	var values ItemValues
	s.read(member, http.MethodPost, portal+"attribute-values", `{"kind": "project", "ids": ["prj_a", "prj_none"]}`, &values)
	require.Len(t, values.Items, 1)
	assert.Len(t, values.Items["prj_a"][0].Attributes, 2)
	many, err := json.Marshal(ItemsAsked{Kind: "project", IDs: make([]string, maxAsked+1)})
	require.NoError(t, err)
	code, _ := s.do(member, http.MethodPost, portal+"attribute-values", string(many))
	assert.Equal(t, http.StatusBadRequest, code)

	var found Matches
	at := portal + "attribute-matches?kind=site&attr=" + url.QueryEscape("client-project.billing-code:is:acme-2041")
	s.read(member, http.MethodGet, at, "", &found)
	require.Len(t, found.Items["acme-web"], 1)
	assert.Equal(t, "Acme website", found.Items["acme-web"][0].ProjectName)
	assert.Zero(t, found.Hidden)
	code, seen := s.do(viewer, http.MethodGet, at, "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"items": {}, "hidden": 1}`, seen, "a site they cannot open is counted and not named")
	code, seen = s.do(stranger, http.MethodGet, at, "")
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"items": {}, "hidden": 0}`, seen)

	rate := portal + "attribute-matches?kind=project&attr=" + url.QueryEscape("client-project.rate:set:")
	code, text := s.do(member, http.MethodGet, rate, "")
	assert.Equal(t, http.StatusBadRequest, code, text)
	s.read(lead, http.MethodGet, rate, "", &found)

	var groups Groups
	s.read(member, http.MethodGet, portal+"attribute-groups?kind=site", "", &groups)
	assert.Len(t, groups.Groups, 1)
}

// TestWork: everything that holds a value, and the text of one an address
// names by its id, shown only to someone who sees an item holding it.
func TestWork(t *testing.T) {
	s := filled(t)
	var named ValueNamed
	s.read(member, http.MethodPost, portal+"attribute-value-id", `{"attribute": "client-project.email", "value": "dana@example.com"}`, &named)
	require.NotEmpty(t, named.ID)
	at := portal + "attribute-work?attr=" + url.QueryEscape("client-project.email:id:"+named.ID)
	var got WorkAnswer
	s.read(member, http.MethodGet, at, "", &got)
	assert.Equal(t, []Looked{{Attribute: "client-project.email", Label: "Email", Text: "dana@example.com"}}, got.Filters)
	assert.Len(t, got.Items["project"], 1)
	_, text := s.do(stranger, http.MethodGet, at, "")
	assert.NotContains(t, text, "dana")

	for _, bad := range []string{"", "?attr=client-project.email:is:dana@example.com", "?attr=none.x:is:y"} {
		code, _ := s.do(member, http.MethodGet, portal+"attribute-work"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
	var several WorkAnswer
	s.read(lead, http.MethodGet, portal+"attribute-work?sub_projects=false&attr="+url.QueryEscape("client-project.billing-code:contains:2041"), "", &several)
	assert.Empty(t, several.Filters[0].Text, "a filter that can match several values names none")
}

// TestAdmin drives every administrator's route.
func TestAdmin(t *testing.T) {
	s := filled(t)
	var g attribute.Group
	s.read("", http.MethodPost, admin, `{"label": "Equipment", "kinds": ["site"]}`, &g)
	assert.Equal(t, "equipment", g.Key)
	s.read("", http.MethodPut, admin+"/equipment", `{"label": "Kit", "kinds": ["site", "asset"]}`, &g)
	assert.Equal(t, "Kit", g.Label)
	var a attribute.Attribute
	s.read("", http.MethodPost, admin+"/equipment/attributes", `{"label": "Size", "type": "choice", "options": [{"label": "Small"}, {"label": "Large"}]}`, &a)
	s.read("", http.MethodPut, admin+"/equipment/attributes/size", `{"label": "Sizes", "type": "choice", "options": [{"key": "small", "label": "Small"}]}`, &a)
	assert.Len(t, a.Options, 2, "an option left out is kept")
	s.read("", http.MethodPost, admin+"/equipment/attributes/size/merge", `{"from": "large", "into": "small"}`, &a)
	assert.Len(t, a.Options, 1)
	var all Groups
	s.read("", http.MethodPut, admin+"-order", `{"keys": ["equipment", "client-project", "project-details"]}`, &all)
	assert.Equal(t, "equipment", all.Groups[0].Key)
	s.read("", http.MethodPut, admin+"/equipment/attribute-order", `{"keys": ["size"]}`, &all)
	s.read("", http.MethodGet, admin, "", &all)
	assert.Equal(t, 1, *all.Groups[1].Attributes[0].Uses)

	code, text := s.do("", http.MethodPost, admin, `{"label": "client projects", "kinds": ["site"]}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, text, "Client project")
	for _, at := range [][2]string{
		{http.MethodPost, admin},
		{http.MethodPut, admin + "-order"},
		{http.MethodPost, admin + "/equipment/attributes"},
		{http.MethodPut, admin + "/equipment/attribute-order"},
		{http.MethodPost, admin + "/equipment/attributes/size/merge"},
	} {
		code, _ := s.do("", at[0], at[1], "not json")
		assert.Equal(t, http.StatusBadRequest, code, at)
	}
	for _, at := range []string{admin + "-order", admin + "/equipment/attribute-order"} {
		code, _ := s.do("", http.MethodPut, at, `{"keys": ["none"]}`)
		assert.Equal(t, http.StatusBadRequest, code, at)
	}
	for _, at := range []string{"attribute-values", "attribute-value-id"} {
		code, _ := s.do(member, http.MethodPost, portal+at, "not json")
		assert.Equal(t, http.StatusBadRequest, code, at)
	}
}

// TestDeleteGroup: a group nothing uses goes, one a project has is a conflict
// saying how many without what they hold, and one that is not there is 404.
func TestDeleteGroup(t *testing.T) {
	s := filled(t)
	var g attribute.Group
	s.read("", http.MethodPost, admin, `{"label": "Equipment", "kinds": ["site"]}`, &g)
	code, text := s.do("", http.MethodDelete, admin+"/client-project", "")
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, text, "1 item uses it: 1 project has the group")
	assert.NotContains(t, text, "ACME-2041")
	var left Groups
	s.read("", http.MethodDelete, admin+"/equipment", "", &left)
	assert.NotEmpty(t, left.Groups)
	for _, g := range left.Groups {
		assert.NotEqual(t, "equipment", g.Key)
	}
	code, _ = s.do("", http.MethodDelete, admin+"/equipment", "")
	assert.Equal(t, http.StatusNotFound, code)
}

// TestStoreDown: a failure is answered without its detail.
func TestStoreDown(t *testing.T) {
	s := filled(t)
	s.held.Err = errors.New("planted detail")
	code, text := s.do(lead, http.MethodGet, item, "")
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.NotContains(t, text, "planted")
}
