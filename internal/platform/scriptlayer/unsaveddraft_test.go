package scriptlayer

import (
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestALongDraftOnTheDefaultCapRunsInTheBackground is #3003: on a deployment
// that left scripts.draft.max_seconds at 60, an administrator's
// timeout_seconds 300 is lowered to 60 and still runs in the background, so
// run_draft answers the run id and the note at once rather than after the
// client gave up.
func TestALongDraftOnTheDefaultCapRunsInTheBackground(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h := New(Config{Store: newMemStore(), DB: db})
	createAdmins(t, h)

	// At most 2 of a person's background drafts at once (#3246).
	// The count and the insert are made under a lock on the person.
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WithArgs("admin@example.com").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("DELETE FROM script_draft_runs").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("status = 'running'").WithArgs("admin@example.com", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec("INSERT INTO script_draft_runs").
		WithArgs(sqlmock.AnyArg(), "admin@example.com", "shared", "running", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectExec("UPDATE script_draft_runs\\s+SET status").WillReturnResult(sqlmock.NewResult(0, 1))

	started := time.Now()
	res := call(t, h, adminCtx(), manageScriptInput{Command: cmdRunDraft, Name: "shared", TimeoutSeconds: 300})
	require.False(t, res.IsError, resultText(res))
	assert.Less(t, time.Since(started), 2*time.Second, "answered at once")
	out := resultFields(t, res)
	assert.NotEmpty(t, out["run_id"])
	assert.Equal(t, "running", out["status"])
	assert.EqualValues(t, 60, out["timeout_seconds"], "at the limit it was lowered to")
	assert.Contains(t, out["timeout_note"], "lowered to 60")
	require.Eventually(t, func() bool { return mock.ExpectationsWereMet() == nil }, 5*time.Second, 5*time.Millisecond)

	// Someone else's 300 still runs inline at 60, as documented: nothing is
	// recorded for get_run.
	member := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdRunDraft, Name: "mine", Source: inMain("print(1)\n"), TimeoutSeconds: 300,
	})
	assert.NotContains(t, resultText(member), "run_id")
	require.NoError(t, mock.ExpectationsWereMet(), "an inline draft records nothing")
}

var draftListCols = []string{"id", "status", "error", "started_at", "deadline", "finished_at", "reported_at"}

// TestRunsListsTheCallersDraftsOfAnUnsavedName is #3003's runs half: a name no
// saved script has lists the caller's background drafts run under it, and
// with none the refusal says how an unsaved draft is read.
func TestRunsListsTheCallersDraftsOfAnUnsavedName(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h := New(Config{Store: newMemStore(), Runs: newStubRuns(), DB: db})
	now := time.Now()
	// No saved script anyone owns has the name.
	noScript := func() {
		mock.ExpectQuery("FROM scripts WHERE name").WillReturnRows(sqlmock.NewRows([]string{"id", "owner_email"}))
	}

	noScript()
	mock.ExpectQuery("FROM script_draft_runs WHERE owner_email").WithArgs("admin@example.com", "never-saved", defaultRunsLimit).
		WillReturnRows(sqlmock.NewRows(draftListCols).AddRow("dpx_1", "running", "", now, now.Add(time.Minute), nil, now))
	listed := resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdRuns, Name: "never-saved"}))
	assert.Equal(t, false, listed["saved"])
	runs, ok := listed["runs"].([]any)
	require.True(t, ok)
	require.Len(t, runs, 1)
	first, _ := runs[0].(map[string]any)
	assert.Equal(t, "dpx_1", first["run_id"])
	assert.Contains(t, listed["message"], "get_run")

	noScript()
	mock.ExpectQuery("FROM script_draft_runs").WillReturnRows(sqlmock.NewRows(draftListCols))
	res := call(t, h, adminCtx(), manageScriptInput{Command: cmdRuns, Name: "other", Limit: 5})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), `script "other" not found`)
	assert.Contains(t, resultText(res), "get_run and the run_id run_draft returned")

	noScript()
	mock.ExpectQuery("FROM script_draft_runs").WillReturnError(errors.New("down"))
	res = call(t, h, adminCtx(), manageScriptInput{Command: cmdRuns, Name: "other"})
	assert.Equal(t, "failed to list runs", resultText(res))

	// A name under another owner is not the caller's draft: answered as before.
	res = call(t, h, adminCtx(), manageScriptInput{Command: cmdRuns, Name: "other", OwnerEmail: "bob@example.com"})
	assert.Equal(t, `script "other" not found`, resultText(res))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRefusedWith(t *testing.T) {
	assert.True(t, refusedWith(errorResult("x"), "x"))
	assert.False(t, refusedWith(errorResult("y"), "x"))
	assert.False(t, refusedWith(nil, "x"))
	ok, _, _ := jsonResult(map[string]any{})
	assert.False(t, refusedWith(ok, "{}"), "not a refusal")
}
