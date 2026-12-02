package scriptrename

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

func mockStore(t *testing.T) (*PostgresStore, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

func TestPostgresStore_Reads(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM scripts`).WithArgs("n", "id").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(true))
	held, err := s.NameHeld(ctx, "n", "id")
	require.NoError(t, err)
	assert.True(t, held)

	mock.ExpectQuery(`FROM script_runs`).WithArgs("id").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	running, err := s.Running(ctx, "id")
	require.NoError(t, err)
	assert.False(t, running)

	mock.ExpectQuery(`FROM application_parts`).WithArgs("id").WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("orders"))
	app, err := s.ReleasedIn(ctx, "id")
	require.NoError(t, err)
	assert.Equal(t, "orders", app)

	mock.ExpectQuery(`FROM application_parts`).WithArgs("id").WillReturnRows(sqlmock.NewRows([]string{"name"}))
	app, err = s.ReleasedIn(ctx, "id")
	require.NoError(t, err)
	assert.Empty(t, app, "in no released application")

	mock.ExpectQuery(`SELECT \(SELECT count`).WithArgs("id", "script:n", "script:id:%").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
	n, err := s.Outputs(ctx, "id", "script:n")
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	for _, q := range []string{`SELECT EXISTS \(SELECT 1 FROM scripts`, `FROM script_runs`, `FROM application_parts`, `SELECT \(SELECT count`} {
		mock.ExpectQuery(q).WillReturnError(errors.New("down"))
	}
	_, err = s.NameHeld(ctx, "n", "id")
	assert.Error(t, err)
	_, err = s.Running(ctx, "id")
	assert.Error(t, err)
	_, err = s.ReleasedIn(ctx, "id")
	assert.Error(t, err)
	_, err = s.Outputs(ctx, "id", "script:n")
	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStore_LoadersReadsEachSourceAgain(t *testing.T) {
	s, mock := mockStore(t)
	cols := []string{"id", "name", "owner_email", "version", "why", "app", "source_code"}
	mock.ExpectQuery(`WITH runnable AS`).WithArgs("fmt_h", "lib").WillReturnRows(sqlmock.NewRows(cols).
		AddRow("a", "report", "sam@example.com", 3, "release", "orders", `load("lib:fmt_h@2", "f")`+"\n").
		AddRow("b", "other", "lee@example.com", 1, "latest", "", `load("lib:fmtXh@1", "f")`+"\n"))
	got, err := s.Loaders(context.Background(), "fmt_h", "lib")
	require.NoError(t, err)
	require.Len(t, got, 1, "a source the query matches is read again for the load itself")
	assert.Equal(t, Loader{ScriptID: "a", Script: "report", Owner: "sam@example.com", Version: 3, Why: WhyRelease, Application: "orders"}, got[0])

	mock.ExpectQuery(`WITH runnable AS`).WillReturnError(errors.New("down"))
	_, err = s.Loaders(context.Background(), "fmt_h", "lib")
	assert.Error(t, err)
	mock.ExpectQuery(`WITH runnable AS`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a"))
	_, err = s.Loaders(context.Background(), "fmt_h", "lib")
	assert.Error(t, err, "a row that does not scan")
}

func TestPostgresStore_RenameMovesTheFilesInOneTransaction(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "sc-1", Name: "old"}
	s, mock := mockStore(t)

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WithArgs("sc-1", "old", "new", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE portal_assets a SET owner_id`).WithArgs("sc-1", "script:old", "script:sc-1:%", "script:new").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`UPDATE portal_collections c SET owner_id`).WithArgs("sc-1", "script:old", "script:new").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Rename(ctx, sc, "new"))

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnError(&pq.Error{Code: pgUniqueViolation})
	mock.ExpectRollback()
	var refused *RefusedError
	require.ErrorAs(t, s.Rename(ctx, sc, "new"), &refused)
	assert.Contains(t, refused.Msg, "Another automation is named new")

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorAs(t, s.Rename(ctx, sc, "new"), &refused)
	assert.Contains(t, refused.Msg, "no longer named old")

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE portal_assets`).WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	assert.Error(t, s.Rename(ctx, sc, "new"), "a failed move renames nothing")

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE portal_assets`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE portal_collections`).WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	assert.Error(t, s.Rename(ctx, sc, "new"))

	mock.ExpectBegin().WillReturnError(errors.New("down"))
	assert.Error(t, s.Rename(ctx, sc, "new"))

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	assert.Error(t, s.Rename(ctx, sc, "new"))

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE scripts SET name`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE portal_assets`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE portal_collections`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit().WillReturnError(errors.New("down"))
	assert.Error(t, s.Rename(ctx, sc, "new"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProperties_DescribeTheRenameFields(t *testing.T) {
	p := Properties()
	assert.Contains(t, p, "rename_to")
	assert.Contains(t, p, "reason")
	assert.Equal(t, "refused", (&RefusedError{Msg: "refused"}).Error())
}
