package insightpageshttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// recordingPages answers one insight and records who each read was made as.
type recordingPages struct {
	review *knowledge.CandidateReview
	err    error
	asked  []string
	users  []*access.User
}

func (p *recordingPages) InsightPages(ctx context.Context, id string) (*knowledge.CandidateReview, error) {
	p.asked = append(p.asked, id)
	p.users = append(p.users, access.GetUser(ctx))
	return p.review, p.err
}

// asAdmin is the admin API's authentication, with u as its caller.
func asAdmin(u *admin.User) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(admin.ContextWithUser(r.Context(), u)))
		})
	}
}

func get(mux *http.ServeMux) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/knowledge/insights/i1/candidate-pages", http.NoBody))
	return rec
}

// TestServe_ReadsAsTheCaller: the pages are read as the admin API's caller,
// which is what the page store narrows project and vendor pages by.
func TestServe_ReadsAsTheCaller(t *testing.T) {
	pages := &recordingPages{review: &knowledge.CandidateReview{
		Pages:    map[string][]knowledge.CandidatePage{"i1": {{ID: "p", Title: "Refunds", Version: 7, Section: "s1"}}},
		Sections: []knowledge.PageSection{{Key: "s1", PageID: "p", Heading: "## Period", Text: "## Period\n14 days."}},
	}}
	mux := http.NewServeMux()
	Register(mux, pages, asAdmin(&admin.User{UserID: "u1", Email: "admin@example.com", Roles: []string{"admin"}}))
	rec := get(mux)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"heading":"## Period"`)
	assert.Contains(t, rec.Body.String(), `"version":7`)
	assert.Equal(t, []string{"i1"}, pages.asked)
	require.Len(t, pages.users, 1)
	require.NotNil(t, pages.users[0], "a read with no caller would be shown every project's pages")
	assert.Equal(t, access.User{UserID: "u1", Email: "admin@example.com", Roles: []string{"admin"}}, *pages.users[0])
}

// TestServe_Refusals: no caller reads nothing, and an insight that is missing
// or cannot be read is 404.
func TestServe_Refusals(t *testing.T) {
	pages := &recordingPages{}
	mux := http.NewServeMux()
	Register(mux, pages, asAdmin(nil))
	assert.Equal(t, http.StatusUnauthorized, get(mux).Code)
	assert.Empty(t, pages.asked)

	for _, p := range []*recordingPages{{}, {err: errors.New("no such row")}} {
		mux = http.NewServeMux()
		Register(mux, p, asAdmin(&admin.User{UserID: "u1"}))
		rec := get(mux)
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.NotContains(t, rec.Body.String(), "no such row")
	}
}

// TestServe_NoPagesIsAnEmptyList, never null.
func TestServe_NoPagesIsAnEmptyList(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, &recordingPages{review: &knowledge.CandidateReview{Pages: map[string][]knowledge.CandidatePage{"i1": {}}, Sections: []knowledge.PageSection{}}}, asAdmin(&admin.User{UserID: "u1"}))
	assert.JSONEq(t, `{"candidate_pages": [], "sections": []}`, get(mux).Body.String())
}

// TestMount: the route is served by the registered knowledge toolkit, and not
// at all without one or without the admin API.
func TestMount(t *testing.T) {
	assert.Nil(t, find(nil))
	reg := registry.NewRegistry()
	assert.Nil(t, find(reg))
	tk, err := knowledge.New("platform", nil)
	require.NoError(t, err)
	require.NoError(t, reg.Register(tk))
	assert.NotNil(t, find(reg))

	mux := http.NewServeMux()
	Mount(mux, &platform.Platform{}, asAdmin(&admin.User{UserID: "u1"}))
	Register(mux, &recordingPages{}, nil)
	assert.Equal(t, http.StatusNotFound, get(mux).Code)
}
