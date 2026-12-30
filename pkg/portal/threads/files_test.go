package threads

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAttachTxSaysWhatFailed(t *testing.T) {
	down := errors.New("db down")
	event := &ThreadEvent{ID: "evt_1", ThreadID: "thr_1", Files: []EventFile{{ResourceID: "r1", Name: "plan.pdf"}}}
	for _, c := range []struct {
		name string
		set  func(sqlmock.Sqlmock)
		want string
	}{
		{"the file", func(m sqlmock.Sqlmock) { m.ExpectExec("INSERT INTO portal_thread_files").WillReturnError(down) }, "attaching a file"},
		{"the list of uploads", func(m sqlmock.Sqlmock) {
			m.ExpectExec("INSERT INTO portal_thread_files").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("DELETE FROM portal_thread_uploads").WillReturnError(down)
		}, "posting the files"},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			mock.ExpectBegin()
			c.set(mock)
			tx, err := db.BeginTx(context.Background(), nil)
			require.NoError(t, err)
			err = attachTx(context.Background(), tx, event)
			require.ErrorIs(t, err, down)
			require.ErrorContains(t, err, c.want)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestARefusalReadsAsItsWords(t *testing.T) {
	require.EqualError(t, &RefusedError{Status: 404, Msg: "not found"}, "not found")
}
