package appwire

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

const outboxJSON = `{"input":"postgres","postgres":{"connection":"orders","mode":"outbox","table":"orders_prod.signups_outbox"}}`

// A source is waiting only when it is a disabled postgres outbox source on
// the application's connection whose outbox cannot be read (#3152).
func TestOutboxes_Waiting(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	pg := postgreskit.NewMulti(postgreskit.MultiConfig{DefaultName: "x"})
	t.Cleanup(func() { _ = pg.Close() })
	reg := registry.NewRegistry()
	require.NoError(t, reg.Register(pg))
	o := outboxes{db: db, reg: reg}
	q := "SELECT enabled, config FROM webhook_sources WHERE name"
	row := func(enabled bool, cfg string) {
		mock.ExpectQuery(q).WithArgs("signups").WillReturnRows(sqlmock.NewRows([]string{"enabled", "config"}).AddRow(enabled, []byte(cfg)))
	}

	mock.ExpectQuery(q).WithArgs("signups").WillReturnRows(sqlmock.NewRows([]string{"enabled", "config"}))
	_, ok, err := o.Waiting(ctx, "signups", "orders")
	require.NoError(t, err)
	assert.False(t, ok, "no such source")

	mock.ExpectQuery(q).WithArgs("signups").WillReturnError(errors.New("down"))
	_, _, err = o.Waiting(ctx, "signups", "orders")
	require.ErrorContains(t, err, "reading webhook source")

	row(false, "{")
	_, _, err = o.Waiting(ctx, "signups", "orders")
	require.ErrorContains(t, err, "reading webhook source config")

	row(true, outboxJSON)
	_, ok, _ = o.Waiting(ctx, "signups", "orders")
	assert.False(t, ok, "an enabled source waits for nothing")

	row(false, outboxJSON)
	_, ok, _ = o.Waiting(ctx, "signups", "billing")
	assert.False(t, ok, "a source on another connection")

	row(false, outboxJSON)
	table, ok, err := o.Waiting(ctx, "signups", "orders")
	require.NoError(t, err)
	assert.True(t, ok, "the toolkit cannot read an outbox on a connection it does not serve")
	assert.Equal(t, "orders_prod.signups_outbox", table)

	row(false, outboxJSON)
	_, ok, _ = outboxes{db: db, reg: registry.NewRegistry()}.Waiting(ctx, "signups", "orders")
	assert.False(t, ok, "with no toolkit nothing is read")

	mock.ExpectExec("UPDATE webhook_sources SET enabled = TRUE").WithArgs("signups").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, o.Enable(ctx, "signups"))
	mock.ExpectExec("UPDATE webhook_sources SET enabled = TRUE").WithArgs("signups").WillReturnError(errors.New("down"))
	require.ErrorContains(t, o.Enable(ctx, "signups"), "enabling webhook source")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRunningJob(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	find := runningJob(db)
	q := "FROM script_runs r"

	mock.ExpectQuery(q).WithArgs("app_shop", "staging").WillReturnRows(sqlmock.NewRows([]string{"name"}))
	got, err := find(ctx, "app_shop", "staging")
	require.NoError(t, err)
	assert.Empty(t, got)

	mock.ExpectQuery(q).WithArgs("app_shop", "prod").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("nightly-sync, started 2026-12-17 02:00 UTC"))
	got, err = find(ctx, "app_shop", "prod")
	require.NoError(t, err)
	assert.Equal(t, "nightly-sync, started 2026-12-17 02:00 UTC", got)

	mock.ExpectQuery(q).WillReturnError(errors.New("down"))
	_, err = find(ctx, "app_shop", "prod")
	require.ErrorContains(t, err, "reading running runs")
	require.NoError(t, mock.ExpectationsWereMet())
}
