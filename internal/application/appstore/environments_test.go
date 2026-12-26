package appstore

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
)

var errDown = errors.New("down")

// The environment writes (#2696), their refusals and their failures.
func TestEnvironmentWrites(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()

	// A promote into the last environment makes it current and holds its pins.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("prod", 1))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnRows(sqlmock.NewRows([]string{"last"}).AddRow(true))
	mock.ExpectExec("UPDATE applications SET current_release").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT kind, part_id FROM application_parts").WillReturnRows(sqlmock.NewRows([]string{"kind", "part_id"}))
	mock.ExpectExec("UPDATE scripts s SET released_version").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE portal_assets a SET released_version").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO application_moves").WithArgs("app_1", "prod", "promote", 1, 2, "admin", false).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "prod", Number: 2, Expect: 1, By: "admin", Action: application.MovePromote}))

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("prod", 3))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "prod", Number: 2, Expect: 1, By: "admin"}), application.ErrStale)

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("prod", 3))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "stage", Number: 2, Expect: 3, By: "admin"}), appenv.ErrNoEnvironment, "the lock found another environment")

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "prod", Number: 2, Expect: 1, By: "admin"}), "lock application")

	// Add: after names one, or none puts it first; a taken name is refused.
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT position \\+ 1").WillReturnRows(sqlmock.NewRows([]string{"p"}).AddRow(1))
	mock.ExpectExec("SET position = position \\+ 1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO application_environments").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.AddEnvironment(ctx, "app_1", application.Environment{Name: "stage"}, "dev"))

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("SET position = position \\+ 1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO application_environments").WillReturnError(unique(envKey))
	mock.ExpectRollback()
	require.ErrorIs(t, s.AddEnvironment(ctx, "app_1", application.Environment{Name: "dev"}, ""), application.ErrNameTaken)

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT position \\+ 1").WillReturnRows(sqlmock.NewRows([]string{"p"}))
	mock.ExpectRollback()
	require.ErrorIs(t, s.AddEnvironment(ctx, "app_1", application.Environment{Name: "qa"}, "nope"), appenv.ErrNoEnvironment)

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("SET position = position \\+ 1").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.AddEnvironment(ctx, "app_1", application.Environment{Name: "qa"}, ""), "make room")

	// Remove closes the gap and drops its variables.
	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"position", "schema_name"}).AddRow(1, "shop_stage"))
	mock.ExpectExec("SET position = position - 1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM application_variables").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("DELETE FROM script_webhook_handlers w").WithArgs("app_1", "stage").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM application_run_roles r").WithArgs("app_1", "shop_stage").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.RemoveEnvironment(ctx, "app_1", "stage"))
	// A handler delete that fails removes nothing (#3255).
	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"position", "schema_name"}).AddRow(1, "shop_stage"))
	mock.ExpectExec("SET position = position - 1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM application_variables").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("DELETE FROM script_webhook_handlers w").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.RemoveEnvironment(ctx, "app_1", "stage"), "remove environment webhook handlers")
	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"position"}))
	mock.ExpectRollback()
	require.ErrorIs(t, s.RemoveEnvironment(ctx, "app_1", "stage"), appenv.ErrNoEnvironment)
	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM application_environments").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.RemoveEnvironment(ctx, "app_1", "stage"), "remove environment")

	expectSave(mock)
	mock.ExpectExec("SET who_may_release").WillReturnResult(sqlmock.NewResult(0, 1))
	expectSaved(mock, "FROM application_environments", envRows())
	require.NoError(t, s.SetEnvironmentRules(ctx, "app_1", "prod", application.EnvironmentRules{ReleasedOnly: new(true)}, "admin"))
	expectSave(mock)
	mock.ExpectExec("SET who_may_release").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetEnvironmentRules(ctx, "app_1", "qa", application.EnvironmentRules{ReleasedOnly: new(true)}, "admin"), appenv.ErrNoEnvironment)
	expectSave(mock)
	mock.ExpectExec("SET who_may_release").WillReturnError(errDown)
	mock.ExpectRollback()
	require.Error(t, s.SetEnvironmentRules(ctx, "app_1", "qa", application.EnvironmentRules{ReleasedOnly: new(true)}, "admin"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVariablesAndResolution(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()

	varRows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"environment", "name", "value", "updated_by", "updated_at"})
	}
	set := application.VariableChange{Name: "A", Set: map[string]string{"": "1"}, Remove: []string{"dev"}, By: "j@e"}
	expectSave(mock)
	mock.ExpectExec("INSERT INTO application_variables").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM application_variables").WillReturnResult(sqlmock.NewResult(0, 1))
	expectSaved(mock, "FROM application_variables", varRows().AddRow("", "A", "1", "j@e", now))
	require.NoError(t, s.SaveVariable(ctx, "app_1", set))
	expectSave(mock)
	mock.ExpectExec("INSERT INTO application_variables").WillReturnError(errDown)
	mock.ExpectRollback()
	require.Error(t, s.SaveVariable(ctx, "app_1", set))
	expectSave(mock)
	mock.ExpectExec("DELETE FROM application_variables").WillReturnError(errDown)
	mock.ExpectRollback()
	require.Error(t, s.SaveVariable(ctx, "app_1", application.VariableChange{Name: "A", Remove: []string{""}}))
	mock.ExpectQuery("FROM application_variables").WillReturnRows(sqlmock.NewRows([]string{"environment", "name", "value", "updated_by", "updated_at"}).
		AddRow("", "A", "1", "j", now))
	vars, err := s.Variables(ctx, "app_1")
	require.NoError(t, err)
	assert.Len(t, vars, 1)
	mock.ExpectQuery("FROM application_variables").WillReturnError(errDown)
	_, err = s.Variables(ctx, "app_1")
	require.Error(t, err)

	cols := []string{"name", "released_only", "version", "last", "single", "vars"}
	mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows(cols).AddRow("dev", true, 4, false, false, []byte(`{"A":"1"}`)))
	got, err := s.ForScript(ctx, "s1", "dev")
	require.NoError(t, err)
	assert.Equal(t, appenv.Script{OK: true, Environment: "dev", ReleasedOnly: true, Version: 4, Variables: map[string]string{"A": "1"}}, *got)
	mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows(cols))
	got, err = s.ForScript(ctx, "s1", "")
	require.NoError(t, err)
	assert.False(t, got.OK)
	mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows(cols).AddRow(nil, false, 0, false, false, []byte(`{}`)))
	_, err = s.ForScript(ctx, "s1", "qa")
	require.ErrorIs(t, err, appenv.ErrNoEnvironment)
	mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows(cols).AddRow("dev", false, 0, false, false, []byte(`[`)))
	_, err = s.ForScript(ctx, "s1", "dev")
	require.ErrorContains(t, err, "variables")
	mock.ExpectQuery("FROM application_parts p").WillReturnError(errDown)
	_, err = s.ForScript(ctx, "s1", "dev")
	require.Error(t, err)

	// The first environment's sentinel never reaches the database: its NUL is
	// no text PostgreSQL stores.
	mock.ExpectQuery("FROM application_parts p").WithArgs("s1", "", true).WillReturnRows(sqlmock.NewRows(cols).AddRow("dev", false, 0, false, false, []byte(`{}`)))
	_, err = s.ForScript(ctx, "s1", appenv.First)
	require.NoError(t, err)

	appCols := []string{"name", "vars"}
	mock.ExpectQuery("FROM application_environments e").WithArgs("app_1", "", true).WillReturnRows(sqlmock.NewRows(appCols).AddRow("dev", []byte(`{"A":"1"}`)))
	got, err = s.ForApplication(ctx, "app_1", appenv.First)
	require.NoError(t, err)
	assert.Equal(t, appenv.Script{OK: true, Environment: "dev", Variables: map[string]string{"A": "1"}}, *got)
	mock.ExpectQuery("FROM application_environments e").WithArgs("app_1", "qa", false).WillReturnRows(sqlmock.NewRows(appCols))
	_, err = s.ForApplication(ctx, "app_1", "qa")
	require.ErrorIs(t, err, appenv.ErrNoEnvironment)
	mock.ExpectQuery("FROM application_environments e").WillReturnRows(sqlmock.NewRows(appCols).AddRow("dev", []byte(`[`)))
	_, err = s.ForApplication(ctx, "app_1", "dev")
	require.ErrorContains(t, err, "variables")
	mock.ExpectQuery("FROM application_environments e").WillReturnError(errDown)
	_, err = s.ForApplication(ctx, "app_1", "dev")
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery("JOIN application_environments e").WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("dev").AddRow("prod"))
	names, err := s.EnvironmentNames(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []string{"dev", "prod"}, names)
	mock.ExpectQuery("JOIN application_environments e").WillReturnError(errDown)
	_, err = s.EnvironmentNames(ctx, "s1")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEnvironmentReadFailures(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("FROM application_environments").WillReturnError(errDown)
	_, err := s.environments(ctx, "app_1")
	require.ErrorContains(t, err, "read environments")
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("dev"))
	_, err = s.environments(ctx, "app_1")
	require.ErrorContains(t, err, "read environment")

	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("dev", 0))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnRows(sqlmock.NewRows([]string{"last"}))
	mock.ExpectRollback()
	require.ErrorIs(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "dev", Number: 1, Expect: 0, By: "a"}), appenv.ErrNoEnvironment)
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("dev", 0))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "dev", Number: 1, Expect: 0, By: "a"}), "set environment release")
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM application_environments").WillReturnRows(sqlmock.NewRows([]string{"name", "release"}).AddRow("prod", 0))
	mock.ExpectQuery("UPDATE application_environments e SET release").WillReturnRows(sqlmock.NewRows([]string{"last"}).AddRow(true))
	mock.ExpectExec("UPDATE applications SET current_release").WillReturnError(errDown)
	mock.ExpectRollback()
	require.ErrorContains(t, s.SetEnvironmentRelease(ctx, "app_1", application.Move{Environment: "prod", Number: 1, Expect: 0, By: "a"}), "make release current")
	require.NoError(t, mock.ExpectationsWereMet())
}

