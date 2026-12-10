package knowledgepage

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withProjectScope installs access for the test and restores the open
// decision after it.
func withProjectScope(t *testing.T, access ProjectAccess) {
	t.Helper()
	SetProjectScope(func(context.Context) ProjectAccess { return access })
	t.Cleanup(func() { SetProjectScope(nil) })
}

func lockedProjectPage(mock sqlmock.Sqlmock, project string) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT title, summary, body, tags, current_version, builtin").WithArgs("kp1").
		WillReturnRows(sqlmock.NewRows([]string{"title", "summary", "body", "tags", "current_version", "builtin", "project"}).
			AddRow("Decisions", "", "body", []byte(`[]`), 1, false, project))
}

// A project's page is changed by its Leads and Members; a Viewer, who reads
// the project, is refused under the row lock (#2991).
func TestUpdate_RefusesAProjectPageTheCallerOnlyReads(t *testing.T) {
	withProjectScope(t, ProjectAccess{Projects: []string{"prj_1"}, Writes: []string{}})
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	lockedProjectPage(mock, "prj_1")
	mock.ExpectRollback()

	title := "Overwritten"
	err = NewPostgresStore(db).Update(context.Background(), "kp1", Update{Title: &title, UpdatedBy: "viewer@example.com"})
	require.ErrorIs(t, err, ErrProjectReadOnly)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSoftDelete_RefusesAProjectPageTheCallerOnlyReads(t *testing.T) {
	withProjectScope(t, ProjectAccess{Projects: []string{"prj_1"}})
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	expectPageProject(mock, "prj_1")

	require.ErrorIs(t, NewPostgresStore(db).SoftDelete(context.Background(), "kp1"), ErrProjectReadOnly)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSoftDelete_AMemberDeletesTheProjectsPage(t *testing.T) {
	withProjectScope(t, ProjectAccess{Projects: []string{"prj_1"}, Writes: []string{"prj_1"}})
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close() //nolint:errcheck // test cleanup
	expectPageProject(mock, "prj_1")
	mock.ExpectExec("UPDATE portal_knowledge_pages SET deleted_at").
		WithArgs("kp1", "prj_1").WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, NewPostgresStore(db).SoftDelete(context.Background(), "kp1"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCanChangeProjectPage(t *testing.T) {
	ctx := context.Background()
	withProjectScope(t, ProjectAccess{Projects: []string{"a", "b"}, Writes: []string{"a"}})
	assert.True(t, canChangeProjectPage(ctx, ""), "a page of no project")
	assert.True(t, canChangeProjectPage(ctx, "a"), "a project the caller is a Member of")
	assert.False(t, canChangeProjectPage(ctx, "b"), "a project the caller only views")
	assert.False(t, canChangeProjectPage(ctx, "c"), "a project the caller is not on")
	withProjectScope(t, ProjectAccess{All: true})
	assert.True(t, canChangeProjectPage(ctx, "c"), "an administrator")
}
