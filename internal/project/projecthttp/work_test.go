package projecthttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

// teams is the projects each person opens, with their role.
type teams map[string][]project.Summary

func (t teams) List(_ context.Context, a project.Actor, _ project.ListFilter) ([]project.Summary, error) {
	return t[a.Email], nil
}

func member(id, role string) project.Summary {
	return project.Summary{ID: id, Name: "Acme website", Role: role}
}

var at = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

func workServer(t *testing.T) (harness, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	api := &API{
		Actor: func(r *http.Request) (project.Actor, bool) {
			who := r.Header.Get("X-Who")
			return project.Actor{Email: who}, who != ""
		},
		Work: &workitem.Service{DB: db, Now: func() time.Time { return at }, Projects: teams{
			"lead@example.com":   {member("prj_1", project.RoleLead), member("prj_2", project.RoleLead)},
			"member@example.com": {member("prj_1", project.RoleMember)},
			"viewer@example.com": {member("prj_1", project.RoleViewer)},
		}},
	}
	mux := http.NewServeMux()
	api.Register(mux, func(h http.Handler) http.Handler { return h })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return harness{t: t, srv: srv}, mock
}

func locate(rows ...[3]string) *sqlmock.Rows {
	r := sqlmock.NewRows([]string{"page_id", "kind", "project_id", "name", "work_key", "number", "title"})
	for i, x := range rows {
		r.AddRow(x[0], x[1], x[2], "Acme website", "WEB", i+1, "A title")
	}
	return r
}

func epics(status string, perpetual bool, open int) *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"page_id", "project_id", "name", "work_key", "number", "title", "body", "version", "perpetual", "sub", "status", "owner", "start", "due",
		"created_by", "created_at", "updated_at", "total", "open", "closed", "lately", "late", "blocked",
	}).
		AddRow("kp_e", "prj_1", "Acme website", "WEB", 1, "Survey", "", 1, perpetual, "", "ato_epic_"+status, "", "", "", "d", at, at, open, open, 0, 0, 0, 0)
}

func items() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"page_id", "project_id", "name", "work_key", "number", "epic_id", "epic_number", "epic_title", "title", "body", "version",
		"created_by", "created_at", "updated_at", "state", "state_at", "assignee", "start", "due", "reason", "blocked_by", "outcome", "rank", "archived_at", "archived_by",
	}).
		AddRow("kp_a", "prj_1", "Acme website", "WEB", 4, "kp_e", 1, "Survey", "A", "", 1, "d", at, at, "ato_work_todo", at, "", "", "", "", "", "", 4.0, nil, "")
}

