package argchange

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type auditLog struct {
	events []middleware.AuditEvent
	err    error
}

func (a *auditLog) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return a.err
}

var (
	off = map[string]any{callargs.ConfigKey: false}
	on  = map[string]any{}
)

func TestSavedRecordsAChangeOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	a := &auditLog{}
	l := &Log{DB: db, Audit: a}
	ctx := context.Background()

	mock.ExpectExec("INSERT INTO connection_call_argument_changes").
		WithArgs("translate", false, "pat@example.com", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	l.Saved(ctx, "translate", "pat@example.com", nil, off)
	l.Saved(ctx, "translate", "pat@example.com", off, off)
	l.Saved(ctx, "translate", "pat@example.com", on, on)
	require.Len(t, a.events, 1, "a save that leaves the setting as it was records nothing")
	ev := a.events[0]
	assert.Equal(t, ToolName, ev.ToolName)
	assert.Equal(t, "translate", ev.Connection)
	assert.Equal(t, "pat@example.com", ev.UserEmail)
	assert.Equal(t, "translate: Keep call arguments turned off", ev.Purpose)
	assert.Equal(t, map[string]any{"connection": "translate", callargs.ConfigKey: false}, ev.Parameters)

	// A failure to record it is logged: the save has happened.
	mock.ExpectExec("INSERT").WillReturnError(errors.New("down"))
	a.err = errors.New("down")
	l.Saved(ctx, "translate", "pat@example.com", off, on)
	assert.Equal(t, "translate: Keep call arguments turned on", a.events[1].Purpose)
	require.NoError(t, mock.ExpectationsWereMet())

	(&Log{}).Saved(ctx, "translate", "", nil, off)
	(*Log)(nil).Saved(ctx, "translate", "", nil, off)
}

func TestStatesReadTheSettingAndItsChanges(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	l := &Log{DB: db}
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 14, 14, 0, 0, time.UTC)
	cols := []string{"connection", "kept", "changed_by", "changed_at"}
	configs := map[string]map[string]any{"translate": off, "crm": on}

	mock.ExpectQuery("FROM connection_call_argument_changes").WillReturnRows(sqlmock.NewRows(cols).
		AddRow("translate", false, "pat@example.com", at).AddRow("deleted", false, "pat@example.com", at))
	got, err := l.States(ctx, configs)
	require.NoError(t, err)
	assert.Equal(t, map[string]*State{
		"translate": {Kept: false, Changes: []Change{{Kept: false, By: "pat@example.com", At: at}}},
		"crm":       {Kept: true, Changes: []Change{}},
	}, got)

	mock.ExpectQuery("FROM").WillReturnError(errors.New("down"))
	_, err = l.States(ctx, configs)
	require.Error(t, err)
	mock.ExpectQuery("FROM").WillReturnRows(sqlmock.NewRows([]string{"connection"}).AddRow("x"))
	_, err = l.States(ctx, configs)
	require.Error(t, err)
	mock.ExpectQuery("FROM").WillReturnRows(sqlmock.NewRows(cols).AddRow("crm", true, "", at).RowError(0, errors.New("cut")))
	_, err = l.States(ctx, configs)
	require.Error(t, err)

	none, err := (*Log)(nil).States(ctx, configs)
	require.NoError(t, err)
	assert.False(t, none["translate"].Kept)
	require.NoError(t, mock.ExpectationsWereMet())
}
