package records

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

const ann = "ann@example.com"

// captured keeps the bytes of an argument.
type captured struct{ raw []byte }

func (c *captured) Match(v driver.Value) bool {
	c.raw, _ = v.([]byte)
	return c.raw != nil
}

func ownChanger(t *testing.T) (*Changer, sqlmock.Sqlmock) {
	t.Helper()
	db, mock := database(t)
	return Own(db, undo.New(db)), mock
}

// texts gives the records these texts, as an each of Change.
func texts(ctx context.Context, db sharedtx.DB, r *Record) (string, error) {
	switch r.ID {
	case "m2":
		return "it is somebody else's", nil
	case "broken":
		return "", errors.New("no room")
	}
	r.Text = "New"
	return "", Save(ctx, db, r)
}

func TestChangeKeepsHowEachWas(t *testing.T) {
	c, mock := ownChanger(t)
	kept := &captured{}
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(row(row(sqlmock.NewRows(columns), "m1", ann, "Old", "{}"), "m2", "bob@example.com", "Old", "{}"))
	mock.ExpectExec("UPDATE memory_records").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("memory_records").WithArgs("m1").WillReturnRows(row(sqlmock.NewRows(columns), "m1", ann, "New", "{}"))
	mock.ExpectExec("INSERT INTO undo_steps").WithArgs(sqlmock.AnyArg(), KindOwn, "m1", ann, kept, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := c.Change(t.Context(), ann, []string{"gone", "m2", "m1"}, texts)
	require.NoError(t, err)
	assert.Equal(t, []string{"m1"}, got.Applied)
	assert.Equal(t, []bulkroute.Skipped{{ID: "gone", Reason: bulkroute.ReasonHidden}, {ID: "m2", Reason: "it is somebody else's"}}, got.Skipped)
	assert.Equal(t, "Old", got.Before[0].Text)
	assert.Equal(t, "New", got.After[0].Text)
	require.NotNil(t, got.Undo)
	var steps []struct {
		Was     Record `json:"was"`
		Version string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(kept.raw, &steps))
	require.Len(t, steps, 1)
	assert.Equal(t, "Old", steps[0].Was.Text)
	assert.Equal(t, got.After[0].Version(), steps[0].Version)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestChangeOfNothingKeepsNothing(t *testing.T) {
	c, mock := ownChanger(t)
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(sqlmock.NewRows(columns))
	mock.ExpectCommit()
	got, err := c.Change(t.Context(), ann, []string{"gone"}, texts)
	require.NoError(t, err)
	assert.Empty(t, got.Applied)
	assert.Nil(t, got.Undo)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// An error on one leaves all as they are.
func TestChangeIsWholeOrNotAtAll(t *testing.T) {
	c, mock := ownChanger(t)
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(row(row(sqlmock.NewRows(columns), "m1", ann, "Old", "{}"), "broken", ann, "Old", "{}"))
	mock.ExpectExec("UPDATE memory_records").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()
	got, err := c.Change(t.Context(), ann, []string{"m1", "broken"}, texts)
	assert.ErrorContains(t, err, "no room")
	assert.Nil(t, got)
	assert.NoError(t, mock.ExpectationsWereMet())

	for _, fails := range []func(){
		func() { mock.ExpectQuery("FOR UPDATE").WillReturnError(errors.New("down")) },
		func() {
			mock.ExpectQuery("FOR UPDATE").WillReturnRows(row(sqlmock.NewRows(columns), "m1", ann, "Old", "{}"))
			mock.ExpectExec("UPDATE memory_records").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("memory_records").WillReturnError(errors.New("down"))
		},
		func() {
			mock.ExpectQuery("FOR UPDATE").WillReturnRows(row(sqlmock.NewRows(columns), "m1", ann, "Old", "{}"))
			mock.ExpectExec("UPDATE memory_records").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("memory_records").WillReturnRows(row(sqlmock.NewRows(columns), "m1", ann, "New", "{}"))
			mock.ExpectExec("undo_steps").WillReturnError(errors.New("down"))
		},
	} {
		mock.ExpectBegin()
		fails()
		mock.ExpectRollback()
		_, err = c.Change(t.Context(), ann, []string{"m1"}, texts)
		require.ErrorContains(t, err, "down")
		require.NoError(t, mock.ExpectationsWereMet())
	}
}

// step is what Change keeps of m1 and m2, which got the text New.
func step(t *testing.T) []byte {
	t.Helper()
	items := make([]kept, 0, 2)
	for _, id := range []string{"m1", "m2"} {
		items = append(items, kept{Was: at(id, "Old"), Version: at(id, "New").Version()})
	}
	raw, err := json.Marshal(items)
	require.NoError(t, err)
	return raw
}

func at(id, text string) *Record {
	return &Record{ID: id, By: ann, Text: text, Dimension: "preference", Category: "business_context", References: []string{orders}, Meta: map[string]any{}, Status: "active", UpdatedAt: began}
}

func taken(mock sqlmock.Sqlmock, raw []byte) {
	mock.ExpectQuery("FROM undo_steps").WillReturnRows(sqlmock.NewRows([]string{"kind", "subject", "before"}).AddRow(KindOwn, "m1", raw))
}

// now is records as they are read: the id, the author and the text of each.
func now(records ...[3]string) *sqlmock.Rows {
	out := sqlmock.NewRows(columns)
	for _, r := range records {
		row(out, r[0], r[1], r[2], "{}")
	}
	return out
}

// What somebody changed since stays, and the rest goes back.
func TestTakingAChangeBack(t *testing.T) {
	c, mock := ownChanger(t)
	var told []string
	c.Undone = func(_ context.Context, events []string) { told = events }
	taken(mock, step(t))
	mock.ExpectQuery("memory_records").WillReturnRows(now([3]string{"m1", ann, "New"}, [3]string{"m2", ann, "Newer still"}))
	mock.ExpectExec("UPDATE undo_steps SET used_at").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(now([3]string{"m1", ann, "New"}, [3]string{"m2", ann, "Newer still"}))
	mock.ExpectExec("UPDATE memory_records").WithArgs("m1", "Old", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, undotest.Take(c.Steps, "u1", ann))
	assert.Equal(t, []string{at("m1", "New").Event()}, told, "the change that was taken back is the one named")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestAChangeThatCannotBeTakenBack(t *testing.T) {
	c, mock := ownChanger(t)
	c.Undone = func(context.Context, []string) { t.Error("nothing was taken back") }

	taken(mock, step(t))
	mock.ExpectQuery("memory_records").WillReturnRows(now([3]string{"m1", ann, "Newer"}))
	mock.ExpectExec("UPDATE undo_steps SET used_at").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(now([3]string{"m1", ann, "Newer"}))
	mock.ExpectRollback()
	require.ErrorIs(t, undotest.Take(c.Steps, "u1", ann), undo.ErrChanged)
	require.NoError(t, mock.ExpectationsWereMet())

	taken(mock, step(t))
	mock.ExpectQuery("memory_records").WillReturnRows(now([3]string{"m1", "bob@example.com", "New"}))
	require.ErrorIs(t, undotest.Take(c.Steps, "u1", ann), undo.ErrNotAllowed, "it is another person's now")
	require.NoError(t, mock.ExpectationsWereMet(), "nothing is written for somebody who may not")

	taken(mock, step(t))
	mock.ExpectQuery("memory_records").WillReturnError(errors.New("down"))
	require.Error(t, undotest.Take(c.Steps, "u1", ann))

	taken(mock, []byte(`{}`))
	require.Error(t, undotest.Take(c.Steps, "u1", ann))
	require.Error(t, c.restore(t.Context(), ann, "m1", []byte(`{}`)))

	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, c.restore(t.Context(), ann, "m1", step(t)), "down")
	mock.ExpectBegin()
	mock.ExpectQuery("FOR UPDATE").WillReturnRows(now([3]string{"m1", ann, "New"}))
	mock.ExpectExec("UPDATE memory_records").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, c.restore(t.Context(), ann, "m1", step(t)), "down")
}
