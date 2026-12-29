package scriptevents

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func dataRow(changes map[int]any) []driver.Value {
	at := time.Date(2026, 12, 20, 8, 40, 0, 0, time.UTC)
	row := []driver.Value{"dh1", "s1", "resource", "r1", "locations.csv", "{dana@example.com}", "", true, 0, "", nil, 0, 0, nil, "", "jane@example.com", "jane@example.com", at, at}
	for i, v := range changes {
		row[i] = v
	}
	return row
}

func dataRows(rows ...[]driver.Value) *sqlmock.Rows {
	names := make([]string, len(dataRow(nil)))
	for i := range names {
		names[i] = "c"
	}
	out := sqlmock.NewRows(names)
	for _, r := range rows {
		out.AddRow(r...)
	}
	return out
}

// TestStoredFile finds a file by its reference or a resource's address, and
// answers nothing for a name that is neither, without asking the database.
func TestStoredFile(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	columns := []string{"kind", "file_id", "name", "owner_email"}
	mock.ExpectQuery(regexp.QuoteMeta(storedFileSQL)).WithArgs("asset", "a1").WillReturnRows(sqlmock.NewRows(columns).AddRow("asset", "a1", "Store map", "jane@example.com"))
	f, ok, err := s.StoredFile(ctx, " mcp:asset:a1 ")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "mcp:asset:a1", f.Reference())
	assert.Equal(t, "Store map", f.Name)

	mock.ExpectQuery(regexp.QuoteMeta(addressedSQL)).WillReturnRows(sqlmock.NewRows(columns).AddRow("resource", "r1", "locations.csv", "jane@example.com"))
	f, ok, err = s.StoredFile(ctx, "mcp://global/data/locations.csv")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "mcp:resource:r1", f.Reference())

	mock.ExpectQuery(regexp.QuoteMeta(storedFileSQL)).WillReturnError(sql.ErrNoRows)
	_, ok, err = s.StoredFile(ctx, "mcp:resource:none")
	require.NoError(t, err)
	assert.False(t, ok)
	mock.ExpectQuery(regexp.QuoteMeta(storedFileSQL)).WillReturnError(errDown)
	_, _, err = s.StoredFile(ctx, "mcp:resource:r1")
	require.ErrorIs(t, err, errDown)
	_, ok, err = s.StoredFile(ctx, "a table")
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestDataHandlerStoreReads(t *testing.T) {
	s, mock := mockStore(t)
	ctx, at := context.Background(), time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	byScript, byID := regexp.QuoteMeta("WHERE h.script_id = $1"), regexp.QuoteMeta("WHERE h.id = $1")
	mock.ExpectQuery(byScript).WithArgs("s1").WillReturnRows(dataRows(
		dataRow(nil), dataRow(map[int]any{8: 7, 9: "dpx_1", 10: at, 11: 2, 12: 9, 13: at, 14: "the script is disabled"})))
	hs, err := s.DataHandlers(ctx, "s1")
	require.NoError(t, err)
	require.Len(t, hs, 2)
	assert.Equal(t, "mcp:resource:r1", hs[0].Reference())
	assert.Equal(t, []string{"dana@example.com"}, hs[0].Approvers)
	assert.Nil(t, hs[0].Last)
	assert.Nil(t, hs[0].NotRun)
	assert.Equal(t, &DataRun{Version: 7, RunID: "dpx_1", At: at}, hs[1].Last)
	assert.Equal(t, &VersionsNotRun{Count: 2, Version: 9, At: at, Reason: "the script is disabled"}, hs[1].NotRun)

	mock.ExpectQuery(byScript).WillReturnRows(dataRows())
	hs, err = s.DataHandlers(ctx, "s1")
	require.NoError(t, err)
	assert.NotNil(t, hs)
	for name, rows := range map[string]*sqlmock.Rows{
		"a row that does not read": dataRows(dataRow(map[int]any{11: "many"})),
		"a list cut off":           dataRows(dataRow(nil), dataRow(nil)).RowError(1, errDown),
	} {
		mock.ExpectQuery(byScript).WillReturnRows(rows)
		_, err = s.DataHandlers(ctx, "s1")
		require.Error(t, err, name)
	}
	mock.ExpectQuery(byScript).WillReturnError(errDown)
	_, err = s.DataHandlers(ctx, "s1")
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery(byID).WithArgs("dh1").WillReturnError(sql.ErrNoRows)
	_, err = s.DataHandlerByID(ctx, "dh1")
	require.ErrorIs(t, err, ErrHandlerNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestDataHandlerStoreWrites stores nobody named as an empty list, never null,
// and answers a handler that is gone as not found.
func TestDataHandlerStoreWrites(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	h := &DataHandler{ID: "dh1", ScriptID: "s1", FileKind: approval.FileResource, FileID: "r1", Environment: "dev"}
	add := regexp.QuoteMeta("INSERT INTO script_data_handlers")
	mock.ExpectQuery(add).WithArgs("s1", "resource", "r1", "{}", "dev", "jane@example.com", nil).WillReturnRows(sqlmock.NewRows([]string{"id", "created"}).AddRow("dh1", true))
	mock.ExpectQuery(regexp.QuoteMeta("WHERE h.id = $1")).WithArgs("dh1").WillReturnRows(dataRows(dataRow(nil)))
	got, created, err := s.AddDataHandler(ctx, h, "jane@example.com", nil)
	require.NoError(t, err)
	assert.True(t, created)
	assert.Equal(t, "locations.csv", got.File)
	mock.ExpectQuery(add).WillReturnError(errDown)
	_, _, err = s.AddDataHandler(ctx, h, "jane@example.com", nil)
	require.ErrorIs(t, err, errDown)

	one, none := sqlmock.NewResult(0, 1), sqlmock.NewResult(0, 0)
	mock.ExpectExec(regexp.QuoteMeta("SET enabled = $2")).WithArgs("dh1", false, "jane@example.com").WillReturnResult(one)
	require.NoError(t, s.EnableDataHandler(ctx, "dh1", false, "jane@example.com"))
	mock.ExpectExec(regexp.QuoteMeta(changeDataSQL)).WithArgs("dh1", "{}", "dev", "jane@example.com", nil).WillReturnResult(one)
	require.NoError(t, s.ChangeDataHandler(ctx, h, "jane@example.com", nil))
	mock.ExpectExec(regexp.QuoteMeta(deleteDataSQL)).WithArgs("dh1").WillReturnResult(none)
	require.ErrorIs(t, s.DeleteDataHandler(ctx, "dh1"), ErrHandlerNotFound)
	mock.ExpectExec(regexp.QuoteMeta(deleteDataSQL)).WillReturnError(errDown)
	require.ErrorIs(t, s.DeleteDataHandler(ctx, "dh1"), errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func dataLoop(t *testing.T, scripts fakeScripts) (*DataEvents, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewDataEvents(db, scripts, nil), mock
}

var watched = fakeScripts{
	scripts:  map[string]*script.Script{"s1": liveScript("s1")},
	versions: map[string]*script.Version{"s1": {ID: "v1", Version: 2}},
}

// expectTaken is the start of one handler's transaction, with its cursor at
// version 4 and its file at version 7.
func expectTaken(mock sqlmock.Sqlmock, pending int) {
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("dh1"))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(takeDataSQL)).WithArgs("dh1").WillReturnRows(
		sqlmock.NewRows([]string{"s", "k", "f", "a", "e", "seen", "n", "v"}).AddRow("s1", "resource", "r1", "{dana@example.com}", "", 4, "locations.csv", 7))
	mock.ExpectQuery(regexp.QuoteMeta(pendingDataSQL)).WithArgs("s1").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(pending))
}

func versionRows(rows map[int]string, order ...int) *sqlmock.Rows {
	out := sqlmock.NewRows([]string{"version", "chain"})
	for _, v := range order {
		out.AddRow(v, rows[v])
	}
	return out
}

// TestDataEventsPass writes one run for each version past the cursor, carrying
// it, skips one the handler led to, counts one that is gone, and moves on.
func TestDataEventsPass(t *testing.T) {
	d, mock := dataLoop(t, watched)
	expectTaken(mock, 0)
	const self, other = "dh1", "dh9"
	mock.ExpectQuery(regexp.QuoteMeta(newVersionsSQL)).WithArgs("resource", "r1", 4, dataBatch).
		WillReturnRows(versionRows(map[int]string{6: "{" + self + "}", 7: "{" + other + "}"}, 6, 7))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO script_runs")).
		WithArgs(sqlmock.AnyArg(), "s1", "v1", 2, []byte(`{}`), "jane@example.com", carries(7), "{\"dh9\",\"dh1\"}", "").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(holdDataSQL)).WithArgs(sqlmock.AnyArg(), "resource", "r1", 7).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(startedDataSQL)).WithArgs("dh1", 7, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(missedDataSQL)).WithArgs("dh1", 1, 5, notKept).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(movedDataSQL)).WithArgs("dh1", 7).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("pg_notify").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, d.Pass(context.Background()))
	require.NoError(t, mock.ExpectationsWereMet())
}

