package appvars

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

const (
	readersSQL = "FROM application_parts p"
	secretsSQL = "FROM gateway_secrets"
)

func TestList(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	a := &application.Application{ID: "app_1", Name: "shop"}
	vars := []application.Variable{
		{Name: "KEY", Value: "Bearer {{secret:erp-key}}"},
		{Name: "KEY", Environment: "prod", Value: "{{secret:gone}}"},
		{Name: "BASE", Value: "https://erp.example.com", UpdatedBy: "dana@example.com"},
	}
	mock.ExpectQuery(readersSQL).WithArgs("app_1").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "source"}).
		AddRow("s1", "Send orders", `platform.env("KEY") platform.env('BASE')`).
		AddRow("s2", "Clean up", `platform.env("KEY")`))
	mock.ExpectQuery(secretsSQL).WithArgs(pq.Array([]string{"erp-key", "gone"}), sqlmock.AnyArg(), "app_1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("erp-key").AddRow("a-secret-nothing-names"))
	got, err := List(context.Background(), db, a, vars)
	require.NoError(t, err)
	require.Len(t, got, 2)

	base, key := got[0], got[1]
	assert.Equal(t, "BASE", base.Name, "they are in the order of their names")
	assert.Equal(t, "dana@example.com", base.Values[0].UpdatedBy)
	assert.NotNil(t, base.Values[0].Secrets)
	assert.Equal(t, []Reader{{ID: "s1", Name: "Send orders"}}, base.ReadBy)
	require.Len(t, key.Values, 2)
	assert.Equal(t, []Secret{{Name: "erp-key", Exists: true}}, key.Values[0].Secrets)
	assert.Equal(t, []Secret{{Name: "gone"}}, key.Values[1].Secrets, "a deleted secret is told")
	assert.Len(t, key.ReadBy, 2)
	assert.Equal(t, application.VariableVersion(vars, "KEY"), key.Version)
}

// No value names a secret, so none are looked up, and a variable nothing reads
// has an empty list.
func TestListWithoutSecrets(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery(readersSQL).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "source"}))
	got, err := List(context.Background(), db, &application.Application{}, []application.Variable{{Name: "A", Value: "b"}})
	require.NoError(t, err)
	assert.Equal(t, []Reader{}, got[0].ReadBy)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A list that could not be read whole is an error, never a list that says a
// secret is gone or that nothing reads a variable.
func TestListThatCannotBeRead(t *testing.T) {
	lost := errors.New("connection lost")
	readers := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id", "name", "source"}) }
	for name, expect := range map[string]func(sqlmock.Sqlmock){
		"readers": func(m sqlmock.Sqlmock) { m.ExpectQuery(readersSQL).WillReturnError(lost) },
		"some readers": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(readersSQL).WillReturnRows(readers().AddRow("s", "n", "").RowError(0, lost))
		},
		"secrets": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(readersSQL).WillReturnRows(readers())
			m.ExpectQuery(secretsSQL).WillReturnError(lost)
		},
		"some secrets": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(readersSQL).WillReturnRows(readers())
			m.ExpectQuery(secretsSQL).WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("erp-key").RowError(0, lost))
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			expect(mock)
			_, err = List(context.Background(), db, &application.Application{}, []application.Variable{{Name: "A", Value: "{{secret:erp-key}}"}})
			require.ErrorIs(t, err, lost)
		})
	}
}
