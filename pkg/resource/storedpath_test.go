package resource

import (
	"context"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A folder the platform made for a webhook source is named for it, and a
// source's name may be longer than a folder a person can make, so the folder is
// deleted by its whole name. No other rule of a path is let go.
func TestDeleteFolder_LongStoredName(t *testing.T) {
	long := "webhooks/s" + strings.Repeat("a", 62)
	s, mock := folderStorePG(t)
	mock.ExpectQuery("FROM resources").WillReturnRows(countRow(0))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM resource_folders").WithArgs("global", long, long+"/%").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM portal_shares").WithArgs(long).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("SELECT resource_folder_moved").WithArgs("global/"+long, nil).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	admin := &Claims{IsAdmin: true}
	lib := ScopeFilter{Scope: ScopeGlobal}
	require.NoError(t, DeleteFolder(context.Background(), Deps{Folders: s}, admin, NewFolder{Library: lib, Path: long}))
	require.NoError(t, mock.ExpectationsWereMet())

	name := strings.Repeat("a", MaxPathSegmentLen)
	for _, bad := range []string{"", "/" + name, name + "a/", name + "A", name + "a%", name + "a//b", "../" + name + "a", strings.Repeat("a", MaxPathLen+1) + "_"} {
		var refused *invalidPathError
		assert.ErrorAs(t, DeleteFolder(context.Background(), Deps{Folders: s}, admin, NewFolder{Library: lib, Path: bad}), &refused, "%q", bad)
	}
	assert.Error(t, ValidatePath(long), "a person still cannot make one")
}