// carries matches the run.data of a run for one version.
type carries int

func (c carries) Match(v driver.Value) bool {
	raw, ok := v.([]byte)
	var got map[string]any
	return ok && json.Unmarshal(raw, &got) == nil && assert.ObjectsAreEqual(map[string]any{
		"reference": "mcp:resource:r1", "kind": "resource", "name": "locations.csv", "version": float64(c), "handler": "dh1", "approvers": []any{"dana@example.com"},
	}, got)
}

// TestDataEventsStartNothing leaves a full queue where it is, another replica's
// handler to it, and says why a script that is off ran nothing.
func TestDataEventsStartNothing(t *testing.T) {
	ctx := context.Background()
	d, mock := dataLoop(t, watched)
	expectTaken(mock, DefaultMaxQueued)
	mock.ExpectCommit()
	require.NoError(t, d.Pass(ctx))
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("dh1"))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(takeDataSQL)).WillReturnError(sql.ErrNoRows)
	mock.ExpectCommit()
	require.NoError(t, d.Pass(ctx))
	require.NoError(t, mock.ExpectationsWereMet())

	off := liveScript("s1")
	off.Enabled = false
	d, mock = dataLoop(t, fakeScripts{scripts: map[string]*script.Script{"s1": off}, versions: watched.versions})
	expectTaken(mock, 0)
	mock.ExpectQuery(regexp.QuoteMeta(newVersionsSQL)).WillReturnRows(versionRows(map[int]string{5: "{}", 6: "{}", 7: "{}"}, 5, 6, 7))
	mock.ExpectExec(regexp.QuoteMeta(missedDataSQL)).WithArgs("dh1", 3, 7, "the script is disabled").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(movedDataSQL)).WithArgs("dh1", 7).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, d.Pass(ctx))
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestDataEventsKeepAVersionTheyCouldNotStart: whatever fails, the whole
// handler is rolled back, so its cursor has not moved and the next pass tries
// the same versions.
func TestDataEventsKeepAVersionTheyCouldNotStart(t *testing.T) {
	ok := sqlmock.NewResult(0, 1)
	writes := []string{"INSERT INTO script_runs", holdDataSQL, startedDataSQL, missedDataSQL, movedDataSQL}
	steps := make([]func(mock sqlmock.Sqlmock, fail bool), 0, 1+len(writes))
	steps = append(steps, func(m sqlmock.Sqlmock, fail bool) {
		e := m.ExpectQuery(regexp.QuoteMeta(newVersionsSQL))
		if fail {
			e.WillReturnError(errDown)
			return
		}
		e.WillReturnRows(versionRows(map[int]string{7: "{}"}, 7))
	})
	for _, statement := range writes {
		steps = append(steps, func(m sqlmock.Sqlmock, fail bool) {
			e := m.ExpectExec(regexp.QuoteMeta(statement))
			if fail {
				e.WillReturnError(errDown)
				return
			}
			e.WillReturnResult(ok)
		})
	}
	for at := range steps {
		d, mock := dataLoop(t, watched)
		expectTaken(mock, 0)
		for i := 0; i <= at; i++ {
			steps[i](mock, i == at)
		}
		mock.ExpectRollback()
		require.ErrorIs(t, d.Pass(context.Background()), errDown, "step %d", at)
		require.NoError(t, mock.ExpectationsWereMet(), "step %d", at)
	}

	for name, rows := range map[string]*sqlmock.Rows{
		"a version that does not read": sqlmock.NewRows([]string{"v", "c"}).AddRow("seven", "{}"),
		"versions cut off":             versionRows(map[int]string{6: "{}", 7: "{}"}, 6, 7).RowError(1, errDown),
	} {
		d, mock := dataLoop(t, watched)
		expectTaken(mock, 0)
		mock.ExpectQuery(regexp.QuoteMeta(newVersionsSQL)).WillReturnRows(rows)
		mock.ExpectRollback()
		require.Error(t, d.Pass(context.Background()), name)
	}

	broken := watched
	broken.err = errDown
	d, mock := dataLoop(t, broken)
	expectTaken(mock, 0)
	mock.ExpectQuery(regexp.QuoteMeta(newVersionsSQL)).WillReturnRows(versionRows(map[int]string{7: "{}"}, 7))
	mock.ExpectRollback()
	require.ErrorIs(t, d.Pass(context.Background()), errDown)
}

