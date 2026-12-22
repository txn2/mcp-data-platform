// Package projectevent is the record a project keeps of its own changes
// (#3159): one row in project_events for each thing changed, written in the
// transaction of the change. A row names what changed by reference, so what it
// says is decided when it is read, and it never holds an attribute's value.
package projectevent

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// The changes a project records.
const (
	Created      = "created"
	Renamed      = "renamed"
	Described    = "described"
	Archived     = "archived"
	Reopened     = "reopened"
	Moved        = "moved"
	Related      = "related"
	Unrelated    = "unrelated"
	MemberAdded  = "member_added"
	RoleChanged  = "role_changed"
	MemberGone   = "member_removed"
	Linked       = "linked"
	Unlinked     = "unlinked"
	GroupAdded   = "attribute_group_added"
	GroupRemoved = "attribute_group_removed"
	AttributeSet = "attribute_changed"
	// A project's epics and work items (#3259). From and To hold a state, an
	// assignee's or owner's address, a due date or an epic's page id: never a
	// title or text, which are read from the page when the entry is shown.
	WorkCreated  = "work_created"
	WorkState    = "work_state"
	WorkAssigned = "work_assigned"
	WorkDue      = "work_due"
	WorkMoved    = "work_moved"
	EpicCreated  = "epic_created"
	EpicStatus   = "epic_status"
	EpicOwner    = "epic_owner"
	EpicDue      = "epic_due"
	KeyChanged   = "key_changed"
)

// The subjects an event names besides a linked item, which is named by its own
// kind.
const (
	SubjectProject   = "project"
	SubjectPerson    = "person"
	SubjectPersona   = "persona"
	SubjectAttribute = "attribute"
	SubjectGroup     = "attribute_group"
	SubjectWorkItem  = "work_item"
	SubjectEpic      = "epic"
)

// Event is one change to a project.
type Event struct {
	Project string
	Action  string
	Actor   string
	// SubjectKind and SubjectID name what the change was to.
	SubjectKind, SubjectID string
	// From and To are a name, a status, a role or a parent before and after.
	From, To string
	// ManagersOnly is a change only the project's managers read.
	ManagersOnly bool
}

// Write records events in tx, the transaction of the change they record.
func Write(ctx context.Context, tx *sql.Tx, events ...Event) error {
	for _, e := range events {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value, managers_only, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, clock_timestamp())`,
			e.Project, e.Action, e.Actor, producedby.ByAgent(ctx), e.SubjectKind, e.SubjectID, e.From, e.To, e.ManagersOnly); err != nil {
			return fmt.Errorf("record project history: %w", err)
		}
	}
	return nil
}
