package projecthttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
)

// askedTimeline records what it was asked.
type askedTimeline struct {
	q          timeline.Query
	automation string
}

func (a *askedTimeline) ask(q timeline.Query) error {
	a.q = q
	if q.Project != "prj" {
		return project.ErrNotFound
	}
	return nil
}

func (a *askedTimeline) List(_ context.Context, _ project.Actor, q timeline.Query) (*timeline.Page, error) {
	return &timeline.Page{Entries: []timeline.Entry{}}, a.ask(q)
}

func (a *askedTimeline) Draw(_ context.Context, _ project.Actor, q timeline.Query) (*timeline.Marks, error) {
	return &timeline.Marks{Lanes: []timeline.Lane{}}, a.ask(q)
}

func (a *askedTimeline) Runs(_ context.Context, _ project.Actor, q timeline.Query, automation string) (*timeline.Runs, error) {
	if automation != "" {
		a.automation = automation
	}
	return &timeline.Runs{Runs: []timeline.Run{}}, a.ask(q)
}

func (a *askedTimeline) Choices(_ context.Context, _ project.Actor, q timeline.Query) (*timeline.Choices, error) {
	return &timeline.Choices{People: []string{"dana@example.com"}}, a.ask(q)
}

// TestTimelineRoutes (#3159): each route reads the same query for the signed-in
// caller and answers what the service does.
func TestTimelineRoutes(t *testing.T) {
	asked := &askedTimeline{}
	api := &API{Service: &project.Service{Repo: newMem()}, Timeline: asked, Actor: func(r *http.Request) (project.Actor, bool) {
		who := r.Header.Get("X-Who")
		return project.Actor{Email: who}, who != ""
	}}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	h := harness{t, srv}
	const base, who = "/api/v1/portal/projects/", "priya@example.com"

	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	for route, has := range map[string]string{"": "entries", "/marks": "lanes", "/runs": "runs", "/filters": "people"} {
		code, out := h.do(who, "GET", base+"prj/timeline"+route+
			"?from=2026-12-01&to=2026-12-19&kinds=site,asset&kinds=project&actions=saved&actor=dana@example.com&include_sub_projects=true&limit=5&cursor=here&tz=Europe/Berlin&automation=auto", nil)
		require.Equal(t, http.StatusOK, code, route)
		assert.Contains(t, out, has)
		assert.Equal(t, timeline.Query{
			Project: "prj", Kinds: []string{"site", "asset", "project"}, Actions: []string{"saved"}, Actor: "dana@example.com",
			From: time.Date(2026, 12, 1, 0, 0, 0, 0, berlin), To: time.Date(2026, 12, 20, 0, 0, 0, 0, berlin),
			IncludeSubProjects: true, Limit: 5, Cursor: "here", Zone: berlin,
		}, asked.q, route)

		code, _ = h.do(who, "GET", base+"other/timeline"+route, nil)
		assert.Equal(t, http.StatusNotFound, code)
		code, _ = h.do("", "GET", base+"prj/timeline"+route, nil)
		assert.Equal(t, http.StatusUnauthorized, code)
		code, _ = h.do(who, "GET", base+"prj/timeline"+route+"?tz=Local", nil)
		assert.Equal(t, http.StatusBadRequest, code)
		code, _ = h.do(who, "GET", base+"prj/timeline"+route+"?from=soon", nil)
		assert.Equal(t, http.StatusBadRequest, code)
	}
	assert.Equal(t, "auto", asked.automation)
}
