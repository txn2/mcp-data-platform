package projectevent

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestWrite: each event is one row, in the order given, in the change's own transaction, marked as
// an agent's when a tool call made it, and a row that cannot be written fails
// the change.
func TestWrite(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO project_events").WithArgs(`{"prj_a","prj_a"}`, `{"linked","renamed"}`, `{"dana@example.com","dana@example.com"}`, true,
		`{"site",""}`, `{"acme",""}`, `{"","Acme"}`, `{"","Acme website"}`, "{f,t}", `{"",""}`, `{"",""}`).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("INSERT INTO project_events").WillReturnError(errors.New("no room"))
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	agent := mcpcontext.WithSource(context.Background(), mcpcontext.SourceMCP)
	require.NoError(t, Write(agent, tx), "a change that records nothing writes nothing")
	require.NoError(t, Write(agent, tx,
		Event{Project: "prj_a", Action: Linked, Actor: "dana@example.com", SubjectKind: "site", SubjectID: "acme"},
		Event{Project: "prj_a", Action: Renamed, Actor: "dana@example.com", From: "Acme", To: "Acme website", ManagersOnly: true}))
	err = Write(agent, tx, Event{Project: "prj_a", Action: Described})
	require.ErrorContains(t, err, "record project history: no room")
	require.NoError(t, mock.ExpectationsWereMet())
}
