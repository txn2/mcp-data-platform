package scriptpending

import (
	"context"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAChangeIsKeptForItsAuthor(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	store := NewPostgres(db)
	day := KeepChange.Seconds()

	mock.ExpectExec("DELETE FROM script_pending_changes WHERE updated_at").WithArgs(day).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO script_pending_changes").WithArgs("s1", "jane@example.com", 3, "src", []byte(`{}`)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.PutChange(ctx, Change{ScriptID: "s1", Author: "jane@example.com", BaseVersion: 3, Source: "src"}))

	cols := []string{"base_version", "source", "fields", "updated_at"}
	mock.ExpectQuery("FROM script_pending_changes").WithArgs("s1", "jane@example.com", day).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(3, "src", []byte(`{"tags":["a"]}`), time.Now()))
	got, err := store.GetChange(ctx, "s1", "jane@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, got.BaseVersion)
	assert.JSONEq(t, `{"tags":["a"]}`, string(got.Fields))
	assert.Equal(t, "src", got.Source)
	assert.Contains(t, got.Moved(4, true), "version 3, and the script is now at version 4, so it was dropped")
	assert.Contains(t, got.Moved(4, false), "left it")

	mock.ExpectQuery("FROM script_pending_changes").WillReturnRows(sqlmock.NewRows(cols))
	none, err := store.GetChange(ctx, "s1", "lee@example.com")
	require.NoError(t, err)
	assert.Nil(t, none)
	mock.ExpectExec("DELETE FROM script_pending_changes WHERE script_id").WithArgs("s1", "jane@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.DeleteChange(ctx, "s1", "jane@example.com"))

	boom := errors.New("db down")
	mock.ExpectExec("DELETE").WillReturnError(boom)
	require.ErrorIs(t, store.PutChange(ctx, Change{}), boom)
	mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT").WillReturnError(boom)
	require.ErrorIs(t, store.PutChange(ctx, Change{}), boom)
	mock.ExpectQuery("SELECT").WillReturnError(boom)
	_, err = store.GetChange(ctx, "s1", "x")
	require.ErrorIs(t, err, boom)
	mock.ExpectExec("DELETE").WillReturnError(boom)
	require.ErrorIs(t, store.DeleteChange(ctx, "s1", "x"), boom)
	require.NoError(t, mock.ExpectationsWereMet())
}

// What a kept change says names every command that reads it (#3168).
func TestChangeNoticeNamesWhatReadsIt(t *testing.T) {
	got := ChangeNotice("nightly")
	for _, want := range []string{"command=patch name=nightly", "validate", "test", "run_draft"} {
		assert.Contains(t, got, want)
	}
}
