package regstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var registeredAt = time.Date(2026, 8, 20, 14, 12, 0, 0, time.UTC)

// registrationRows builds the result set the store scans, in the column order
// selectColumns declares.
func registrationRows(rows ...[]driver.Value) *sqlmock.Rows {
	out := sqlmock.NewRows([]string{
		"id", "source_kind", "source_id", "connection_name", "catalog_name",
		"schema_name", "table_name", "location", "columns", "registered_by", "registered_at",
		"follow", "repair", "follow_error", "format", "all_varchar", "headerless", "columns_given", "converted_key",
		"row_count", "conversion_state", "conversion_read_bytes", "conversion_total_bytes", "conversion_error",
		"conversion_at", "conversion_token", "columns_asked", "revision", "changed_by", "changed_at",
	})
	for _, r := range rows {
		out.AddRow(r...)
	}
	return out
}

func assetRow(id, sourceID, table string) []driver.Value {
	return []driver.Value{
		id, tableregister.KindAsset, sourceID, "scratch", "scratch", "uploads", table,
		"s3://portal-assets/artifacts/u1/" + sourceID + "/",
		[]byte(`[{"name":"store_id","type":"VARCHAR"}]`),
		"alice@example.com", registeredAt, false, false, "", tableregister.FormatCSV, false, false, false, "",
		int64(0), "", int64(0), int64(0), "", nil, "", []byte(`[]`), int64(1), "", nil,
	}
}

func TestPostgresStore_InsertAndScan(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	mock.ExpectExec("INSERT INTO table_registrations").
		WithArgs("reg_1", tableregister.KindAsset, "asset_1", "scratch", "scratch", "uploads",
			"analyst_keys", "s3://b/d/", []byte(`[{"name":"id","type":"VARCHAR"}]`),
			"alice@example.com", true, true, tableregister.FormatJSONLines, true, true, true, "k.parquet",
			int64(7), tableregister.StateConverting, int64(900), "tok", []byte(`[]`), 0, "").
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, store.Insert(context.Background(), tableregister.Registration{
		ID: "reg_1", SourceKind: tableregister.KindAsset, SourceID: "asset_1",
		Connection: "scratch", Catalog: "scratch", Schema: "uploads",
		Table: "analyst_keys", Location: "s3://b/d/",
		Columns:      []tableregister.Column{{Name: "id", Type: "VARCHAR"}},
		RegisteredBy: "alice@example.com",
		Follow:       true,
		Repair:       true,
		Format:       tableregister.FormatJSONLines,
		AllVarchar:   true,
		Headerless:   true,
		ColumnsGiven: true,
		ConvertedKey: "k.parquet",
		Rows:         7,
		State:        tableregister.StateConverting,
		TotalBytes:   900,
		Token:        "tok",
	}))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_InsertEncodesNoColumnsAsAnArray pins that an empty column
