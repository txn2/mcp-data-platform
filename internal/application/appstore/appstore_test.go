package appstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
)

var now = time.Unix(1700000000, 0).UTC()

func newMock(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

var appCols = []string{
	"id", "name", "description", "owner_email", "connection", "schema_name", "current_release",
	"created_by", "created_at", "updated_at", "schema_adopted_version", "schema_added_by", "schema_added_at", "contract_version", "secret_connections",
}

// appRow is application app_1, shop, at release current.
func appRow(current int) *sqlmock.Rows {
	return sqlmock.NewRows(appCols).AddRow("app_1", "shop", "", "jane@example.com", "orders", "shop", current, "jane@example.com", now, now,
		2, "jane@example.com", now, 0, "{zendesk-api}")
}

func partRows(parts ...[2]string) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"kind", "part_id", "added_by", "added_at", "release_mode"})
	for _, p := range parts {
		mode := ""
		if p[0] == "site" {
			mode = "coupled"
		}
		rows.AddRow(p[0], p[1], "jane@example.com", now, mode)
	}
	return rows
}

func unique(constraint string) error { return &pq.Error{Code: uniqueViolation, Constraint: constraint} }

// expectSave is what a save of one thing of an application begins with, and
// expectSaved what it ends with: the version it left is read and recorded.
func expectSave(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectSaved(mock sqlmock.Sqlmock, query string, rows *sqlmock.Rows) {
	mock.ExpectQuery(query).WillReturnRows(rows)
	mock.ExpectExec("INSERT INTO application_changes").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

func envRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}).
		AddRow("prod", 0, "anyone", false, "", "jane@example.com", now)
}

