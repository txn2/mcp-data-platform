package scriptstore

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestUpdate_TellsTheStoreWhetherTheSourceIsALibrary proves every update
// hands the statement whether the new source is a library's ($19) and takes
// the library flag the row ends with (#2852).
func TestUpdate_TellsTheStoreWhetherTheSourceIsALibrary(t *testing.T) {
	cases := []struct {
		name, source  string
		isLibrary     bool
		stored, ended bool
	}{
		{name: "a library gaining transform()", source: "def transform(_call, result):\n    return result\n", stored: true, ended: false},
		{name: "a library gaining decide()", source: "def decide(_call):\n    return None\n", stored: true, ended: false},
		{name: "a library that stays one", source: "def keep(n):\n    return n\n", isLibrary: true, stored: true, ended: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, mock := newMock(t)
			mock.ExpectBegin()
			mock.ExpectQuery(regexp.QuoteMeta("UPDATE scripts")).
				WithArgs(argsWithAt(19, 19, tc.isLibrary)...).
				WillReturnRows(sqlmock.NewRows([]string{"changed", "library"}).AddRow(false, tc.ended))
			expectRestamp(mock)
			mock.ExpectCommit()

			sc := &script.Script{ID: "script_1", Name: "passthrough", Source: tc.source, Library: tc.stored}
			require.NoError(t, s.Update(context.Background(), sc))
			assert.Equal(t, tc.ended, sc.Library)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
