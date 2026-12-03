package assetsources

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

var errBoom = errors.New("boom")

func captures() []portaldomain.ProvenanceCapture {
	return []portaldomain.ProvenanceCapture{{Calls: []portaldomain.ProvenanceCall{
		{
			Kind: portaldomain.ProvenanceKindSQL, Connection: "warehouse",
			Statement: `SELECT o.id FROM hive."Sales".orders o JOIN customers c ON c.id = o.customer_id`,
		},
		{Kind: portaldomain.ProvenanceKindSQL, Connection: "warehouse", Statement: "SELECT 1 FROM hive.sales.orders"},
		{Kind: portaldomain.ProvenanceKindAPI, Connection: "crm", OperationID: "listOrders", Path: "/v1/Orders"},
		{Kind: portaldomain.ProvenanceKindGraphQL, Connection: "shop", Statement: "query { products { id } orders { id } }"},
		{Kind: portaldomain.ProvenanceKindGraphQL, Connection: "shop", Statement: "query {"},
		{Kind: "tool", Connection: "x", Statement: "SELECT 1 FROM t"},
	}}}
}

func TestDerive(t *testing.T) {
	got := Derive(captures())
	assert.ElementsMatch(t, []Source{
		{Connection: "warehouse", Kind: "sql", Target: "hive.sales.orders"},
		{Connection: "warehouse", Kind: "sql", Target: "customers"},
		{Connection: "crm", Kind: "api", Target: "listorders"},
		{Connection: "crm", Kind: "api", Target: "/v1/orders"},
		{Connection: "shop", Kind: "graphql", Target: "products"},
		{Connection: "shop", Kind: "graphql", Target: "orders"},
	}, got, "distinct, lowercased; another kind and a document that does not parse name nothing")
	assert.Empty(t, Derive(nil))
	assert.Equal(t, "a.b", TableTarget("", ` "A" `, "b"))
}

func newMock(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func TestNoteRecordsAndMarks(t *testing.T) {
	db, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectExec("INSERT INTO portal_asset_sources ").WithArgs("a1", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 6))
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WithArgs("a1", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	Note(ctx, db, "a1", captures(), true)

	// An append counts the captures it added.
	mock.ExpectExec("INSERT INTO portal_asset_sources ").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE portal_asset_sources_indexed").WithArgs("a1", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	Note(ctx, db, "a1", captures(), false)

	// A capture naming nothing writes no source but still marks.
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WithArgs("a2", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	Note(ctx, db, "a2", []portaldomain.ProvenanceCapture{{}}, true)
	Note(ctx, db, "a2", nil, false)

	// A failure is logged and left to the backfill.
	mock.ExpectExec("INSERT INTO portal_asset_sources ").WillReturnError(errBoom)
	Note(ctx, db, "a3", captures(), true)
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WillReturnError(errBoom)
	Note(ctx, db, "a4", []portaldomain.ProvenanceCapture{{}}, true)
	mock.ExpectExec("UPDATE portal_asset_sources_indexed").WillReturnError(errBoom)
	Note(ctx, db, "a5", []portaldomain.ProvenanceCapture{{}}, false)

	Note(ctx, nil, "a6", captures(), true)
	Note(ctx, db, "", captures(), true)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestBackfill(t *testing.T) {
	db, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("SELECT a.id").WithArgs(BackfillBatch).WillReturnRows(sqlmock.NewRows([]string{"id", "captures"}).
		AddRow("a1", []byte(`[{"calls":[{"kind":"sql","connection":"warehouse","statement":"SELECT 1 FROM sales.orders"}]}, 7]`)).
		AddRow("a2", []byte(`not json`)))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO portal_asset_sources ").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WithArgs("a1", 2).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WithArgs("a2", 0).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	n, err := Backfill(ctx, db)
	require.NoError(t, err)
	assert.Equal(t, int64(2), n)

	mock.ExpectQuery("SELECT a.id").WillReturnError(errBoom)
	_, err = Backfill(ctx, db)
	assert.ErrorIs(t, err, errBoom)

	mock.ExpectQuery("SELECT a.id").WillReturnRows(sqlmock.NewRows([]string{"id", "captures"}).AddRow("a3", []byte(`[]`)))
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO portal_asset_sources_indexed").WillReturnError(errBoom)
	mock.ExpectRollback()
	_, err = Backfill(ctx, db)
	assert.ErrorIs(t, err, errBoom)

	mock.ExpectQuery("SELECT a.id").WillReturnRows(sqlmock.NewRows([]string{"id", "captures"}).AddRow("a4", []byte(`[]`)))
	mock.ExpectBegin().WillReturnError(errBoom)
	_, err = Backfill(ctx, db)
	assert.ErrorIs(t, err, errBoom)
	require.NoError(t, mock.ExpectationsWereMet())
}
