package apiknowledge

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
)

func TestLibraries(t *testing.T) {
	ctx := context.Background()
	db, mock := mockDB(t)
	trusted := map[string][]string{}
	l := &Libraries{Store: &Store{DB: db}, Trusted: func(context.Context) map[string][]string { return trusted }}

	_, err := l.LibrarySource(ctx, "plain", 1)
	require.ErrorIs(t, err, scriptlib.ErrNotFound, "a deployment library is not a vendor's")

	mock.ExpectQuery("FROM vendor_automations").WillReturnRows(automationRows().
		AddRow("vectorline", "batching", 1, KindLibrary, "", libSource, []byte("[]"), []byte("{}"), true, now))
	src, err := l.LibrarySource(ctx, "vectorline/batching", 1)
	require.NoError(t, err)
	assert.Equal(t, libSource, src)

	mock.ExpectQuery("FROM vendor_automations").WillReturnRows(automationRows().
		AddRow("vectorline", "embed", 1, KindTemplate, "", "def main():\n    pass\n", []byte("[]"), []byte("{}"), true, now))
	_, err = l.LibrarySource(ctx, "vectorline/embed", 1)
	require.ErrorIs(t, err, scriptlib.ErrNotFound, "a template is never loaded")

	mock.ExpectQuery("FROM vendor_automations").WillReturnError(errDown)
	_, err = l.LibrarySource(ctx, "vectorline/batching", 1)
	require.ErrorIs(t, err, errDown)

	assert.Contains(t, l.Admit(ctx, "vectorline/batching"), "none of that catalog's connections is trusted now")
	trusted["vectorline"] = []string{"vl-prod"}
	assert.Empty(t, l.Admit(ctx, "vectorline/batching"))
	require.NoError(t, mock.ExpectationsWereMet())
}

var _ = sqlmock.AnyArg