func TestCreate(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("INSERT INTO applications").WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(now, now))
	a := &application.Application{Name: "shop"}
	require.NoError(t, s.Create(ctx, a))
	assert.Contains(t, a.ID, "app_")
	assert.Equal(t, []application.Part{}, a.Parts)

	mock.ExpectQuery("INSERT INTO applications").WillReturnError(unique(nameConstraint))
	require.ErrorIs(t, s.Create(ctx, &application.Application{Name: "shop"}), application.ErrNameTaken)
	mock.ExpectQuery("INSERT INTO applications").WillReturnError(sql.ErrNoRows)
	require.ErrorIs(t, s.Create(ctx, &application.Application{Name: "blog"}), application.ErrNameTaken, "a site holding the name inserts no row: both answer on the pages domain")
	mock.ExpectQuery("INSERT INTO applications").WillReturnError(unique(schemaConstraint))
	require.ErrorIs(t, s.Create(ctx, &application.Application{Name: "x"}), application.ErrSchemaHeld)
	mock.ExpectQuery("INSERT INTO applications").WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.Create(ctx, &application.Application{Name: "y"}), "create application")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetAndList(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(appRow(2))
	mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows([2]string{"script", "s1"}))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
	a, err := s.Get(ctx, "app_1")
	require.NoError(t, err)
	assert.Equal(t, 2, a.CurrentRelease)
	assert.Equal(t, 2, a.SchemaAdoptedVersion)
	require.Len(t, a.Parts, 2)
	assert.Equal(t, application.Part{Kind: application.KindSchema, ID: "orders/shop", AddedBy: "jane@example.com", AddedAt: now}, a.Parts[1],
		"the schema is a part, listed last (#2539)")

	mock.ExpectQuery("FROM applications WHERE name").WillReturnRows(sqlmock.NewRows(appCols))
	_, err = s.GetByName(ctx, "nope")
	require.ErrorIs(t, err, application.ErrNotFound)
	mock.ExpectQuery("FROM applications WHERE name").WillReturnError(errors.New("down"))
	_, err = s.GetByName(ctx, "x")
	require.ErrorContains(t, err, "read application")
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(appRow(0))
	mock.ExpectQuery("FROM application_parts").WillReturnError(errors.New("down"))
	_, err = s.Get(ctx, "app_1")
	require.ErrorContains(t, err, "parts")

	mock.ExpectQuery("FROM applications ORDER BY name").WillReturnRows(appRow(0))
	mock.ExpectQuery("WHERE application_id = ANY").WillReturnRows(sqlmock.NewRows([]string{"application_id", "kind", "part_id", "added_by", "added_at", "release_mode"}).
		AddRow("app_1", "script", "s1", "jane@example.com", now, "").AddRow("app_1", "asset", "a1", "jane@example.com", now, ""))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"application_id", "name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}).
		AddRow("app_1", "prod", 0, "anyone", false, "", "jane@example.com", now))
	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Len(t, list[0].Parts, 3, "a listing carries each application's parts, its schema among them")
	mock.ExpectQuery("FROM applications ORDER BY name").WillReturnRows(appRow(0))
	mock.ExpectQuery("WHERE application_id = ANY").WillReturnError(errors.New("down"))
	_, err = s.List(ctx)
	require.Error(t, err)
	mock.ExpectQuery("FROM applications ORDER BY name").WillReturnError(errors.New("down"))
	_, err = s.List(ctx)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPage(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	count := func(n int) {
		mock.ExpectQuery(`SELECT count\(\*\) FROM applications`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(n))
	}
	count(30)
	mock.ExpectQuery(`FROM applications ORDER BY name LIMIT \$1 OFFSET \$2`).WithArgs(10, 20).WillReturnRows(appRow(0))
	mock.ExpectQuery("WHERE application_id = ANY").WillReturnRows(sqlmock.NewRows([]string{"application_id", "kind", "part_id", "added_by", "added_at", "release_mode"}))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"application_id", "name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}))
	apps, total, err := s.Page(ctx, 10, 20)
	require.NoError(t, err)
	assert.Equal(t, 30, total)
	assert.Len(t, apps, 1)

	mock.ExpectQuery(`SELECT count`).WillReturnError(errors.New("down"))
	_, _, err = s.Page(ctx, 10, 0)
	require.ErrorContains(t, err, "count applications")
	count(1)
	mock.ExpectQuery("FROM applications ORDER BY name").WillReturnError(errors.New("down"))
	_, _, err = s.Page(ctx, 10, 0)
	require.ErrorContains(t, err, "list applications")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUpdateAndDelete(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	expectSave(mock)
	mock.ExpectExec("UPDATE applications SET description").WillReturnResult(sqlmock.NewResult(0, 1))
	expectSaved(mock, "FROM applications WHERE id", appRow(0))
	require.NoError(t, s.Update(ctx, &application.Application{ID: "app_1"}))
	expectSave(mock)
	mock.ExpectExec("UPDATE applications SET description").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.Update(ctx, &application.Application{ID: "app_2"}), application.ErrNotFound)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT kind, part_id FROM application_parts").WillReturnRows(
		sqlmock.NewRows([]string{"kind", "part_id"}).AddRow("script", "s1").AddRow("asset", "a1").AddRow("source", "hook"))
	mock.ExpectExec("UPDATE scripts SET released_version = NULL").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE portal_assets SET released_version = NULL").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Delete(ctx, "app_1"))

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT kind, part_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"kind", "part_id"}))
	mock.ExpectExec("DELETE FROM applications").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.Delete(ctx, "app_9"), application.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestParts(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	p := application.Part{Kind: application.KindScript, ID: "s1", AddedBy: "jane@example.com"}
	mock.ExpectExec("INSERT INTO application_parts").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.AddPart(ctx, "app_1", p))
	mock.ExpectExec("INSERT INTO application_parts").WillReturnError(unique(partConstraint))
	require.ErrorIs(t, s.AddPart(ctx, "app_2", p), application.ErrPartTaken)
	mock.ExpectExec("INSERT INTO application_parts").WillReturnError(errors.New("down"))
	require.Error(t, s.AddPart(ctx, "app_2", p))

	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_parts").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE scripts SET released_version = NULL").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.RemovePart(ctx, "app_1", application.KindScript, "s1"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_parts").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE portal_assets SET released_version = NULL").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.RemovePart(ctx, "app_1", application.KindAsset, "a1"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_parts").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.RemovePart(ctx, "app_1", application.KindSource, "hook"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_parts").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.RemovePart(ctx, "app_1", application.KindSource, "x"), application.ErrNoPart)

	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}))
	_, err := s.Owning(ctx, "script", "s9")
	require.ErrorIs(t, err, application.ErrNotFound)
	mock.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}).AddRow("app_1"))
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(appRow(0))
	mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
	a, err := s.Owning(ctx, "script", "s1")
	require.NoError(t, err)
	assert.Equal(t, "shop", a.Name)
	require.NoError(t, mock.ExpectationsWereMet())
}

