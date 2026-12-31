package projectevent

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/producedby"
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
		`{"site",""}`, `{"acme",""}`, `{"","Acme"}`, `{"","Acme website"}`, "{f,t}", `{"",""}`, `{"",""}`, `{"linked",""}`, "req-1", "sr_1").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("INSERT INTO project_events").WillReturnError(errors.New("no room"))
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	agent := producedby.InCall(producedby.InRun(mcpcontext.WithSource(context.Background(), mcpcontext.SourceMCP), &producedby.Run{ID: "sr_1"}), "req-1")
	require.NoError(t, Write(agent, tx), "a change that records nothing writes nothing")
	require.NoError(t, Write(agent, tx,
		Event{Project: "prj_a", Action: Linked, Actor: "dana@example.com", SubjectKind: "site", SubjectID: "acme"},
		Event{Project: "prj_a", Action: Renamed, Actor: "dana@example.com", From: "Acme", To: "Acme website", ManagersOnly: true}))
	err = Write(agent, tx, Event{Project: "prj_a", Action: Described})
	require.ErrorContains(t, err, "record project history: no room")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestWhatAnAutomationRunsFor (#3740): each change is one of the things a handler
// names, and one no handler names starts nothing. An epic that is archived is
// archived first, and a change of its status for a handler of those alone.
func TestWhatAnAutomationRunsFor(t *testing.T) {
	for _, c := range []struct {
		event Event
		want  []string
	}{
		{Event{Action: WorkCreated}, []string{OnCreated}},
		{Event{Action: EpicCreated}, []string{OnCreated}},
		{Event{Action: WorkState, From: "todo", To: "blocked"}, []string{OnState}},
		{Event{Action: EpicStatus, From: "active", To: "closed"}, []string{OnState}},
		{Event{Action: EpicStatus, From: "active", To: StatusArchived}, []string{OnArchived, OnState}},
		{Event{Action: EpicStatus, From: StatusArchived, To: "active"}, []string{OnArchived, OnState}},
		{Event{Action: WorkAssigned, To: "sam@example.com"}, []string{OnAssigned}},
		{Event{Action: EpicOwner, To: "sam@example.com"}, []string{OnAssigned}},
		{Event{Action: WorkAssigned, From: "sam@example.com"}, nil},
		{Event{Action: WorkDue}, []string{OnDue}},
		{Event{Action: EpicDue}, []string{OnDue}},
		{Event{Action: WorkMoved}, []string{OnMoved}},
		{Event{Action: WorkArchived}, []string{OnArchived}},
		{Event{Action: WorkRestored}, []string{OnArchived}},
		{Event{Action: AttributeSet}, []string{OnAttribute}},
		{Event{Action: LogEntryAdded}, []string{OnEntry}},
		{Event{Action: LogEntryChanged}, []string{OnEntry}},
		{Event{Action: LogEntryRemoved}, []string{OnEntry}},
		{Event{Action: MemberAdded}, []string{OnMember}},
		{Event{Action: MemberGone}, []string{OnMember}},
		{Event{Action: Linked}, []string{OnLinked}},
		{Event{Action: Renamed}, nil},
		{Event{Action: Archived}, nil},
	} {
		assert.Equal(t, c.want, c.event.on(), "%+v", c.event)
		for _, on := range c.want {
			assert.Contains(t, On, on)
		}
	}
	assert.Len(t, On, 13)
}
