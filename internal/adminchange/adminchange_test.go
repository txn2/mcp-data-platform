package adminchange

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const ada = "ada@example.com"

// auditLog keeps what was logged.
type auditLog struct {
	events []middleware.AuditEvent
	err    error
}

func (l *auditLog) Log(_ context.Context, ev middleware.AuditEvent) error {
	l.events = append(l.events, ev)
	return l.err
}

func TestAChangeIsRecordedMadeOrRefused(t *testing.T) {
	log := &auditLog{}
	trail := Trail{Audit: log}
	params := map[string]any{"name": "sales"}
	trail.Record(context.Background(), ada, "tool_hide", params, nil)
	params["name"] = "changed later"
	trail.Record(context.Background(), ada, "tool_hide", nil, errors.New("not yours"))
	require.Len(t, log.events, 2)
	made, refused := log.events[0], log.events[1]
	assert.Equal(t, []string{ada, ada, "tool_hide", string(audit.EventTypeAdmin)}, []string{made.UserID, made.UserEmail, made.ToolName, made.EventKind})
	assert.True(t, made.Success)
	assert.Equal(t, map[string]any{"name": "sales"}, made.Parameters, "the entry is what was changed then")
	assert.False(t, refused.Success)
	assert.Equal(t, "not yours", refused.ErrorMessage)
	assert.NotEqual(t, made.ID, refused.ID)
}

func TestTheChangeStandsWithoutItsRecord(t *testing.T) {
	log := &auditLog{err: errors.New("disk full")}
	assert.NotPanics(t, func() {
		Trail{Audit: log}.Record(context.Background(), ada, "x", nil, nil)
		Trail{Audit: log}.Undone(who)(context.Background(), undo.Taken{By: ada})
		Trail{}.Record(context.Background(), ada, "x", nil, nil)
		Trail{}.Undone(who)(context.Background(), undo.Taken{By: ada})
	})
	assert.Len(t, log.events, 2)
}

func who(context.Context) (id, persona string) { return "u-1", "admin" }

func TestWhatIsTakenBackIsRecorded(t *testing.T) {
	log := &auditLog{}
	record := Trail{Audit: log}.Undone(who)
	record(context.Background(), undo.Taken{By: ada, Kind: "prompts", Subject: "off", Left: 2})
	record(context.Background(), undo.Taken{By: ada, Kind: "keys", Subject: "k", Admin: true, Err: undo.ErrChanged})
	require.Len(t, log.events, 2)
	own, admins := log.events[0], log.events[1]
	assert.Equal(t, []string{"undo", "portal", "u-1", ada, "admin"}, []string{own.ToolName, own.Source, own.UserID, own.UserEmail, own.Persona})
	assert.Equal(t, map[string]any{"kind": "prompts", "subject": "off", "not_restored": 2}, own.Parameters)
	assert.Empty(t, own.EventKind)
	assert.True(t, own.Success)
	assert.Equal(t, []string{middleware.SourceAdmin, string(audit.EventTypeAdmin), undo.ErrChanged.Error()}, []string{admins.Source, admins.EventKind, admins.ErrorMessage})
	assert.False(t, admins.Success)
	assert.NotContains(t, admins.Parameters, "not_restored")
}

func TestAStepIsOfferedOnlyWhenItIsKept(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	steps := undo.New(db)
	steps.Register("tools", undo.SignedIn(), undo.TheirOwn, func(context.Context, string, string, json.RawMessage) error { return nil })
	trail := Trail{Steps: steps, DB: db}
	mock.ExpectExec("INSERT INTO undo_steps").WillReturnResult(sqlmock.NewResult(0, 1))
	ticket := trail.Undo(context.Background(), undo.Step{Kind: "tools", By: ada})
	require.NotNil(t, ticket)
	assert.NotEmpty(t, ticket.ID)
	mock.ExpectExec("INSERT INTO undo_steps").WillReturnError(errors.New("db down"))
	assert.Nil(t, trail.Undo(context.Background(), undo.Step{Kind: "tools", By: ada}))
	assert.Nil(t, trail.Undo(context.Background(), undo.Step{Kind: "nobody restores it", By: ada}))
	require.NoError(t, mock.ExpectationsWereMet())
}
