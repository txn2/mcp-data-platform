package projecthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
)

// byRole is the project rule attributes follow.
type byRole struct{ svc *project.Service }

func (r byRole) Levels(ctx context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	return r.svc.AttributeLevels(ctx, project.Actor(who), ids)
}

func (r byRole) Every(ctx context.Context, _ string) ([]string, error) { return r.svc.EveryID(ctx) }

// server mounts the routes for whoever the X-Who header names.
func server(t *testing.T) *httptest.Server {
	t.Helper()
	svc, _ := projecttest.Service(map[string][]string{"priya@example.com": {"site/acme-web"}})
	svc.Attributes, _ = attributetest.Service(t, byRole{svc})
	api := &API{
		Service: svc,
		Actor: func(r *http.Request) (project.Actor, bool) {
			who := r.Header.Get("X-Who")
			return project.Actor{Email: who, Admin: who == "admin@example.com"}, who != ""
		},
		External: func(_ *http.Request, email string) bool { return strings.HasSuffix(email, "@client.example") },
	}
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	api.Register(mux, pass)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// harness sends requests to one test server.
type harness struct {
	t   *testing.T
	srv *httptest.Server
}

// do sends one request as who ("" for nobody signed in).
func (h harness) do(who, method, path string, body any) (code int, out map[string]any) {
	t, srv := h.t, h.srv
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(t.Context(), method, srv.URL+path, rd)
	if who != "" {
		req.Header.Set("X-Who", who)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close() //nolint:errcheck // test cleanup
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestRoutes(t *testing.T) {
	srv := server(t)
	h := harness{t: t, srv: srv}
	const priya = "priya@example.com"
	code, _ := h.do("", http.MethodGet, base, nil)
	assert.Equal(t, http.StatusUnauthorized, code)

	code, p := h.do(priya, http.MethodPost, base, CreateRequest{
		Name: "Acme website", AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"billing-code": "ACME-2041"}}`),
	})
	require.Equal(t, http.StatusCreated, code)
	id, _ := p["id"].(string)
	_, parent := h.do(priya, http.MethodPost, base, CreateRequest{Name: "Acme"})
	pid, _ := parent["id"].(string)

	code, _ = h.do(priya, http.MethodPost, base, map[string]any{"name": 7})
	assert.Equal(t, http.StatusBadRequest, code, "a body that is not the route's JSON")

	desc := "booking"
	cases := []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPatch, base + "/" + id, PatchRequest{Description: &desc}, http.StatusOK},
		{http.MethodPut, base + "/" + id + "/members", MemberRequest{Email: "sam@example.com", Role: "viewer"}, http.StatusOK},
		{http.MethodPut, base + "/" + id + "/members", MemberRequest{Email: "dana@client.example"}, http.StatusBadRequest},
		{http.MethodPost, base + "/" + id + "/links", LinkRequest{Kind: "site", Item: "acme-web"}, http.StatusNoContent},
		{http.MethodPost, base + "/" + id + "/relations", RelateRequest{Other: pid, Label: "same client"}, http.StatusNoContent},
		{http.MethodPost, base + "/" + id + "/knowledge", PageRequest{Title: "Requirements"}, http.StatusCreated},
		{http.MethodGet, base + "?q=web", nil, http.StatusOK},
		{http.MethodGet, base + "/" + id + "/items?kind=site", nil, http.StatusOK},
		{http.MethodGet, base + "/" + id + "/knowledge", nil, http.StatusOK},
		{http.MethodPost, base, CreateRequest{Name: "X", Attributes: json.RawMessage(`{"client-project": {"billing-code": "A"}}`)}, http.StatusBadRequest},
		{http.MethodGet, "/api/v1/portal/item-projects?kind=site&item=acme-web", nil, http.StatusOK},
		{http.MethodDelete, base + "/" + id + "/relations/" + pid, nil, http.StatusNoContent},
		{http.MethodDelete, base + "/" + id + "/links?kind=site&item=acme-web", nil, http.StatusNoContent},
		{http.MethodDelete, base + "/" + id + "/links?kind=site&item=acme-web", nil, http.StatusBadRequest},
		{http.MethodDelete, base + "/" + id + "/members?email=sam@example.com", nil, http.StatusNoContent},
		{http.MethodGet, base + "/prj_missing", nil, http.StatusNotFound},
	}
	for _, c := range cases {
		code, body := h.do(priya, c.method, c.path, c.body)
		assert.Equal(t, c.want, code, "%s %s: %v", c.method, c.path, body)
	}

	code, v := h.do(priya, http.MethodGet, base+"/"+id, nil)
	require.Equal(t, http.StatusOK, code)
	brief, _ := v["brief_page_id"].(string)
	code, page := h.do(priya, http.MethodGet, base+"/"+id+"/knowledge/"+brief, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, fmt.Sprintf("About %s", v["name"]), page["title"])

	_, _ = h.do(priya, http.MethodPut, base+"/"+id+"/members", MemberRequest{Email: "sam@example.com", Role: "viewer"})
	code, _ = h.do("sam@example.com", http.MethodDelete, base+"/"+id, nil)
	assert.Equal(t, http.StatusForbidden, code, "a Viewer deletes nothing")

	code, _ = h.do(priya, http.MethodDelete, base+"/"+id, nil)
	assert.Equal(t, http.StatusNoContent, code)
}

// TestEveryRouteRefusesNobodyAndAMalformedBody: a request with no signed-in
// person is refused before anything is read, and a body that is not JSON is
// refused before anything changes.
func TestEveryRouteRefusesNobodyAndAMalformedBody(t *testing.T) {
	srv := server(t)
	routes := []struct {
		method, path string
		body         bool
	}{
		{http.MethodGet, base, false},
		{http.MethodPost, base, true},
		{http.MethodGet, base + "/prj_x", false},
		{http.MethodPatch, base + "/prj_x", true},
		{http.MethodDelete, base + "/prj_x", false},
		{http.MethodPut, base + "/prj_x/members", true},
		{http.MethodDelete, base + "/prj_x/members?email=a@example.com", false},
		{http.MethodGet, base + "/prj_x/items", false},
		{http.MethodPost, base + "/prj_x/links", true},
		{http.MethodDelete, base + "/prj_x/links?kind=asset&item=a1", false},
		{http.MethodPost, base + "/prj_x/relations", true},
		{http.MethodDelete, base + "/prj_x/relations/prj_y", false},
		{http.MethodGet, base + "/prj_x/knowledge", false},
		{http.MethodPost, base + "/prj_x/knowledge", true},
		{http.MethodGet, base + "/prj_x/knowledge/page_1", false},
		{http.MethodGet, "/api/v1/portal/item-projects?kind=asset&item=a1", false},
		{http.MethodGet, "/api/v1/portal/project-counts?kind=asset", false},
	}
	for _, rt := range routes {
		req, err := http.NewRequestWithContext(t.Context(), rt.method, srv.URL+rt.path, strings.NewReader("{}"))
		require.NoError(t, err)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = res.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, res.StatusCode, "%s %s with nobody signed in", rt.method, rt.path)
		if !rt.body {
			continue
		}
		req, err = http.NewRequestWithContext(t.Context(), rt.method, srv.URL+rt.path, strings.NewReader("{not json"))
		require.NoError(t, err)
		req.Header.Set("X-Who", "priya@example.com")
		res, err = http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = res.Body.Close()
		assert.Equal(t, http.StatusBadRequest, res.StatusCode, "%s %s with a malformed body", rt.method, rt.path)
	}
}

// TestSeveralItemsAreLinkedAndTakenOut (#3317): each is checked on its own, one
// refused does not keep the others out, and the same call takes them out again.
func TestSeveralItemsAreLinkedAndTakenOut(t *testing.T) {
	h := harness{t: t, srv: server(t)}
	const priya = "priya@example.com"
	_, made := h.do(priya, http.MethodPost, base, CreateRequest{Name: "Acme"})
	id, _ := made["id"].(string)
	items := []project.LinkItem{{Kind: "site", Item: "acme-web"}, {Kind: "site", Item: "not-mine"}}
	for _, unlink := range []bool{false, true} {
		code, out := h.do(priya, http.MethodPost, base+"/"+id+"/links", LinkRequest{Items: items, Unlink: unlink})
		require.Equal(t, http.StatusOK, code, out)
		assert.Len(t, out["applied"], 1)
		assert.Len(t, out["skipped"], 1)
		_, held := h.do(priya, http.MethodGet, base+"/"+id+"/items?kind=site", nil)
		sites, _ := held["items"].(map[string]any)["site"].([]any)
		assert.Len(t, sites, map[bool]int{false: 1, true: 0}[unlink])
	}
	code, _ := h.do("other@example.com", http.MethodPost, base+"/"+id+"/links", LinkRequest{Items: items})
	assert.Equal(t, http.StatusNotFound, code)
}

// TestSubProjectItemsAndConnections holds #2987 and #2988's routes: items
// with include_sub_projects are labeled by project, and the connections a
// caller can link are listed ([] with no lister).
func TestSubProjectItemsAndConnections(t *testing.T) {
	srv := server(t)
	h := harness{t: t, srv: srv}
	const priya = "priya@example.com"
	_, parent := h.do(priya, http.MethodPost, base, CreateRequest{Name: "Acme"})
	pid, _ := parent["id"].(string)
	_, child := h.do(priya, http.MethodPost, base, CreateRequest{Name: "Acme website", Parent: pid})
	cid, _ := child["id"].(string)
	code, _ := h.do(priya, http.MethodPost, base+"/"+cid+"/links", LinkRequest{Kind: "site", Item: "acme-web"})
	require.Equal(t, http.StatusNoContent, code)

	code, out := h.do(priya, http.MethodGet, base+"/"+pid+"/items?include_sub_projects=true", nil)
	require.Equal(t, http.StatusOK, code)
	sites, _ := out["items"].(map[string]any)["site"].([]any)
	require.Len(t, sites, 1)
	first, _ := sites[0].(map[string]any)
	assert.Equal(t, "Acme website", first["project_name"])

	code, out = h.do(priya, http.MethodGet, "/api/v1/portal/item-projects?kind=site&items=acme-web,none", nil)
	require.Equal(t, http.StatusOK, code)
	byItem, _ := out["items"].(map[string]any)
	assert.Len(t, byItem["acme-web"], 1)
	assert.Equal(t, []any{}, byItem["none"])

	// #2990: the Project filter's counts, sub-projects' items included
	// unless sub=0.
	code, out = h.do(priya, http.MethodGet, "/api/v1/portal/project-counts?kind=site", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{pid: float64(1), cid: float64(1)}, out["counts"])
	code, out = h.do(priya, http.MethodGet, "/api/v1/portal/project-counts?kind=site&sub=0", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{pid: float64(0), cid: float64(1)}, out["counts"])
	code, _ = h.do(priya, http.MethodGet, "/api/v1/portal/project-counts?kind=spreadsheet", nil)
	assert.Equal(t, http.StatusBadRequest, code)

	code, out = h.do(priya, http.MethodGet, "/api/v1/portal/project-connections", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{}, out["connections"])
	code, _ = h.do("", http.MethodGet, "/api/v1/portal/project-connections", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
}
