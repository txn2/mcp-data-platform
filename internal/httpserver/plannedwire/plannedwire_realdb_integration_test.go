//go:build integration

package plannedwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

type caller struct{}

// TestAPersonsTimelineIsOfWhoAsks_RealDB (#3598): the notifications and how far
// is planned are of the person the request is from, and nobody has neither.
func TestAPersonsTimelineIsOfWhoAsks_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	ctx := t.Context()
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"}, Database: platform.DatabaseConfig{DSN: dsn},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	store := projectstore.New(db)
	projects := &project.Service{Repo: store}
	const priya, sam = "priya@example.com", "sam@example.com"
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_a", Name: "Harbor Street", Status: project.StatusActive}, project.Member{Email: priya, Role: project.RoleLead, AddedBy: priya}))
	day := time.Now().UTC().AddDate(0, 0, 9).Format(time.DateOnly)
	for _, q := range []string{
		`INSERT INTO project_dates (id, project_id, name, first_day) VALUES ('d1', 'prj_a', 'Opening day', '` + day + `')`,
		`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES ('priya@example.com', 'share', '{"kind":"asset","item_title":"Returns"}', NOW() - INTERVAL '1 minute', 'inbox'),
			('sam@example.com', 'share', '{"kind":"asset","item_title":"Sales"}', NOW() - INTERVAL '1 minute', 'inbox'), ('sam@example.com', 'share', '{"kind":"asset","item_title":"Costs"}', NOW() - INTERVAL '1 minute', 'inbox')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	plans := New(p, projects, undo.New(db), func(ctx context.Context) (project.Actor, bool) {
		a, ok := ctx.Value(caller{}).(project.Actor)
		return a, ok
	})
	mux := http.NewServeMux()
	plans.Mount(mux, func(h http.Handler) http.Handler { return h })
	assert.NotNil(t, plans.Ahead(&timeline.Service{}).Past.(*timeline.Service).NextDay, "a project's history says how far it is planned")

	offered := func(ctx context.Context) (int, timeline.Offered) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/portal/my-timeline/offered", http.NoBody))
		var out timeline.Offered
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
		return rec.Code, out
	}
	for who, want := range map[string]struct {
		all int
		day string
	}{priya: {1, day}, sam: {2, ""}} {
		status, got := offered(context.WithValue(ctx, caller{}, project.Actor{Email: who}))
		assert.Equal(t, http.StatusOK, status, who)
		assert.Equal(t, want.all, got.All, who)
		assert.Equal(t, want.day, got.PlannedTo, who)
	}
	status, got := offered(ctx)
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.Zero(t, got.All)
}
