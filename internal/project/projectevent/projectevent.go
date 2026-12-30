// Package projectevent is the record a project keeps of its own changes
// (#3159): one row in project_events for each thing changed, written in the
// transaction of the change. A row names what changed by reference, so what it
// says is decided when it is read, and it never holds an attribute's value: but
// for one a log is compared with (#3713), whose value before and after each
// change is what explains a budget.
package projectevent

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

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
	WorkArchived = "work_archived"
	WorkRestored = "work_restored"
	// A change of the title or the text, whose From and To are the page's
	// versions before and after (#3320).
	WorkRenamed   = "work_renamed"
	WorkDescribed = "work_described"
	EpicRenamed   = "epic_renamed"
	EpicDescribed = "epic_described"
	EpicCreated   = "epic_created"
	EpicStatus    = "epic_status"
	EpicOwner     = "epic_owner"
	EpicDue       = "epic_due"
	KeyChanged    = "key_changed"
	// A page of the project that went under another, whose ids are From and To,
	// was deleted, or came back (#3323).
	PageMoved    = "page_moved"
	PageDeleted  = "page_deleted"
	PageRestored = "page_restored"
	// An entry of a log on the project, an epic or a work item (#3712). The
	// subject is the entry, From the item it is on, "" for the project itself,
	// and To the log: what the entry holds is never here.
	LogEntryAdded   = "log_entry_added"
	LogEntryChanged = "log_entry_changed"
	LogEntryRemoved = "log_entry_removed"
	// A log turned on or off for the project.
	LogOn  = "log_on"
	LogOff = "log_off"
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
	SubjectPage      = "project_page"
	SubjectLogEntry  = "log_entry"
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
	// Before and After are what an attribute held, in words. They are kept only
	// for one a log is compared with (#3713), and dropped for any other.
	Before, After string
}

// Write records events in tx, the transaction of the change they record, in the
// order given.
func Write(ctx context.Context, tx *sql.Tx, events ...Event) error {
	n := len(events)
	if n == 0 {
		return nil
	}
	projects, actions, actors, kinds := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	subjects, from, to, managers := make([]string, n), make([]string, n), make([]string, n), make([]bool, n)
	before, after := make([]string, n), make([]string, n)
	for i, e := range events {
		projects[i], actions[i], actors[i], kinds[i] = e.Project, e.Action, e.Actor, e.SubjectKind
		subjects[i], from[i], to[i], managers[i] = e.SubjectID, e.From, e.To, e.ManagersOnly
		before[i], after[i] = e.Before, e.After
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value, managers_only, value_before, value_after, created_at)
		SELECT e.project, e.action, e.actor, $4, e.kind, e.subject, e.was, e.now, e.managers,
		       CASE WHEN l.budget THEN e.before ELSE '' END, CASE WHEN l.budget THEN e.after ELSE '' END, clock_timestamp()
		  FROM unnest($1::text[], $2::text[], $3::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::bool[], $10::text[], $11::text[])
		       WITH ORDINALITY AS e(project, action, actor, kind, subject, was, now, managers, before, after, n)
		 CROSS JOIN LATERAL (SELECT e.kind = 'attribute' AND EXISTS (SELECT 1 FROM project_logs WHERE budget_attribute = e.subject) AS budget) l
		 ORDER BY e.n`,
		pq.Array(projects), pq.Array(actions), pq.Array(actors), producedby.ByAgent(ctx), pq.Array(kinds), pq.Array(subjects),
		pq.Array(from), pq.Array(to), pq.Array(managers), pq.Array(before), pq.Array(after)); err != nil {
		return fmt.Errorf("record project history: %w", err)
	}
	return nil
}