var releaseCols = []string{"number", "action", "migration_version", "restored", "changes", "note", "created_by", "created_at"}

func TestReleases(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("FROM application_releases").WillReturnRows(sqlmock.NewRows(releaseCols).
		AddRow(2, "rollback", 1, 1, []byte(`{"parts":null}`), "", "admin", now).
		AddRow(1, "release", 1, 0, []byte(`{}`), "first", "admin", now))
	mock.ExpectQuery("FROM application_release_pins").WillReturnRows(sqlmock.NewRows([]string{"number", "kind", "part_id", "version"}).
		AddRow(1, "script", "s1", 1).AddRow(2, "script", "s1", 1))
	list, err := s.Releases(ctx, "app_1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []application.PinChange{}, list[0].Changes.Parts, "an empty list is [] never null")
	assert.Equal(t, 1, list[1].PinOf("script", "s1"))

	mock.ExpectQuery("FROM application_releases").WillReturnRows(sqlmock.NewRows(releaseCols))
	_, err = s.Release(ctx, "app_1", 9)
	require.ErrorIs(t, err, application.ErrNoRelease)
	mock.ExpectQuery("FROM application_releases").WillReturnRows(sqlmock.NewRows(releaseCols).
		AddRow(1, "release", 1, 0, []byte(`not json`), "", "admin", now))
	_, err = s.Release(ctx, "app_1", 1)
	require.Error(t, err)
	mock.ExpectQuery("FROM application_releases").WillReturnRows(sqlmock.NewRows(releaseCols).
		AddRow(1, "release", 1, 0, []byte(`{}`), "", "admin", now))
	mock.ExpectQuery("FROM application_release_pins").WillReturnRows(sqlmock.NewRows([]string{"number", "kind", "part_id", "version"}).
		AddRow(1, "asset", "a1", 3))
	rel, err := s.Release(ctx, "app_1", 1)
	require.NoError(t, err)
	assert.Equal(t, 3, rel.PinOf("asset", "a1"))
	mock.ExpectQuery("FROM application_releases").WillReturnError(errors.New("down"))
	_, err = s.Releases(ctx, "app_1")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRecord(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	rel := application.Release{
		Action: "release", CreatedBy: "admin",
		Pins: []application.Pin{{Kind: "script", PartID: "s1", Version: 2}},
	}

	lockApp := func(next int) {
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT COALESCE").WillReturnRows(sqlmock.NewRows([]string{"next"}).AddRow(next))
	}
	lockEnv := func(release int) {
		mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("prod", release))
	}
	lockApp(2)
	lockEnv(1)
	mock.ExpectQuery("INSERT INTO application_releases").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now))
	mock.ExpectExec("INSERT INTO application_release_pins").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnRows(sqlmock.NewRows([]string{"last"}).AddRow(true))
	mock.ExpectExec("UPDATE applications SET current_release").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT kind, part_id FROM application_parts").WillReturnRows(
		sqlmock.NewRows([]string{"kind", "part_id"}).AddRow("script", "s1"))
	mock.ExpectExec("UPDATE scripts SET released_version = NULL").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE scripts s SET released_version = p.version").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE portal_assets a SET released_version = p.version").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	got, err := s.Record(ctx, "app_1", application.Recorded{Release: rel, After: 1})
	require.NoError(t, err)
	assert.Equal(t, 2, got.Number)
	assert.Equal(t, []int{}, got.Changes.Applied)

	// A release landing in an environment before the last holds nothing.
	lockApp(3)
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("dev", 0))
	mock.ExpectQuery("INSERT INTO application_releases").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now))
	mock.ExpectExec("INSERT INTO application_release_pins").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnRows(sqlmock.NewRows([]string{"last"}).AddRow(false))
	mock.ExpectCommit()
	got, err = s.Record(ctx, "app_1", application.Recorded{Release: rel, Environment: "dev"})
	require.NoError(t, err)
	assert.Equal(t, 3, got.Number)

	lockApp(3)
	lockEnv(2)
	mock.ExpectRollback()
	_, err = s.Record(ctx, "app_1", application.Recorded{Release: rel, After: 1})
	require.ErrorIs(t, err, application.ErrStale)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COALESCE").WillReturnRows(sqlmock.NewRows([]string{"next"}))
	mock.ExpectRollback()
	_, err = s.Record(ctx, "app_9", application.Recorded{Release: rel})
	require.ErrorIs(t, err, application.ErrNotFound)

	lockApp(1)
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}))
	mock.ExpectRollback()
	_, err = s.Record(ctx, "app_1", application.Recorded{Release: rel, Environment: "qa"})
	require.ErrorIs(t, err, appenv.ErrNoEnvironment)

	lockApp(1)
	lockEnv(0)
	mock.ExpectQuery("INSERT INTO application_releases").WillReturnError(unique(releaseKey))
	mock.ExpectRollback()
	_, err = s.Record(ctx, "app_1", application.Recorded{Release: rel})
	require.ErrorIs(t, err, application.ErrStale)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestSchemaAndRunRole covers the schema part's writes (#2539): taking a
