package worksearch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

var at = time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)

type fakeProjects struct{}

func (fakeProjects) List(context.Context, project.Actor, project.ListFilter) ([]project.Summary, error) {
	return []project.Summary{{ID: "prj_1", Name: "Acme website", Role: project.RoleViewer}}, nil
}

const (
	qEpics = `SELECT w\.page_id, w\.project_id, pr\.name, pr\.work_key, w\.number, pg\.title`
	qItems = `SELECT w\.page_id, w\.project_id, pr\.name, pr\.work_key, w\.number, COALESCE\(w\.epic_id`
)

func epics(n int) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{
		"page_id", "project_id", "name", "work_key", "number", "title", "body", "version", "perpetual", "sub", "status", "owner", "start", "due",
		"created_by", "created_at", "updated_at", "total", "open", "closed", "lately", "late", "blocked",
	})
	for range n {
		r.AddRow("kp_s", "prj_1", "Acme website", "WEB", 1, "Survey launch", "", 1, false, "", "ato_epic_open", "dana@example.com", "", "", "d", at, at, 1, 1, 0, 0, 0, 0)
	}
	return r
}

func items(state string, archivedAt any) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "start", "due", "reason", "blocked_by", "outcome", "rank",
		"archived_at", "archived_by",
	}).AddRow("kp_a", "prj_1", "Acme website", "WEB", 2, "kp_e", 1, "Ongoing work", "Send the survey", "", 1, "d", at, at,
		"ato_work_"+state, at, "sam@example.com", "", "", "", "", "", 1.0, archivedAt, "")
}

func searcher(t *testing.T) (*Searcher, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &Searcher{
		Service: &workitem.Service{DB: db, Projects: fakeProjects{}}, PortalBase: "https://portal.example.com",
		Actor: func(c knowledge.Caller) project.Actor { return project.Actor{Email: c.Email} },
	}, mock
}

func TestSearchAnswersOnlyWhenNamed(t *testing.T) {
	s, mock := searcher(t)
	ctx := context.Background()
	assert.Equal(t, knowledge.SourceWork, s.Name())
	assert.Equal(t, knowledge.ScopePerUser, s.Scope())
	hits, err := s.Search(ctx, knowledge.Query{Intent: "survey"})
	require.NoError(t, err)
	assert.Empty(t, hits, "a plain search leaves work out")

	mock.ExpectQuery(qEpics).WillReturnRows(epics(1))
	mock.ExpectQuery(qItems).WillReturnRows(items("todo", nil))
	hits, err = s.Search(ctx, knowledge.Query{Intent: "survey", Sources: []string{" Work "}})
	require.NoError(t, err)
	require.Len(t, hits, 2)
	assert.Equal(t, "Epic WEB-1 Survey launch (open, dana@example.com) in Acme website", hits[0].Text)
	assert.Equal(t, "WEB-2 Send the survey (todo, sam@example.com) in Ongoing work, Acme website", hits[1].Text)
	assert.Equal(t, "https://portal.example.com/portal/projects/prj_1/work/WEB-2", hits[1].PortalURL)
	assert.False(t, hits[1].Archived)

	mock.ExpectQuery(qEpics).WillReturnRows(epics(1))
	mock.ExpectQuery(qItems).WillReturnRows(items("todo", nil))
	hits, err = s.Search(ctx, knowledge.Query{Intent: "WEB-2", Sources: []string{"work"}, Limit: 1})
	require.NoError(t, err)
	assert.Len(t, hits, 1, "the limit bounds epics and items together")

	down := errors.New("db down")
	mock.ExpectQuery(qEpics).WillReturnError(down)
	_, err = s.Search(ctx, knowledge.Query{Intent: "survey", Sources: []string{"work"}, Limit: 500})
	require.ErrorIs(t, err, down)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestAnArchivedItemIsMarked: a search that asks for archived work marks each
// archived item, in the hit and in its text.
func TestAnArchivedItemIsMarked(t *testing.T) {
	s, mock := searcher(t)
	mock.ExpectQuery(qEpics).WillReturnRows(epics(0))
	mock.ExpectQuery(qItems).WillReturnRows(items("closed", at))
	hits, err := s.Search(context.Background(), knowledge.Query{Intent: "survey", Sources: []string{"work"}, Archived: true})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.True(t, hits[0].Archived)
	assert.Equal(t, "closed", hits[0].Status)
	assert.Contains(t, hits[0].Text, "(closed, archived, sam@example.com)")
}

func TestPortalURLs(t *testing.T) {
	it := &workitem.Item{Project: "prj_1", Reference: "WEB-4"}
	WithPortalURLs("https://portal.example.com/", it)
	assert.Equal(t, "https://portal.example.com/portal/projects/prj_1/work/WEB-4", it.PortalURL)
	b := &workitem.Board{Items: []workitem.Item{{Project: "prj_1", Reference: "WEB-5"}}, Epics: []workitem.Epic{{Project: "prj_1", Reference: "WEB-1"}}}
	WithPortalURLs("https://p", b)
	assert.NotEmpty(t, b.Items[0].PortalURL)
	assert.NotEmpty(t, b.Epics[0].PortalURL)
	e := &workitem.Epic{Project: "p", Reference: "W-1"}
	WithPortalURLs("https://p", e)
	assert.NotEmpty(t, e.PortalURL)
	st := &workitem.Standing{Late: []workitem.Item{{Project: "p", Reference: "W-2"}}, Epics: []workitem.Epic{{Project: "p", Reference: "W-1"}}}
	WithPortalURLs("https://p", st)
	assert.NotEmpty(t, st.Late[0].PortalURL)
	mine := &workitem.MyWork{Groups: []workitem.WorkGroup{{Items: []workitem.Item{{Project: "p", Reference: "W-3"}}}}}
	WithPortalURLs("https://p", mine)
	assert.NotEmpty(t, mine.Groups[0].Items[0].PortalURL)
	list := []workitem.Epic{{Project: "p", Reference: "W-1"}}
	WithPortalURLs("https://p", list)
	assert.NotEmpty(t, list[0].PortalURL)
	items := []workitem.Item{{Project: "p", Reference: "W-1"}}
	WithPortalURLs("", items)
	assert.Empty(t, items[0].PortalURL, "no portal address sets none")
	WithPortalURLs("https://p", items)
	assert.NotEmpty(t, items[0].PortalURL)
	for _, v := range []any{(*workitem.Item)(nil), (*workitem.Epic)(nil), (*workitem.Board)(nil), (*workitem.Standing)(nil), (*workitem.MyWork)(nil)} {
		assert.NotPanics(t, func() { WithPortalURLs("https://p", v) })
	}
}
