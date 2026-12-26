package appdbcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

var errDown = errors.New("db down")

// database answers each statement with rows, and keeps the last one.
type database struct {
	rows  [][]any
	err   error
	asked postgres.Statement
}

func (d *database) Query(_ context.Context, s postgres.Statement) (*postgres.Result, error) {
	d.asked = s
	return &postgres.Result{Rows: d.rows}, d.err
}

func TestNamesAreFound(t *testing.T) {
	d := &database{rows: [][]any{{`[{"schema":"public","table":"orders","column":"","type":"table","text":"orders"},{"schema":"public","table":"orders","column":"id","type":"bigint","text":"id"}]`}}}
	names, more, err := Names(context.Background(), d, "store", "  ord ")
	require.NoError(t, err)
	assert.False(t, more)
	require.Len(t, names, 2)
	assert.Equal(t, Name{Schema: "public", Table: "orders", Column: "id", Type: "bigint", Text: "id"}, names[1])
	assert.Equal(t, []any{"ord", MaxNames + 1}, d.asked.Params, "one more is asked for than is answered")
	assert.Equal(t, "store", d.asked.Connection)
}

func TestThereAreMoreNamesThanAreAnswered(t *testing.T) {
	for n, more := range map[int]bool{MaxNames: false, MaxNames + 1: true} {
		raw, err := json.Marshal(make([]Name, n))
		require.NoError(t, err)
		names, got, err := Names(context.Background(), &database{rows: [][]any{{string(raw)}}}, "store", "")
		require.NoError(t, err)
		assert.Len(t, names, MaxNames)
		assert.Equal(t, more, got, n)
	}
}

func TestAnAnswerThatIsNoList(t *testing.T) {
	for says, d := range map[string]*database{
		"db down": {err: errDown}, "did not answer with a list": {}, "could not be read": {rows: [][]any{{nil}}},
	} {
		_, _, err := Names(context.Background(), d, "store", "")
		require.ErrorContains(t, err, says)
		_, err = Schemas(context.Background(), d, nil, "store", "ledger")
		require.ErrorContains(t, err, says)
	}
}

func TestSchemasWithWhoHasThem(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	const query = "WITH kept AS"
	cols := []string{"schema", "migrations", "id", "name", "environments"}
	d := &database{rows: [][]any{{`[{"name":"public","exists":true,"tables":11},{"name":"spare","exists":true,"tables":0}]`}}}
	mock.ExpectQuery(query).WithArgs("store").WillReturnRows(sqlmock.NewRows(cols).
		AddRow("public", 8, "app_1", "store-app", "{prod}").AddRow("next", 8, "app_1", "store-app", "{test,stage}").AddRow("old", 3, "", "", "{}"))
	got, err := Schemas(context.Background(), d, db, "store", "ledger")
	require.NoError(t, err)
	assert.Equal(t, []Schema{
		{Name: "next", Migrations: 8, Application: &Holder{ID: "app_1", Name: "store-app", Environments: []string{"test", "stage"}}},
		{Name: "old", Migrations: 3},
		{Name: "public", Exists: true, Tables: 11, Migrations: 8, Application: &Holder{ID: "app_1", Name: "store-app", Environments: []string{"prod"}}},
		{Name: "spare", Exists: true},
	}, got)
	assert.Equal(t, []any{"ledger"}, d.asked.Params, "the schema of the record is not one of them")

	mock.ExpectQuery(query).WillReturnError(errDown)
	_, err = Schemas(context.Background(), d, db, "store", "ledger")
	require.ErrorIs(t, err, errDown)
	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows(cols).AddRow("public", "many", "", "", "{}"))
	_, err = Schemas(context.Background(), d, db, "store", "ledger")
	require.Error(t, err)
	mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows(cols).AddRow("public", 1, "", "", "{}").RowError(0, errDown))
	_, err = Schemas(context.Background(), d, db, "store", "ledger")
	require.ErrorIs(t, err, errDown)
}