// schema on with its run role in one transaction, refusing one held, the
// run role read back, and taking the schema off.
func TestSchemaAndRunRole(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	held := application.HeldSchema{Connection: "orders", Schema: "shop", AdoptedVersion: 3, AddedBy: "jane@example.com", Role: "shop_run", SealedPassword: "encb:x"}

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE applications SET connection").WithArgs("app_1", "orders", "shop", 3, "jane@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO application_run_roles").WithArgs("app_1", "orders", "shop", "shop_run", "encb:x").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetSchema(ctx, "app_1", held))

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE applications SET connection").WillReturnError(unique(schemaConstraint))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetSchema(ctx, "app_2", held), application.ErrSchemaHeld)
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE applications SET connection").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetSchema(ctx, "app_1", held), application.ErrSchemaHeld, "an application holding a schema takes no second")
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE applications SET connection").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetSchema(ctx, "app_1", held), "set application schema")

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO application_run_roles").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetRunRole(ctx, "app_1", held), "store application run role")
	require.NoError(t, s.SetRunRole(ctx, "app_1", application.HeldSchema{}), "no role, nothing stored")

	mock.ExpectQuery("FROM application_run_roles").WithArgs("app_1").
		WillReturnRows(sqlmock.NewRows([]string{"connection", "schema_name", "role_name", "password_sealed"}).AddRow("orders", "shop", "shop_run", "encb:x"))
	rr, err := s.RunRoleOf(ctx, "app_1")
	require.NoError(t, err)
	assert.Equal(t, application.RunRole{ApplicationID: "app_1", Connection: "orders", Schema: "shop", Role: "shop_run", SealedPassword: "encb:x"}, *rr)
	mock.ExpectQuery("FROM application_run_roles").WillReturnRows(sqlmock.NewRows([]string{"connection"}))
	_, err = s.RunRoleOf(ctx, "app_2")
	require.ErrorIs(t, err, application.ErrNoRunRole)
	mock.ExpectQuery("FROM application_run_roles").WillReturnError(errors.New("down"))
	_, err = s.RunRoleOf(ctx, "app_2")
	require.ErrorContains(t, err, "read application run role")

	mock.ExpectQuery("WHERE connection = \\$1 AND \\(schema_name = \\$2").WithArgs("orders", "shop").WillReturnRows(appRow(1))
	mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
	a, err := s.Holding(ctx, "orders", "shop")
	require.NoError(t, err)
	assert.Equal(t, "shop", a.Name)

	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_run_roles").WithArgs("app_1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE applications SET connection = ''").WithArgs("app_1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.ClearSchema(ctx, "app_1"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_run_roles").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE applications SET connection = ''").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.ClearSchema(ctx, "app_1"), application.ErrNoPart)
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM application_run_roles").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, s.ClearSchema(ctx, "app_1"), "remove application run role")
	require.NoError(t, mock.ExpectationsWereMet())
}