// TestWorkRoutesAnswerAHiddenProjectAsMissing: to someone on no team every
// work route answers 404 in the same words, or an empty list.
func TestWorkRoutesAnswerAHiddenProjectAsMissing(t *testing.T) {
	h, mock := workServer(t)
	const stranger = "eve@example.com"
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/portal/projects/prj_1/work", nil},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/work", ItemRequest{Title: "t"}},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/work/WEB-1", nil},
		{http.MethodPatch, "/api/v1/portal/projects/prj_1/work/WEB-1", WorkPatch{}},
		{http.MethodGet, "/api/v1/portal/work/WEB-1", nil},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/work-archive", nil},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/work-archive", ArchiveRequest{Refs: []string{"WEB-1"}}},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/work-restore", ArchiveRequest{Refs: []string{"WEB-1"}}},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/work-archive/closed-before?date=2026-12-01", nil},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/work-archive/closed-before", ClosedBeforeRequest{Date: "2026-12-01"}},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/epics", nil},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/epics", EpicRequest{Title: "t"}},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/standing", nil},
		{http.MethodPut, "/api/v1/portal/projects/prj_1/work-key", KeyRequest{Key: "WEB"}},
	} {
		code, _ := h.do(stranger, tc.method, tc.path, tc.body)
		assert.Equal(t, http.StatusNotFound, code, tc.path)
		code, _ = h.do("", tc.method, tc.path, tc.body)
		assert.Equal(t, http.StatusUnauthorized, code, tc.path)
	}
	code, out := h.do(stranger, http.MethodPost, "/api/v1/portal/work/bulk", ItemPatches{Items: []ItemPatch{{Ref: "WEB-1"}}})
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{map[string]any{"ref": "WEB-1", "reason": `no epic or work item "WEB-1" in a project you are on the team of`}}, out["refused"])
	for who, want := range map[string]int{"": http.StatusUnauthorized, stranger: http.StatusBadRequest} {
		code, _ = h.do(who, http.MethodPost, "/api/v1/portal/work/bulk", ItemPatches{})
		assert.Equal(t, want, code)
	}
	code, out = h.do(stranger, http.MethodGet, "/api/v1/portal/my-work", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.InDelta(t, 0, out["count"], 0)
	code, out = h.do(stranger, http.MethodGet, "/api/v1/portal/my-work/count", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.InDelta(t, 0, out["open"], 0)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestWorkRouteAnswers(t *testing.T) {
	h, mock := workServer(t)

	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}, [3]string{"kp_b", "work_item", "prj_2"}))
	code, out := h.do("lead@example.com", http.MethodGet, "/api/v1/portal/work/WEB-1", nil)
	assert.Equal(t, http.StatusConflict, code)
	assert.Len(t, out["matches"], 2)

	code, _ = h.do("member@example.com", http.MethodPut, "/api/v1/portal/projects/prj_1/work-key", KeyRequest{Key: "WEB"})
	assert.Equal(t, http.StatusForbidden, code, "a Member does not change the key")

	mock.ExpectQuery("pg.title").WillReturnRows(epics("active", true, 0))
	code, out = h.do("member@example.com", http.MethodPost, "/api/v1/portal/projects/prj_1/work", ItemRequest{})
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "a title is needed")

	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_e", "epic", "prj_1"}))
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_e", "epic", "prj_1"}))
	mock.ExpectQuery("pg.title").WillReturnRows(epics("open", false, 2))
	closed := "closed"
	code, out = h.do("member@example.com", http.MethodPatch, "/api/v1/portal/projects/prj_1/work/WEB-1", WorkPatch{Status: &closed})
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "has 2 open work items")

	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}))
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}))
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	backlog := "backlog"
	code, _ = h.do("viewer@example.com", http.MethodPatch, "/api/v1/portal/projects/prj_1/work/WEB-4", WorkPatch{State: &backlog})
	assert.Equal(t, http.StatusForbidden, code, "a Viewer's change is refused on the server")

	code, _ = h.do("member@example.com", http.MethodPatch, "/api/v1/portal/projects/prj_1/work/WEB-4", "not an object")
	assert.Equal(t, http.StatusBadRequest, code)

	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnError(errors.New("down"))
	code, _ = h.do("member@example.com", http.MethodGet, "/api/v1/portal/projects/prj_1/work/WEB-4", nil)
	assert.Equal(t, http.StatusInternalServerError, code)

	mock.ExpectQuery("pg.title").WillReturnRows(epics("active", true, 0))
	code, out = h.do("viewer@example.com", http.MethodGet, "/api/v1/portal/projects/prj_1/epics?open=true", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Len(t, out["epics"], 1)

	code, _ = h.do("viewer@example.com", http.MethodPost, "/api/v1/portal/projects/prj_1/epics", EpicRequest{Title: "x"})
	assert.Equal(t, http.StatusForbidden, code)

	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(5))
	mock.ExpectQuery("pg.title").WillReturnRows(epics("active", true, 1))
	mock.ExpectQuery("SELECT work_key FROM projects").WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	code, out = h.do("viewer@example.com", http.MethodGet, "/api/v1/portal/projects/prj_1/work?state=todo&late=false", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, out["can_write"])
	assert.InDelta(t, workitem.PollSeconds, out["poll_seconds"], 0)
	assert.InDelta(t, 2, out["hidden"], 0, "the filters leave two of the board's three out")
	assert.InDelta(t, 4, out["closed_hidden"], 0, "four older closed items fit the filters")
	list, _ := out["items"].([]any)
	first, _ := list[0].(map[string]any)
	assert.InDelta(t, 4, first["rank"], 0)

	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	mock.ExpectQuery("SELECT COUNT").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(1))
	mock.ExpectQuery("pg.title").WillReturnRows(epics("active", true, 1))
	mock.ExpectQuery("SELECT work_key FROM projects").WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	code, out = h.do("viewer@example.com", http.MethodGet, "/api/v1/portal/projects/prj_1/work?closed=all", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.InDelta(t, 0, out["closed_hidden"], 0, "closed=all shows every closed item")

	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}))
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}))
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	mock.ExpectQuery("SELECT COALESCE\\(MAX\\(rank\\)").WillReturnRows(sqlmock.NewRows([]string{"r"}).AddRow(5.0))
	mock.ExpectBegin()
	mock.ExpectQuery("UPDATE project_work SET version").WillReturnRows(sqlmock.NewRows([]string{"v"}))
	mock.ExpectQuery(`SELECT w\.changed_by`).WillReturnRows(sqlmock.NewRows([]string{"b", "a", "t", "at", "archived"}).AddRow("sam@example.com", "work_state", "blocked", time.Now(), false))
	mock.ExpectRollback()
	code, out = h.do("member@example.com", http.MethodPatch, "/api/v1/portal/projects/prj_1/work/WEB-4", WorkPatch{State: &backlog, BaseVersion: 1})
	assert.Equal(t, http.StatusConflict, code, "a change made against an older version is refused")
	assert.Equal(t, "The item has changed since you opened the board: sam@example.com moved it to Blocked.", out["detail"])

	code, out = h.do("member@example.com", http.MethodPost, "/api/v1/portal/projects/prj_1/epics", EpicRequest{Title: "Support", Ongoing: true, Due: "2027-01-01"})
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "no due date")

	mock.ExpectQuery("pg.title").WillReturnRows(epics("active", true, 1))
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	mock.ExpectQuery("SELECT work_key FROM projects").WillReturnRows(sqlmock.NewRows([]string{"k"}).AddRow("WEB"))
	code, out = h.do("viewer@example.com", http.MethodGet, "/api/v1/portal/projects/prj_1/standing", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, out["summary"], "1 open")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestWorkRoutesRefuseABodyThatIsNotAnObject: each write route answers 400 to
// a body that is not a JSON object, before reading anything.
func TestWorkRoutesRefuseABodyThatIsNotAnObject(t *testing.T) {
	h, mock := workServer(t)
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/portal/projects/prj_1/work"},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/epics"},
		{http.MethodPut, "/api/v1/portal/projects/prj_1/work-key"},
	} {
		code, _ := h.do("viewer@example.com", route.method, route.path, "x")
		assert.Equal(t, http.StatusBadRequest, code, route.path)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
