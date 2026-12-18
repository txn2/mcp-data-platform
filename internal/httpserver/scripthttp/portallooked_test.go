package scripthttp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const lookedPath = "/api/v1/portal/scripts/script_2/runs/run_2/looked"

// lookedDeps is a portal over carol's script and one run of it in status,
// with a database the write reaches.
func lookedDeps(t *testing.T, user *PortalIdentity, status string) (Deps, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := runnableStore()
	runs := &stubRuns{runs: []script.Run{{ID: "run_2", ScriptID: "script_2", Status: status, Trigger: script.TriggerSchedule}}}
	deps := portalDeps(store, runs, nil, user)
	deps.Looked = runlooked.New(db, runs, store)
	return deps, mock
}

// TestPortalMarkLookedAt is #3170 on the run's page: the script's owner and an
// administrator record it and are answered the run with who, when and the
// note, as the text it was written as.
func TestPortalMarkLookedAt(t *testing.T) {
	at := time.Date(2026, 12, 17, 9, 24, 0, 0, time.UTC)
	for _, user := range []*PortalIdentity{carol, admin} {
		deps, mock := lookedDeps(t, user, script.RunStatusFailed)
		mock.ExpectQuery("looked_at").WithArgs("run_2", user.Email, "<b>Split</b> it.").
			WillReturnRows(sqlmock.NewRows([]string{"looked_at"}).AddRow(at))
		rec := servePortalRequest(t, deps, http.MethodPut, lookedPath, `{"note":" <b>Split</b> it. "}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var run portalRunDetail
		decodeInto(t, rec, &run)
		assert.Equal(t, script.RunStatusFailed, run.Status)
		assert.Equal(t, at, *run.LookedAt)
		assert.Equal(t, user.Email, run.LookedBy)
		assert.Equal(t, "<b>Split</b> it.", run.LookedNote)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

// TestPortalMarkLookedAt_Refusals: somebody who cannot change the script is
// refused, and nothing is written for any refusal.
func TestPortalMarkLookedAt_Refusals(t *testing.T) {
	const note = `{"note":"x"}`
	for name, tc := range map[string]struct {
		user   *PortalIdentity
		status string
		path   string
		body   string
		want   int
	}{
		"a reader of the script": {stranger, script.RunStatusFailed, lookedPath, note, http.StatusForbidden},
		"a run that succeeded":   {carol, script.RunStatusSucceeded, lookedPath, note, http.StatusConflict},
		"no note":                {carol, script.RunStatusFailed, lookedPath, `{}`, http.StatusBadRequest},
		"a note past its bound":  {carol, script.RunStatusFailed, lookedPath, `{"note":"` + strings.Repeat("a", runlooked.MaxNote+1) + `"}`, http.StatusBadRequest},
		"not JSON":               {carol, script.RunStatusFailed, lookedPath, `note`, http.StatusBadRequest},
		"another script's run":   {carol, script.RunStatusFailed, strings.Replace(lookedPath, "script_2", "script_1", 1), note, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			deps, _ := lookedDeps(t, tc.user, tc.status)
			rec := servePortalRequest(t, deps, http.MethodPut, tc.path, tc.body)
			assert.Equal(t, tc.want, rec.Code, rec.Body.String())
		})
	}

	deps, mock := lookedDeps(t, carol, script.RunStatusFailed)
	mock.ExpectQuery("looked_at").WillReturnError(errors.New("host=db: down"))
	rec := servePortalRequest(t, deps, http.MethodPut, lookedPath, note)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "host=db")

	deps.Looked = nil
	assert.Equal(t, http.StatusNotFound, servePortalRequest(t, deps, http.MethodPut, lookedPath, note).Code)
}

// TestPortalRun_LookedAtIsShownToEveryReaderAndItsNoteIsNot: somebody who
// neither owns the script nor asked for the run sees who looked and when.
func TestPortalRun_LookedAtIsShownToEveryReaderAndItsNoteIsNot(t *testing.T) {
	looked := &runstate.Looked{At: time.Date(2026, 12, 17, 9, 24, 0, 0, time.UTC), By: "carol@example.com", Note: "Split it."}
	for _, user := range []*PortalIdentity{carol, stranger} {
		runs := &stubRuns{runs: []script.Run{{ID: "run_2", ScriptID: "script_2", Status: script.RunStatusFailed, Looked: looked}}}
		rec := servePortalRequest(t, portalDeps(runnableStore(), runs, nil, user), http.MethodGet, strings.TrimSuffix(lookedPath, "/looked"), "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var run portalRunDetail
		decodeInto(t, rec, &run)
		assert.Equal(t, "carol@example.com", run.LookedBy)
		assert.Equal(t, looked.At, *run.LookedAt)
		if user == carol {
			assert.Equal(t, "Split it.", run.LookedNote)
		} else {
			assert.NotContains(t, rec.Body.String(), "Split it.")
		}
	}
}

// TestHealthCounts_LeaveOutARunLookedAt: the failing count above the listing.
func TestHealthCounts_LeaveOutARunLookedAt(t *testing.T) {
	at := time.Now()
	h := New(portalDeps(portalStore(), nil, nil, carol))
	_, failing := h.healthCounts(context.Background(), script.ListFilter{}, []portalScriptRow{
		{LastRun: &portalRun{Status: script.RunStatusFailed}},
		{LastRun: &portalRun{Status: script.RunStatusFailed, LookedAt: &at}},
		{LastRun: &portalRun{Status: script.RunStatusSucceeded}},
		{},
	})
	assert.Equal(t, 1, failing)
}
