package projecthttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/project/projecttest"
)

// askedSecrets records what it was asked and answers with it.
type askedSecrets struct{ sub []bool }

func (s *askedSecrets) Of(_ context.Context, _ project.Actor, id string, sub bool) (*projectsecret.View, error) {
	if id != "prj" {
		return nil, project.ErrNotFound
	}
	s.sub = append(s.sub, sub)
	return &projectsecret.View{Named: []projectsecret.Secret{}, Hidden: 3}, nil
}

func (s *askedSecrets) Counts(_ context.Context, _ project.Actor, sub bool) (map[string]int, error) {
	s.sub = append(s.sub, sub)
	return map[string]int{"prj": 5}, nil
}

func (*askedSecrets) ProjectsOf(_ context.Context, _ project.Actor, names []string) (map[string][]project.Ref, error) {
	return map[string][]project.Ref{names[0]: {{ID: "prj", Name: "Acme"}}}, nil
}

// TestSecretRoutes (#3158): a project's secrets on their own route, and the
// Project filter's questions about secrets answered to an administrator and
// refused to anyone else.
func TestSecretRoutes(t *testing.T) {
	asked := &askedSecrets{}
	api := &API{
		Service: &project.Service{Repo: projecttest.New()}, Secrets: asked,
		Actor: func(r *http.Request) (project.Actor, bool) {
			who := r.Header.Get("X-Who")
			return project.Actor{Email: who, Admin: who == "admin@example.com"}, who != ""
		},
	}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	h := harness{t, srv}

	code, out := h.do("priya@example.com", "GET", "/api/v1/portal/projects/prj/secrets", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{"named": []any{}, "hidden": 3.0}, out)
	code, _ = h.do("priya@example.com", "GET", "/api/v1/portal/projects/prj/secrets?include_sub_projects=true", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []bool{false, true}, asked.sub)
	code, _ = h.do("priya@example.com", "GET", "/api/v1/portal/projects/other/secrets", nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _ = h.do("", "GET", "/api/v1/portal/projects/prj/secrets", nil)
	assert.Equal(t, http.StatusUnauthorized, code)

	code, out = h.do("admin@example.com", "GET", "/api/v1/portal/project-counts?kind=secret&sub=0", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{"counts": map[string]any{"prj": 5.0}}, out)
	assert.Equal(t, []bool{false, true, false}, asked.sub)
	code, out = h.do("admin@example.com", "GET", "/api/v1/portal/item-projects?kind=secret&items=mail-token", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, map[string]any{"items": map[string]any{"mail-token": []any{map[string]any{"id": "prj", "name": "Acme"}}}}, out)
	for _, path := range []string{"project-counts?kind=secret", "item-projects?kind=secret&items=mail-token", "item-projects?kind=secret&item=mail-token"} {
		code, _ = h.do("priya@example.com", "GET", "/api/v1/portal/"+path, nil)
		assert.Equal(t, http.StatusForbidden, code, path)
	}
}
