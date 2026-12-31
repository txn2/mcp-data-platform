package conncalls

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/nojit/nojittest"
)

var (
	noon    = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	columns = []string{"id", "at", "email", "persona", "tool", "kind", "sent", "large", "not_kept", "ok", "waited", "handlers"}
)

func TestEach(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	since := noon.Add(-24 * time.Hour)
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WithArgs("shop", since, Most+1, largest, largestValue).WillReturnRows(sqlmock.NewRows(columns).
		AddRow("c1", noon, "dana@example.com", "analyst", "api_invoke_endpoint", "api", []byte(`{"path":"/orders","method":"GET"}`), false, false, true, false, nil).
		AddRow("c2", noon.Add(-time.Hour), "", "", "api_invoke_endpoint", "api", []byte(`{"method":"POST"}`), true, false, false, false, nil).
		AddRow("c3", noon.Add(-2*time.Hour), "", "", "api_invoke_endpoint", "api", []byte(`{"method":"POST"}`), false, true, false, true, nil).
		AddRow("c4", noon.Add(-3*time.Hour), "", "", "api_invoke_endpoint", "api", nil, nil, false, true, false, []byte(`"no list"`)))
	mock.ExpectCommit()
	var got []Call
	read, err := Each(t.Context(), db, "shop", since, func(c Call) { got = append(got, c) })
	require.NoError(t, err)
	assert.Equal(t, Read{Calls: 4, All: true, Oldest: since}, read, "all of the time asked about was read")
	require.Len(t, got, 4)
	assert.Equal(t, "/orders", got[0].Args["path"])
	assert.Equal(t, []bool{true, false, false, true}, []bool{got[0].Whole, got[1].Whole, got[2].Whole, got[3].Whole},
		"what was too large, and what the connection does not keep, is not whole")
	assert.True(t, got[2].Waited)
	assert.NotNil(t, got[3].Args, "a call that sent nothing has no arguments")
	assert.Empty(t, got[3].Runs)
}

func TestEachStopsAtTheMost(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	rows := sqlmock.NewRows(columns)
	for i := range 3 {
		rows.AddRow("c", noon.Add(-time.Duration(i)*time.Hour), "", "", "t", "api", nil, false, false, true, false, nil)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WillReturnRows(rows)
	mock.ExpectCommit()
	seen := 0
	read, err := firstOf(t.Context(), db, asked{"shop", noon.Add(-24 * time.Hour), 2}, func(Call) { seen++ })
	require.NoError(t, err)
	assert.Equal(t, 2, seen)
	assert.Equal(t, Read{Calls: 2, All: false, Oldest: noon.Add(-time.Hour)}, read, "it says how far back it got")
}

func TestEachThatCannotBeRead(t *testing.T) {
	down := errors.New("down")
	for name, answer := range map[string]func(*sqlmock.ExpectedQuery){
		"no answer": func(q *sqlmock.ExpectedQuery) { q.WillReturnError(down) },
		"half an answer": func(q *sqlmock.ExpectedQuery) {
			q.WillReturnRows(sqlmock.NewRows(columns).AddRow("c", noon, "", "", "t", "", nil, false, false, true, false, nil).RowError(0, down))
		},
		"a call it cannot": func(q *sqlmock.ExpectedQuery) {
			q.WillReturnRows(sqlmock.NewRows(columns).AddRow("c", "no time", "", "", "t", "", nil, false, false, true, false, nil))
		},
	} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		nojittest.Opens(mock)
		answer(mock.ExpectQuery("FROM audit_logs"))
		mock.ExpectRollback()
		_, err = Each(t.Context(), db, "shop", noon, func(Call) { t.Error(name) })
		assert.Error(t, err, name)
		assert.NoError(t, mock.ExpectationsWereMet(), name)
		_ = db.Close()
	}
}