// list is written as [] rather than null: the column is NOT NULL with a []
// default, and null would be a value that default exists to avoid.
func TestPostgresStore_InsertEncodesNoColumnsAsAnArray(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectExec("INSERT INTO table_registrations").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			[]byte(`[]`), sqlmock.AnyArg(), false, false, tableregister.FormatCSV, false, false, false, "",
			int64(0), "", int64(0), "", []byte(`[]`), 0, "").
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, NewPostgresStore(db).Insert(context.Background(), tableregister.Registration{ID: "reg_1"}),
		"a registration with no format is written as the CSV every registration was before #1820")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_Relocate is the store half of a follow (#1536): the row
// moves onto the new directory with the new columns, and the failure of an
// earlier follow is cleared in the same statement.
func TestPostgresStore_Relocate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectExec("UPDATE table_registrations SET location = \\$2, columns = \\$3, format = \\$4, converted_key = \\$5, follow_error = ''").
		WithArgs("reg_1", "s3://b/v2/", []byte(`[{"name":"id","type":"VARCHAR"}]`), tableregister.FormatJSONLines, "", int64(12), "",
			false, false, false, "", 3, true, false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE table_registrations SET location").
		WithArgs("gone", "s3://b/v2/", []byte(`[]`), tableregister.FormatCSV, "", int64(0), "",
			false, false, false, "", 3, true, false).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("FROM table_registrations WHERE id").WithArgs("gone").WillReturnError(sql.ErrNoRows)

	mock.ExpectExec("UPDATE table_registrations SET location").
		WithArgs("reg_1", "s3://b/v3/", []byte(`[]`), tableregister.FormatCSV, "b/k.parquet", int64(0), "",
			false, false, false, "", 3, true, false).
		WillReturnError(errors.New("connection reset"))

	store := NewPostgresStore(db)
	require.NoError(t, store.Relocate(context.Background(), "reg_1", tableregister.Registration{
		Location: "s3://b/v2/",
		Format:   tableregister.FormatJSONLines, Columns: []tableregister.Column{{Name: "id", Type: "VARCHAR"}},
		Rows: 12, Revision: 3, Follow: true,
	}))
	assert.ErrorIs(t, store.Relocate(context.Background(), "gone", tableregister.Registration{Location: "s3://b/v2/", Revision: 3, Follow: true}), tableregister.ErrNotFound,
		"a move of a registration that is not there is reported, not swallowed")
	assert.ErrorContains(t, store.Relocate(context.Background(), "reg_1", tableregister.Registration{
		Location: "s3://b/v3/",
		Format:   tableregister.FormatCSV, ConvertedKey: "b/k.parquet", Revision: 3, Follow: true,
	}), "relocating registration")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_RecordFollowFailure keeps the reason on the row, so the
// listing can say why a following registration is behind its file.
func TestPostgresStore_RecordFollowFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectExec("UPDATE table_registrations SET follow_error = \\$2").
		WithArgs("reg_1", "the coordinator refused the statement").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE table_registrations SET follow_error").
		WithArgs("gone", "x").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE table_registrations SET follow_error").
		WithArgs("reg_1", "x").WillReturnError(errors.New("connection reset"))

	store := NewPostgresStore(db)
	require.NoError(t, store.RecordFollowFailure(context.Background(), "reg_1", "the coordinator refused the statement"))
	assert.ErrorIs(t, store.RecordFollowFailure(context.Background(), "gone", "x"), tableregister.ErrNotFound)
	assert.ErrorContains(t, store.RecordFollowFailure(context.Background(), "reg_1", "x"), "recording the follow failure")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_ScansTheFollowState reads the follow columns and the
// repair choice back. All three decide what a later version of the file does
// to the table, and none of them is derivable from the rest of the row.
func TestPostgresStore_ScansTheFollowState(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	row := assetRow("reg_1", "asset_1", "analyst_keys")
	row[11], row[12], row[13], row[15] = true, true, "the coordinator refused the statement", true
	row[16], row[17], row[18] = true, true, "artifacts/u1/asset_1/_tables/reg_1/data.parquet"
	mock.ExpectQuery("SELECT (.+) FROM table_registrations WHERE id").
		WithArgs("reg_1").WillReturnRows(registrationRows(row))

	got, err := NewPostgresStore(db).Get(context.Background(), "reg_1")
	require.NoError(t, err)
	assert.True(t, got.Follow)
	assert.True(t, got.Repair)
	assert.Equal(t, "the coordinator refused the statement", got.FollowError)
	assert.True(t, got.AllVarchar, "a JSON-lines registration made before typed columns keeps its rule")
	assert.True(t, got.Headerless, "a CSV read with no header line is read so at every follow (#3146)")
	assert.True(t, got.ColumnsGiven, "named columns are kept across versions (#3146)")
	assert.Equal(t, "artifacts/u1/asset_1/_tables/reg_1/data.parquet", got.ConvertedKey,
		"the converted file is known so it can be removed with the table (#3147)")
}

// TestPostgresStore_InsertNameCollision pins the race between the registrar's
// "is this name free" check and this write. It must not surface as a bare
// constraint violation.
func TestPostgresStore_InsertNameCollision(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectExec("INSERT INTO table_registrations").
		WillReturnError(&pq.Error{Code: uniqueViolation})

	err = NewPostgresStore(db).Insert(context.Background(), tableregister.Registration{ID: "reg_1"})
	assert.ErrorIs(t, err, tableregister.ErrNameTaken)
}

func TestPostgresStore_Get(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	mock.ExpectQuery("SELECT .* FROM table_registrations WHERE id = ").
		WithArgs("reg_1").
		WillReturnRows(registrationRows(assetRow("reg_1", "asset_1", "analyst_keys")))

	reg, err := store.Get(context.Background(), "reg_1")
	require.NoError(t, err)
	assert.Equal(t, "scratch.uploads.analyst_keys", reg.QualifiedName())
	assert.Equal(t, []tableregister.Column{{Name: "store_id", Type: "VARCHAR"}}, reg.Columns)
	assert.Equal(t, registeredAt, reg.RegisteredAt.UTC())

	mock.ExpectQuery("SELECT .* FROM table_registrations WHERE id = ").
		WithArgs("missing").
		WillReturnRows(registrationRows())
	_, err = store.Get(context.Background(), "missing")
	assert.ErrorIs(t, err, tableregister.ErrNotFound)
}

// TestPostgresStore_ByNameFreeNameIsNotAnError: the caller is asking whether
// the name is taken, and "no" is an answer rather than a failure.
func TestPostgresStore_ByName(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	mock.ExpectQuery("SELECT .* FROM table_registrations").
		WithArgs("scratch", "scratch", "uploads", "analyst_keys").
		WillReturnRows(registrationRows(assetRow("reg_1", "asset_1", "analyst_keys")))
	reg, err := store.ByName(context.Background(), "scratch", "scratch", "uploads", "analyst_keys")
	require.NoError(t, err)
	require.NotNil(t, reg)
	assert.Equal(t, "alice@example.com", reg.RegisteredBy)

	mock.ExpectQuery("SELECT .* FROM table_registrations").
		WillReturnRows(registrationRows())
	reg, err = store.ByName(context.Background(), "scratch", "scratch", "uploads", "free")
	require.NoError(t, err)
	assert.Nil(t, reg)
}

func TestPostgresStore_BySource(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectQuery("SELECT .* FROM table_registrations").
		WithArgs(tableregister.KindAsset, "asset_1").
		WillReturnRows(registrationRows(
			assetRow("reg_1", "asset_1", "analyst_keys"),
			assetRow("reg_2", "asset_1", "analyst_keys_dev"),
		))

	regs, err := NewPostgresStore(db).BySource(context.Background(), tableregister.KindAsset, "asset_1")
	require.NoError(t, err)
	assert.Len(t, regs, 2)
}

// TestPostgresStore_ForSources is the batch read a page of search hits uses:
// one query for the page, keyed back by source id.
func TestPostgresStore_ForSources(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	mock.ExpectQuery("SELECT .* FROM table_registrations").
		WithArgs(tableregister.KindAsset, pq.Array([]string{"asset_1", "asset_2"})).
		WillReturnRows(registrationRows(
			assetRow("reg_1", "asset_1", "analyst_a"),
			assetRow("reg_2", "asset_2", "analyst_b"),
			assetRow("reg_3", "asset_1", "analyst_c"),
		))

	got, err := store.ForSources(context.Background(), tableregister.KindAsset, []string{"asset_1", "asset_2"})
	require.NoError(t, err)
	assert.Len(t, got["asset_1"], 2)
	assert.Len(t, got["asset_2"], 1)

	// No ids means no query at all, not a query matching everything.
	empty, err := store.ForSources(context.Background(), tableregister.KindAsset, nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_Delete pins that a delete matching nothing is reported:
// the caller named a specific registration, and silence would read as success
// on an id that was never there.
func TestPostgresStore_Delete(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	mock.ExpectExec("DELETE FROM table_registrations").
		WithArgs("reg_1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, store.Delete(context.Background(), "reg_1"))

	mock.ExpectExec("DELETE FROM table_registrations").
		WithArgs("gone").WillReturnResult(sqlmock.NewResult(0, 0))
	assert.ErrorIs(t, store.Delete(context.Background(), "gone"), tableregister.ErrNotFound)
}

func TestPostgresStore_ReadErrorsAreWrapped(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	store := NewPostgresStore(db)
	boom := errors.New("connection refused")

	mock.ExpectQuery("SELECT .* FROM table_registrations").WillReturnError(boom)
	_, err = store.Get(context.Background(), "reg_1")
	assert.ErrorIs(t, err, boom)

	mock.ExpectQuery("SELECT .* FROM table_registrations").WillReturnError(boom)
	_, err = store.BySource(context.Background(), tableregister.KindAsset, "asset_1")
	assert.ErrorIs(t, err, boom)

	mock.ExpectExec("DELETE FROM table_registrations").WillReturnError(boom)
	assert.ErrorIs(t, store.Delete(context.Background(), "reg_1"), boom)
}

// TestListPredicate_ScopesToTheConnectionsACallerReaches is the boundary the
// whole listing rests on. An administrator's filter binds no connection
// argument at all; everyone else's binds exactly what they reach, and a
// persona granted nothing binds an empty array -- which matches no row, rather
// than every row.
func TestListPredicate_ScopesToTheConnectionsACallerReaches(t *testing.T) {
	admin, adminArgs := listPredicate(tableregister.Filter{AllConnections: true})
	assert.Empty(t, admin, "an administrator's listing carries no connection predicate")
	assert.Empty(t, adminArgs)

	scoped, scopedArgs := listPredicate(tableregister.Filter{Connections: []string{"scratch"}})
	assert.Contains(t, scoped, "connection_name = ANY($1)")
	assert.Equal(t, []any{pq.Array([]string{"scratch"})}, scopedArgs)

	none, noneArgs := listPredicate(tableregister.Filter{})
	assert.Contains(t, none, "connection_name = ANY($1)",
		"a persona granted no connection still binds the predicate, so it matches nothing")
	assert.Equal(t, []any{pq.Array([]string(nil))}, noneArgs)
}

// TestListPredicate_NumbersEveryPlaceholderInOrder: the clauses are assembled
// from whichever facets were named, so the placeholder numbers have to follow
// the arguments rather than the facet's position in the struct.
func TestListPredicate_NumbersEveryPlaceholderInOrder(t *testing.T) {
	where, args := listPredicate(tableregister.Filter{
		Connections: []string{"scratch"}, SourceKind: tableregister.KindResource, Query: "sales",
	})

	assert.Contains(t, where, "connection_name = ANY($1)")
	assert.Contains(t, where, "source_kind = $2")
	assert.Contains(t, where, "ILIKE $3")
	require.Len(t, args, 3)
	assert.Equal(t, tableregister.KindResource, args[1])
	assert.Equal(t, "%sales%", args[2])
}

// TestListPredicate_NeutralizesLikeMetacharacters: table names here are
// slugified, so an underscore is in most of them. Passing a typed "_" through
// as a wildcard would match tables the reader never searched for, and a lone
// "%" would list the whole schema.
func TestListPredicate_NeutralizesLikeMetacharacters(t *testing.T) {
	_, args := listPredicate(tableregister.Filter{AllConnections: true, Query: "sales_q1"})
	require.Len(t, args, 1)
	assert.Equal(t, `%sales\_q1%`, args[0])

	_, args = listPredicate(tableregister.Filter{AllConnections: true, Query: "%"})
	assert.Equal(t, `%\%%`, args[0])
}

// TestPostgresStore_List pages the cross-source read and counts under the same
// predicate, so a pager shows the rows this caller may see rather than the
// rows that exist.
func TestPostgresStore_List(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectQuery("SELECT COUNT").
		WithArgs(pq.Array([]string{"scratch"})).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(7))
	mock.ExpectQuery("SELECT .* FROM table_registrations").
		WithArgs(pq.Array([]string{"scratch"}), 2, 4).
		WillReturnRows(registrationRows(
			assetRow("reg_1", "asset_1", "analyst_a"),
			assetRow("reg_2", "asset_2", "analyst_b"),
		))

	page, total, err := NewPostgresStore(db).List(context.Background(), tableregister.Filter{
		Connections: []string{"scratch"}, Limit: 2, Offset: 4,
	})
	require.NoError(t, err)
	assert.Equal(t, 7, total)
	assert.Len(t, page, 2)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestPostgresStore_ListSkipsThePageWhenNothingMatches: a count of zero is the
// whole answer, and running the page query anyway would be a second round trip
// for a result already known to be empty.
func TestPostgresStore_ListSkipsThePageWhenNothingMatches(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup

	mock.ExpectQuery("SELECT COUNT").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	page, total, err := NewPostgresStore(db).List(context.Background(), tableregister.Filter{AllConnections: true})
	require.NoError(t, err)
	assert.Zero(t, total)
	assert.Empty(t, page)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestFilterEffectiveLimit keeps a listing bounded: a caller who names no page
// size gets the default, and one who asks for the whole table gets the cap.
func TestFilterEffectiveLimit(t *testing.T) {
	assert.Equal(t, tableregister.DefaultListLimit, tableregister.Filter{}.EffectiveLimit())
	assert.Equal(t, tableregister.DefaultListLimit, tableregister.Filter{Limit: -3}.EffectiveLimit())
	assert.Equal(t, 25, tableregister.Filter{Limit: 25}.EffectiveLimit())
	assert.Equal(t, tableregister.MaxListLimit, tableregister.Filter{Limit: 100_000}.EffectiveLimit())
}

// TestPostgresStore_ListReportsFailedReads. A listing that could not be read
// has to say so: answered as an empty page it would read as "nothing is
// registered", which is the one thing this surface exists to establish.
func TestPostgresStore_ListReportsFailedReads(t *testing.T) {
	t.Run("the count", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup

		mock.ExpectQuery("SELECT COUNT").WillReturnError(errors.New("connection refused"))

		_, _, err = NewPostgresStore(db).List(context.Background(), tableregister.Filter{AllConnections: true})
		require.Error(t, err)
	})

	t.Run("the page", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup

		mock.ExpectQuery("SELECT COUNT").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectQuery("SELECT .* FROM table_registrations").
			WillReturnError(errors.New("connection refused"))

		_, _, err = NewPostgresStore(db).List(context.Background(), tableregister.Filter{AllConnections: true})
		require.Error(t, err)
	})

	t.Run("a row", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer db.Close() //nolint:errcheck // test cleanup

		mock.ExpectQuery("SELECT COUNT").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectQuery("SELECT .* FROM table_registrations").
			WillReturnRows(registrationRows([]driver.Value{
				"reg_1", tableregister.KindAsset, "asset_1", "scratch", "scratch", "uploads", "t",
				"s3://b/d/", []byte("not json"), "alice@example.com", registeredAt, false, false, "", tableregister.FormatCSV, false,
				false, false, "", int64(0), "", int64(0), int64(0), "", nil, "", []byte(`[]`), int64(1), "", nil,
			}))

		_, _, err = NewPostgresStore(db).List(context.Background(), tableregister.Filter{AllConnections: true})
		require.Error(t, err)
	})
}

// TestListPredicate_FiltersBySourceAndPersona covers #2136's listing filters:
// one source by kind and id, and a persona by the prefix its tables carry,
// with the underscore matched as itself.
func TestListPredicate_FiltersBySourceAndPersona(t *testing.T) {
	where, args := listPredicate(tableregister.Filter{
		AllConnections: true, SourceKind: "resource", SourceID: "r1", Persona: "Data Analyst",
	})
	assert.Equal(t, ` WHERE source_kind = $1 AND source_id = $2 AND table_name LIKE $3 ESCAPE '\'`, where)
	assert.Equal(t, []any{"resource", "r1", `data\_analyst\_%`}, args)

	where, args = listPredicate(tableregister.Filter{AllConnections: true, Persona: "!!"})
	assert.Empty(t, where, "a persona that slugs to nothing filters nothing")
	assert.Empty(t, args)
}

// TestPostgresStore_Conversion: a claim makes a conversion the one the record
// waits on, a report counts only for that one, and a conversion's state and
// heartbeat are read back.
func TestPostgresStore_Conversion(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	ctx := context.Background()
	store := NewPostgresStore(db)

	mock.ExpectExec("UPDATE table_registrations SET conversion_state = 'converting', conversion_token = \\$2").
		WithArgs("reg_1", "tok", int64(900), "sam@example.com", true, false, 3).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE table_registrations SET conversion_state").
		WithArgs("gone", "tok", int64(0), "", false, false, 0).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("FROM table_registrations WHERE id").WithArgs("gone").WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("UPDATE table_registrations SET conversion_state").
		WithArgs("reg_1", "tok", int64(0), "", false, false, 0).WillReturnError(errors.New("connection reset"))
	require.NoError(t, store.ClaimConversion(ctx, "reg_1", tableregister.Claim{
		Token: "tok", Total: 900, Follow: true, By: "sam@example.com", Revision: 3,
	}))
	require.ErrorIs(t, store.ClaimConversion(ctx, "gone", tableregister.Claim{Token: "tok"}), tableregister.ErrNotFound)
	require.ErrorContains(t, store.ClaimConversion(ctx, "reg_1", tableregister.Claim{Token: "tok"}), "claiming the conversion")

	report := tableregister.Conversion{State: tableregister.StateConverting, ReadBytes: 300, TotalBytes: 900, Token: "tok"}
	mock.ExpectExec("WHERE id = \\$1 AND conversion_token = \\$2 AND conversion_state = 'converting'").
		WithArgs("reg_1", "tok", tableregister.StateConverting, int64(300), int64(900), "").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE table_registrations SET conversion_state").
		WithArgs("reg_1", "tok", tableregister.StateConverting, int64(300), int64(900), "").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE table_registrations SET conversion_state").
		WithArgs("reg_1", "tok", tableregister.StateConverting, int64(300), int64(900), "").
		WillReturnError(errors.New("connection reset"))
	mock.ExpectExec("UPDATE table_registrations SET conversion_state").
		WithArgs("reg_1", "tok", tableregister.StateConverting, int64(300), int64(900), "").
		WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	ok, err := store.ReportConversion(ctx, "reg_1", report)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = store.ReportConversion(ctx, "reg_1", report)
	require.NoError(t, err)
	assert.False(t, ok, "a conversion another took the place of is no longer waited on")
	_, err = store.ReportConversion(ctx, "reg_1", report)
	require.ErrorContains(t, err, "reporting the conversion")
	_, err = store.ReportConversion(ctx, "reg_1", report)
	require.ErrorContains(t, err, "reporting the conversion")

	at := registeredAt.Add(time.Minute)
	row := assetRow("reg_1", "asset_1", "analyst_keys")
	row[19], row[20], row[21], row[22], row[23], row[24], row[25] = int64(5), tableregister.StateConverting,
		int64(300), int64(900), "", at, "tok"
	mock.ExpectQuery("SELECT .* FROM table_registrations WHERE id").WithArgs("reg_1").
		WillReturnRows(registrationRows(row))
	got, err := store.Get(ctx, "reg_1")
	require.NoError(t, err)
	assert.Equal(t, tableregister.Conversion{State: tableregister.StateConverting, ReadBytes: 300, TotalBytes: 900, At: at, Token: "tok"},
		got.Conversion)
	assert.EqualValues(t, 5, got.Rows)
	assert.NoError(t, mock.ExpectationsWereMet())
}
