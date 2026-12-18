package scriptlayer

import (
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestMarkLookedAt is #3170 through manage_script: the script's owner records
// a failed run with a note, and a person who may not change it is told the run
// does not exist to them.
func TestMarkLookedAt(t *testing.T) {
	store, runs := newMemStore(), newStubRuns()
	h := New(Config{Store: store, Runs: runs})
	sc := &script.Script{Name: "refresh", OwnerEmail: "jane@example.com", Source: "print(1)\n"}
	require.NoError(t, store.Create(t.Context(), sc, script.Author{Email: sc.OwnerEmail}))
	require.NoError(t, runs.Enqueue(t.Context(), &script.Run{ID: "dpx_1", ScriptID: sc.ID, Trigger: script.TriggerSchedule}))
	runs.byID["dpx_1"].Status = script.RunStatusFailed

	input := manageScriptInput{Command: runlooked.Command, RunID: "dpx_1", Note: "Split it by warehouse."}
	assert.Contains(t, resultText(call(t, h, authorCtx(), input)), runlooked.ErrOff.Error(), "no database")

	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h.looked = runlooked.New(db, runs, store)
	mock.ExpectQuery("looked_at").WithArgs("dpx_1", sc.OwnerEmail, input.Note).
		WillReturnRows(sqlmock.NewRows([]string{"looked_at"}).AddRow(time.Now()))
	res := call(t, h, authorCtx(), input)
	require.False(t, res.IsError, resultText(res))
	assert.Contains(t, resultText(res), `"looked_note":"Split it by warehouse."`)
	assert.Contains(t, resultText(res), sc.OwnerEmail)

	res = call(t, h, callerCtx("bob@example.com", "analyst"), input)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "run not found")
	assert.NoError(t, mock.ExpectationsWereMet())

	runs.byID["dpx_1"].Looked = &runstate.Looked{At: time.Now(), By: sc.OwnerEmail, Note: input.Note}
	for _, command := range []string{cmdGetRun, cmdRuns} {
		res = call(t, h, authorCtx(), manageScriptInput{Command: command, RunID: "dpx_1", Name: sc.Name})
		require.False(t, res.IsError, resultText(res))
		assert.Contains(t, resultText(res), `"looked_note":"Split it by warehouse."`, command)
	}

	help := resultText(call(t, h, authorCtx(), manageScriptInput{Command: cmdHelp}))
	assert.Contains(t, help, "mark_looked_at with its run_id and a note", "help describes the state")
}
