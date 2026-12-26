package regrecord

import (
	"cmp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// The names the events are recorded under. A follow has its own, beside the
// registration it moves, since nobody asked for it by name.
const (
	RegisterEvent = "table_register"
	FollowEvent   = "table_follow"
)

// portalSource is where a write a person made on a page came from.
const portalSource = "portal"

// Actor is who did it. An empty one is the registration itself, following.
type Actor struct{ UserID, Email, Persona string }

// Record is one registration or removal: who did it, to which registration,
// with which statements, and how it ended. Repair is what a correction of the
// file changed, or nil when none was needed.
type Record struct {
	Actor        Actor
	Registration Registration
	DDL          []string
	Source       string
	Repair       *RepairReport
	Err          error
	// Denied is a persona refused its connection: the one refusal that is not
	// an authorized call.
	Denied bool
}

// RegistrationEvent is the event of a registration or a removal.
func RegistrationEvent(rec Record) *audit.Event {
	ev := event(RegisterEvent, rec.Actor, rec.Registration, rec.DDL, rec.Err)
	ev.Parameters["location"] = rec.Registration.Location
	// Only once there is one. An attempt refused before a target was resolved
	// has no catalog, schema or table, and QualifiedName renders that as "..",
	// which is a name support would go looking for.
	if rec.Registration.Table != "" {
		ev.Parameters["table"] = rec.Registration.QualifiedName()
	}
	// A correction rewrote somebody's file on their behalf, which is a write
	// in its own right and is recorded beside the statement that followed it.
	if rec.Repair != nil {
		ev.Parameters["repaired"] = rec.Repair.Summary()
	}
	ev.Source = cmp.Or(rec.Source, portalSource)
	ev.Authorized = !rec.Denied
	return ev
}

// Move is a table moved onto another version of its file, or made again: the
// registration as it was and as it is, the statements that ran, the version
// and how it ended.
type Move struct {
	From, To Registration
	DDL      []string
	Version  int
	Err      error
	Actor    Actor
}

// MoveEvent is the event of a move. A follow is recorded under the registrant
// rather than the caller of the write: it is the registration's own behavior.
// A table a person made again is recorded under that person (#3432). A changed
// header is recorded with the columns before and after, which is the one thing
// about a move the DDL alone does not say plainly.
func MoveEvent(m Move) *audit.Event {
	actor, source := m.Actor, portalSource
	if actor.Email == "" {
		actor, source = Actor{Email: m.From.RegisteredBy}, "follow"
	}
	ev := event(FollowEvent, actor, m.From, m.DDL, m.Err)
	ev.Source = source
	ev.Parameters["location"] = m.To.Location
	ev.Parameters["table"] = m.From.QualifiedName()
	ev.Parameters["followed_version"] = m.Version
	if !SameColumns(m.From.Columns, m.To.Columns) {
		ev.Parameters["columns_before"] = tablecsv.ColumnNames(m.From.Columns)
		ev.Parameters["columns_after"] = tablecsv.ColumnNames(m.To.Columns)
	}
	return ev
}

func event(name string, actor Actor, reg Registration, ddl []string, err error) *audit.Event {
	ev := audit.NewEvent(name)
	ev.UserID, ev.UserEmail, ev.Persona = actor.UserID, actor.Email, actor.Persona
	ev.ToolkitKind = "trino"
	ev.ToolkitName, ev.Connection = reg.Connection, reg.Connection
	ev.Parameters = map[string]any{
		"sql": strings.Join(ddl, ";\n"), "source_kind": reg.SourceKind, "source_id": reg.SourceID,
	}
	ev.Transport = "http"
	ev.EventKind = audit.EventTypeMCPToolCall
	ev.Authorized, ev.Success = true, err == nil
	if err != nil {
		ev.ErrorMessage = err.Error()
	}
	return ev
}
