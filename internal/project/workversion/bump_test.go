package workversion

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

var errDown = errors.New("db down")

const (
	raises = "UPDATE project_work SET version = version \\+ 1, changed_by"
	reads  = "SELECT w.changed_by"
	moves  = "UPDATE project_work w"
)

func begun(t *testing.T) (*sql.Tx, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	return tx, mock
}

func TestAChangeRaisesTheVersionOrIsToldWhoWasFirst(t *testing.T) {
	tx, mock := begun(t)
	mine := Change{By: "dana@example.com", Action: Ranked, To: "3"}
	none := sqlmock.NewRows([]string{"version"})
	mock.ExpectQuery(raises).WithArgs("kp_1", 4, mine.By, mine.Action, mine.To).WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(5))
	require.NoError(t, Bump(context.Background(), tx, "kp_1", 4, mine))

	at := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(raises).WillReturnRows(none)
	mock.ExpectQuery(reads).WithArgs("kp_1").WillReturnRows(sqlmock.NewRows([]string{"by", "action", "to", "at", "archived"}).AddRow("sam@example.com", projectevent.WorkState, "closed", at, true))
	err := Bump(context.Background(), tx, "kp_1", 4, mine)
	var stale *StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, StaleError{By: "sam@example.com", Action: projectevent.WorkState, To: "closed", At: at, Archived: true}, *stale)
	assert.EqualError(t, err, "The item has changed since you opened the board: sam@example.com moved it to Closed.")

	mock.ExpectQuery(raises).WillReturnRows(none)
	mock.ExpectQuery(reads).WillReturnError(sql.ErrNoRows)
	require.ErrorIs(t, Bump(context.Background(), tx, "gone", 0, mine), sql.ErrNoRows, "a page that is not there is not one somebody changed")
	mock.ExpectQuery(raises).WillReturnError(errDown)
	require.ErrorIs(t, Bump(context.Background(), tx, "kp_1", 0, mine), errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestOpenWorkMovesToAnotherEpic(t *testing.T) {
	const locks, items = "SELECT page_id FROM project_work", "SELECT 1 FROM project_work WHERE epic_id"
	ran := sqlmock.NewResult(0, 2)
	tx, mock := begun(t)
	// The epics are locked before their items, as everywhere else.
	mock.ExpectExec(locks).WithArgs(`{"kp_a","kp_b"}`).WillReturnResult(ran)
	mock.ExpectExec(items).WithArgs("kp_a").WillReturnResult(ran)
	mock.ExpectQuery(moves).WithArgs("kp_a", "kp_b", "dana@example.com").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("kp_1").AddRow("kp_2"))
	ids, err := MoveOpen(context.Background(), tx, "kp_a", "kp_b", "dana@example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"kp_1", "kp_2"}, ids)

	for step, expect := range map[string]func(){
		"the epics": func() { mock.ExpectExec(locks).WillReturnError(errDown) },
		"the items": func() {
			mock.ExpectExec(locks).WillReturnResult(ran)
			mock.ExpectExec(items).WillReturnError(errDown)
		},
		"the move": func() {
			mock.ExpectExec(locks).WillReturnResult(ran)
			mock.ExpectExec(items).WillReturnResult(ran)
			mock.ExpectQuery(moves).WillReturnError(errDown)
		},
		"its answer": func() {
			mock.ExpectExec(locks).WillReturnResult(ran)
			mock.ExpectExec(items).WillReturnResult(ran)
			mock.ExpectQuery(moves).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("kp_1").AddRow("kp_2").RowError(1, errDown))
		},
	} {
		expect()
		_, err := MoveOpen(context.Background(), tx, "kp_a", "kp_b", "dana@example.com")
		require.ErrorIs(t, err, errDown, step)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEachMovedItemHasItsEntry(t *testing.T) {
	got := Moved(projectevent.Event{Project: "prj_1", Actor: "dana@example.com", From: "kp_a", To: "kp_b", SubjectID: "kp_a"}, []string{"kp_1", "kp_2"})
	require.Len(t, got, 2)
	for i, id := range []string{"kp_1", "kp_2"} {
		assert.Equal(t, projectevent.Event{Project: "prj_1", Actor: "dana@example.com", From: "kp_a", To: "kp_b", Action: projectevent.WorkMoved, SubjectKind: projectevent.SubjectWorkItem, SubjectID: id}, got[i])
	}
	assert.Empty(t, Moved(projectevent.Event{}, nil))
}