// EnvironmentsOf lists a part's environments first to last with each pin
// (#3105), and reports a failed read.
func TestEnvironmentsOf(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("FROM application_parts p").WithArgs("s1").WillReturnRows(
		sqlmock.NewRows([]string{"name", "released_only", "version", "last", "single"}).AddRow("dev", false, 3, false, false).AddRow("prod", true, 0, true, false))
	got, err := s.EnvironmentsOf(ctx, "s1")
	require.NoError(t, err)
	assert.Equal(t, []appenv.Script{
		{OK: true, Environment: "dev", Version: 3},
		{OK: true, Environment: "prod", ReleasedOnly: true, Last: true},
	}, got)

	mock.ExpectQuery("FROM application_parts p").WillReturnRows(sqlmock.NewRows([]string{"name", "released_only", "version", "last", "single"}))
	got, err = s.EnvironmentsOf(ctx, "s2")
	require.NoError(t, err)
	assert.Equal(t, []appenv.Script{}, got)

	mock.ExpectQuery("FROM application_parts p").WillReturnError(errDown)
	_, err = s.EnvironmentsOf(ctx, "s1")
	require.ErrorIs(t, err, errDown)

	mock.ExpectQuery("FROM application_parts p").WillReturnRows(
		sqlmock.NewRows([]string{"name", "released_only", "version", "last", "single"}).AddRow("dev", false, "x", false, false))
	_, err = s.EnvironmentsOf(ctx, "s1")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

// The first pin is recorded in the transaction that adds the environment
// (#3244): a pin that fails rolls the new environment back with it, so a
// failed add leaves neither a release nor an environment.
func TestAddEnvironmentRecordsTheFirstPinInItsTransaction(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	pin := &application.Recorded{
		Environment: "prod",
		Release:     application.Release{Action: application.ActionPin, CreatedBy: application.PinnedBy, Pins: []application.Pin{{Kind: application.KindScript, PartID: "s1", Version: 4}}},
	}
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1 FROM applications").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("SET position = position \\+ 1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO application_environments").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COALESCE\\(\\(SELECT MAX\\(number\\)").WillReturnError(errDown)
	mock.ExpectRollback()
	err := s.AddEnvironment(ctx, "app_1", application.Environment{Name: "dev", FirstPin: pin}, "")
	require.ErrorIs(t, err, errDown)
	assert.Contains(t, err.Error(), "nothing was added: pinning what prod runs")
	require.NoError(t, mock.ExpectationsWereMet(), "the environment's insert was rolled back with the pin")
}