func TestDataEventsLook(t *testing.T) {
	for name, rows := range map[string]*sqlmock.Rows{
		"an id that does not read": sqlmock.NewRows([]string{"id"}).AddRow(nil),
		"a list cut off":           sqlmock.NewRows([]string{"id"}).AddRow("dh1").AddRow("dh2").RowError(1, errDown),
	} {
		d, mock := dataLoop(t, watched)
		mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnRows(rows)
		require.Error(t, d.Pass(context.Background()), name)
	}
	d, mock := dataLoop(t, watched)
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnError(errDown)
	require.ErrorIs(t, d.Pass(context.Background()), errDown)
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("dh1"))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(takeDataSQL)).WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, d.Pass(context.Background()), errDown)
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("dh1"))
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(takeDataSQL)).WillReturnRows(
		sqlmock.NewRows([]string{"s", "k", "f", "a", "e", "seen", "n", "v"}).AddRow("s1", "resource", "r1", "{}", "", 4, "locations.csv", 7))
	mock.ExpectQuery(regexp.QuoteMeta(pendingDataSQL)).WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorIs(t, d.Pass(context.Background()), errDown)
}

// TestDataEventsLoop starts once, looks at once, and stops once.
func TestDataEventsLoop(t *testing.T) {
	assert.Nil(t, NewDataEvents(nil, watched, nil))
	var none *DataEvents
	none.Start(context.Background())
	none.Stop()

	d, mock := dataLoop(t, watched)
	d.Stop()
	looked := make(chan struct{})
	mock.ExpectQuery(regexp.QuoteMeta(dueDataSQL)).WithArgs(signal(looked)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	d.Start(context.Background())
	d.Start(context.Background())
	<-looked
	d.Stop()
	d.Stop()
	require.NoError(t, mock.ExpectationsWereMet())
}

// signal matches any argument and says it was asked with one.
type signal chan struct{}

func (s signal) Match(driver.Value) bool {
	close(s)
	return true
}

func TestDataValueNamesNobody(t *testing.T) {
	assert.Equal(t, []string{}, DataValue("dh1", approval.File{Kind: approval.FileAsset, ID: "a1", Name: "Store map", Version: 3}, nil)[KeyApprovers])
}