// The run role of the schema an environment runs in (#2709), and the schemas
// an application's script may not name.
func TestRunRoleInAndSchemasOfScript(t *testing.T) {
	ctx := context.Background()
	s, mock := newMock(t)
	mock.ExpectQuery("WITH env AS").WithArgs("app_1", "dev").
		WillReturnRows(sqlmock.NewRows([]string{"connection", "schema_name", "role_name", "password_sealed"}).AddRow("orders", "shop_dev", "shop_dev_run", "encb:y"))
	rr, err := s.RunRoleIn(ctx, "app_1", "dev")
	require.NoError(t, err)
	assert.Equal(t, "shop_dev_run", rr.Role)
	mock.ExpectQuery("WITH env AS").WillReturnRows(sqlmock.NewRows([]string{"connection"}))
	_, err = s.RunRoleIn(ctx, "app_1", "qa")
	require.ErrorIs(t, err, application.ErrNoRunRole)

	assert.Nil(t, SchemasOfScript(nil))
	db, mock2, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	of := SchemasOfScript(db)
	mock2.ExpectQuery("SELECT application_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"application_id"}).AddRow("app_1"))
	mock2.ExpectQuery("FROM applications").WillReturnRows(appRow(1))
	mock2.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
	mock2.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}).
		AddRow("dev", 0, "anyone", false, "shop_dev", "jane@example.com", now).AddRow("prod", 0, "anyone", false, "shop", "jane@example.com", now))
	assert.Equal(t, []string{"shop", "shop_dev"}, of(ctx, "s1"))
	mock2.ExpectQuery("SELECT application_id FROM application_parts").WillReturnError(errors.New("down"))
	assert.Nil(t, of(ctx, "s2"), "a script no application holds names no schema of one")
}

// A draft runs in the first environment's schema (#2709).
func TestRunRoleIn_ADraftRunsInTheFirstEnvironment(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("ORDER BY position LIMIT 1").WithArgs("app_1").
		WillReturnRows(sqlmock.NewRows([]string{"connection", "schema_name", "role_name", "password_sealed"}).AddRow("orders", "shop_dev", "shop_dev_run", "encb:y"))
	rr, err := s.RunRoleIn(context.Background(), "app_1", appenv.First)
	require.NoError(t, err)
	assert.Equal(t, "shop_dev_run", rr.Role)
}

