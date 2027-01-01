package discussionwire

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/internal/portal/topics"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

type fakePlatform struct {
	db     *sql.DB
	sweeps []retention.Sweep
}

func (f *fakePlatform) DB() *sql.DB                      { return f.db }
func (*fakePlatform) PersonaRegistry() *persona.Registry { return persona.NewRegistry() }
func (f *fakePlatform) PortalThreadStore() threads.ThreadStore {
	return threads.NewPostgresThreadStore(f.db)
}
func (f *fakePlatform) AddSweeps(s ...retention.Sweep) { f.sweeps = append(f.sweeps, s...) }

// The portal is given the discussions, the upload route where a file of one
// goes, and the retention loop the sweep; without a database there is nothing.
func TestDiscussions(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	reach := threadreach.New(threadreach.Config{Access: access.New(access.Config{})})
	with := Shared{Reach: reach, Scanner: filescan.Config{}}
	pass := func(h http.Handler) http.Handler { return h }
	claims := func(*http.Request) (*resource.Claims, error) { return &resource.Claims{}, nil }

	for name, d := range map[string]*Discussions{"none": nil, "no database": {}} {
		p, deps, files := &fakePlatform{}, portal.Deps{}, resource.Deps{}
		d.Portal(&deps, p, with)
		d.Mount(http.NewServeMux(), pass)
		d.Library(p, &files, claims)
		assert.Nil(t, deps.Discussion, name)
		assert.Nil(t, deps.Topics, name)
		assert.Nil(t, files.Discussion, name)
		assert.Empty(t, p.sweeps, name)
	}

	p, deps, files, d, mux := &fakePlatform{db: db}, portal.Deps{}, resource.Deps{}, &Discussions{}, http.NewServeMux()
	d.Portal(&deps, p, with)
	d.Mount(mux, pass)
	d.Library(p, &files, claims)
	assert.NotNil(t, deps.Discussion)
	assert.NotNil(t, deps.Topics)
	assert.NotNil(t, files.Discussion)
	require.Len(t, p.sweeps, 1)
	assert.Equal(t, "discussion_uploads", p.sweeps[0].Name)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/threads/of-page/files", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "the route is there, and asks who it is")
}

// A topic is a hit that names its project and opens the topic's own page.
func TestTopicHit(t *testing.T) {
	f := topics.Found{ID: "th1", ProjectID: "prj_1", Project: "Website", Title: "Which slate", Excerpt: "The dark one", StartedBy: "ann@example.com"}
	h := topicHit(f, 0, "https://p.example.com/")
	assert.Equal(t, []any{"Which slate\nTopic in Website: The dark one", "open", "https://p.example.com/portal/projects/prj_1/discussions/th1", 1.0}, []any{h.Text, h.Status, h.PortalURL, h.Score})
	f.Excerpt, f.Closed = "", true
	h = topicHit(f, 3, "")
	assert.Equal(t, []any{"Which slate\nTopic in Website", "closed", "", 0.25}, []any{h.Text, h.Status, h.PortalURL, h.Score})
}
