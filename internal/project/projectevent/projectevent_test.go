package projectevent

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestWrite: each event is one row in the change's own transaction, marked as
// an agent's when a tool call made it, and a row that cannot be written fails
// the change.
func TestWrite(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO project_events").WithArgs("prj_a", Linked, "dana@example.com", true, "site", "acme", "", "", false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO project_events").WithArgs("prj_a", Renamed, "dana@example.com", true, "", "", "Acme", "Acme website", false).
		WillReturnError(errors.New("no room"))
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	err = Write(mcpcontext.WithSource(context.Background(), mcpcontext.SourceMCP), tx,
		Event{Project: "prj_a", Action: Linked, Actor: "dana@example.com", SubjectKind: "site", SubjectID: "acme"},
		Event{Project: "prj_a", Action: Renamed, Actor: "dana@example.com", From: "Acme", To: "Acme website"},
		Event{Project: "prj_a", Action: Described})
	require.ErrorContains(t, err, "record project history: no room")
	require.NoError(t, mock.ExpectationsWereMet())
}