// DraftIn resolves the application a draft names for its owner and
// administrators, by name or id, and refuses anyone else (#2709).
func TestDraftIn(t *testing.T) {
	assert.Nil(t, DraftIn(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	in := DraftIn(db)
	ctx := context.Background()
	expectApp := func(by string) {
		mock.ExpectQuery("FROM applications WHERE " + by).WillReturnRows(appRow(1))
		mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
		mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
	}
	expectApp("name")
	id, conn, err := in(ctx, "shop", "jane@example.com", false)
	require.NoError(t, err)
	assert.Equal(t, [2]string{"app_1", "orders"}, [2]string{id, conn}, "the owner drafts in it")
	expectApp("id")
	_, _, err = in(ctx, "app_1", "ann@example.com", true)
	require.NoError(t, err, "an administrator drafts in any")
	expectApp("name")
	_, _, err = in(ctx, "shop", "bob@example.com", false)
	require.ErrorContains(t, err, "for its owner and administrators")
	mock.ExpectQuery("FROM applications WHERE name").WillReturnRows(sqlmock.NewRows(appCols))
	_, _, err = in(ctx, "nope", "jane@example.com", false)
	require.ErrorContains(t, err, `no application "nope"`)
	mock.ExpectQuery("FROM applications WHERE name").WillReturnError(errors.New("down"))
	_, _, err = in(ctx, "x", "jane@example.com", false)
	require.ErrorContains(t, err, "reading application")
}

// ScriptsOf reads an application's script parts and nothing else, by name or
// id (#3200).
func TestScriptsOf(t *testing.T) {
	assert.Nil(t, ScriptsOf(nil))
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	of := ScriptsOf(db)
	for ref, by := range map[string]string{"shop": "name", "app_1": "id"} {
		mock.ExpectQuery("FROM applications WHERE " + by).WillReturnRows(appRow(1))
		mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
		mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
		mock.ExpectQuery("JOIN scripts").WithArgs("app_1", "script").WillReturnRows(sqlmock.NewRows([]string{"ids"}).AddRow("{s1,s2}"))
		ids, err := of(context.Background(), ref)
		require.NoError(t, err)
		assert.Equal(t, []string{"s1", "s2"}, ids)
	}
	mock.ExpectQuery("FROM applications WHERE name").WillReturnRows(sqlmock.NewRows(appCols))
	_, err = of(context.Background(), "nope")
	require.ErrorContains(t, err, `no application "nope"`)
	mock.ExpectQuery("FROM applications WHERE name").WillReturnError(errors.New("down"))
	_, err = of(context.Background(), "x")
	require.ErrorContains(t, err, "reading application")
	mock.ExpectQuery("FROM applications WHERE name").WillReturnRows(appRow(1))
	mock.ExpectQuery("FROM application_parts").WillReturnRows(partRows())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(envRows())
	mock.ExpectQuery("JOIN scripts").WillReturnError(errors.New("down"))
	_, err = of(context.Background(), "shop")
	require.ErrorContains(t, err, "reading the scripts")
}

// TestSecretConnections reads and writes the connections an application's
// secrets may be sent through (#3116).
func TestSecretConnections(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM applications WHERE id").WillReturnRows(appRow(0))
	mock.ExpectQuery("SELECT kind, part_id").WillReturnRows(partRows())
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release", "who_may_release", "released_only", "schema_name", "updated_by", "updated_at"}))
	a, err := s.Get(context.Background(), "app_1")
	require.NoError(t, err)
	assert.Equal(t, []string{"zendesk-api"}, a.SecretConnections)

	expectSave(mock)
	mock.ExpectExec("UPDATE applications SET secret_connections").WithArgs("app_1", "{}").WillReturnResult(sqlmock.NewResult(0, 1))
	expectSaved(mock, "FROM applications WHERE id", appRow(0))
	require.NoError(t, s.SetSecretConnections(context.Background(), "app_1", nil, "j@e"), "none is stored as an empty list")
	expectSave(mock)
	mock.ExpectExec("UPDATE applications SET secret_connections").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetSecretConnections(context.Background(), "none", []string{"a"}, "j@e"), application.ErrNotFound)
	expectSave(mock)
	mock.ExpectExec("UPDATE applications SET secret_connections").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetSecretConnections(context.Background(), "app_1", []string{"a"}, "j@e"), "down")
}
