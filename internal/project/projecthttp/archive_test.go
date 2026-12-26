package projecthttp

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

const (
	archivePath = "/api/v1/portal/projects/prj_1/work-archive"
	restorePath = "/api/v1/portal/projects/prj_1/work-restore"
)

// TestTheArchiveIsReadByAllAndChangedByALead: a Viewer reads the archive and is
// told they restore nothing; a Member's and a Viewer's change is refused before
// a statement runs.
func TestTheArchiveIsReadByAllAndChangedByALead(t *testing.T) {
	h, mock := workServer(t)
	mock.ExpectQuery("w.archived_at IS NOT NULL").WillReturnRows(items())
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(120))
	code, out := h.do("viewer@example.com", http.MethodGet, archivePath+
		"?q=survey&assignee=me&outcome=done&closed_from=2026-11-01&closed_to=2026-11-30&archived_from=2026-12-01&archived_to=2026-12-22&sort=title&order=asc&limit=20&offset=40", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, out["can_archive"])
	assert.InDelta(t, 120, out["total"], 0)
	assert.InDelta(t, 20, out["limit"], 0)
	assert.InDelta(t, 40, out["offset"], 0)
	code, out = h.do("viewer@example.com", http.MethodGet, archivePath+"?sort=rank", nil)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, out["detail"], "sort is one of")

	for _, who := range []string{"member@example.com", "viewer@example.com"} {
		for _, path := range []string{archivePath, restorePath} {
			code, _ = h.do(who, http.MethodPost, path, ArchiveRequest{Refs: []string{"WEB-4"}})
			assert.Equal(t, http.StatusForbidden, code, "%s %s", who, path)
		}
		code, _ = h.do(who, http.MethodGet, archivePath+"/closed-before?date=2026-12-01", nil)
		assert.Equal(t, http.StatusForbidden, code)
		code, _ = h.do(who, http.MethodPost, archivePath+"/closed-before", ClosedBeforeRequest{Date: "2026-12-01"})
		assert.Equal(t, http.StatusForbidden, code)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestArchiveAnswersEachItem: one To Do is refused with why and nothing is
// archived; the shape is two lists, never null.
func TestArchiveAnswersEachItem(t *testing.T) {
	h, mock := workServer(t)
	mock.ExpectQuery("SELECT w.page_id, w.kind").WillReturnRows(locate([3]string{"kp_a", "work_item", "prj_1"}))
	mock.ExpectQuery("COALESCE\\(w.epic_id").WillReturnRows(items())
	code, out := h.do("lead@example.com", http.MethodPost, archivePath, ArchiveRequest{Refs: []string{"WEB-4"}})
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{}, out["items"])
	refused, _ := out["refused"].([]any)
	require.Len(t, refused, 1)
	one, _ := refused[0].(map[string]any)
	assert.Equal(t, "WEB-4", one["ref"])
	assert.Contains(t, one["reason"], "WEB-4 is in To Do")

	code, _ = h.do("lead@example.com", http.MethodPost, restorePath, ArchiveRequest{})
	assert.Equal(t, http.StatusBadRequest, code, "no work items named")
	for _, path := range []string{archivePath, restorePath, archivePath + "/closed-before"} {
		code, _ = h.do("lead@example.com", http.MethodPost, path, "not an object")
		assert.Equal(t, http.StatusBadRequest, code, path)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestClosedBeforeRoutes(t *testing.T) {
	h, mock := workServer(t)
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(2))
	code, out := h.do("lead@example.com", http.MethodGet, archivePath+"/closed-before?date=2026-12-01", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.InDelta(t, 2, out["count"], 0)
	assert.Equal(t, false, out["archived"])

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT w.page_id").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()
	code, out = h.do("lead@example.com", http.MethodPost, archivePath+"/closed-before", ClosedBeforeRequest{Date: "2026-12-01", Count: 2})
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out["detail"], "is now 0, not 2")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestReasonOf: a rule's refusal is said, a failure below the rules is not.
func TestReasonOf(t *testing.T) {
	assert.Equal(t, "no", reasonOf(&workitem.RefusedError{Msg: "no"}))
	assert.Contains(t, reasonOf(fmt.Errorf("archiving needs Lead: %w", workitem.ErrNotAllowed)), "needs Lead")
	assert.Equal(t, "the change could not be saved; try again", reasonOf(errors.New("dial 10.0.0.1: refused")))
	got := resultOf([]string{"WEB-1"}, []workitem.Changed{{Item: &workitem.Item{Reference: "WEB-1"}}})
	assert.Len(t, got.Items, 1)
	assert.NotNil(t, got.Refused)
}
