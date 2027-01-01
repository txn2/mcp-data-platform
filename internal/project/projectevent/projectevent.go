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
	"strings"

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
	// assignee's or owner's address, a date, both as Dates has them (#3591), or
	// an epic's page id: never a title or text, which are read from the page when
	// the entry is shown.
	WorkCreated  = "work_created"
	WorkState    = "work_state"
	WorkAssigned = "work_assigned"
	WorkStart    = "work_start"
	WorkDue      = "work_due"
	WorkDates    = "work_dates"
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
	EpicStart     = "epic_start"
	EpicDue       = "epic_due"
	EpicDates     = "epic_dates"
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
	// The days of a log closed on the project, or open again (#3737). The
	// subject is the log, and From and To the last closed day before and after,
	// "" for none.
	LogClosed = "log_closed"
	LogOpened = "log_opened"
	// A date of the project (#3592). The subject is the date, and From and To
	// its day or days before and after, as Days has them.
	DateAdded    = "date_added"
	DateChanged  = "date_changed"
	DateRemoved  = "date_removed"
	DateRestored = "date_restored"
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
	SubjectDate      = "date"
)

// betweenDates parts the two dates of a change of both.
const betweenDates = "/"

// Dates is a start and a due date as one value of a change of both, "" when an
// item has neither.
func Dates(start, due string) string {
	if start == "" && due == "" {
		return ""
	}
	return start + betweenDates + due
}

// SplitDates is the start and the due date a value of Dates holds.
func SplitDates(both string) (start, due string) {
	start, due, _ = strings.Cut(both, betweenDates)
	return start, due
}

// DateActions is what the history calls a change of a start date, of a due date,
// and of both in one change (#3591).
type DateActions struct{ Start, Due, Both string }

// OfWork and OfEpic are those of a work item and of an epic.
var (
	OfWork = DateActions{Start: WorkStart, Due: WorkDue, Both: WorkDates}
	OfEpic = DateActions{Start: EpicStart, Due: EpicDue, Both: EpicDates}
)

// Said is e as the change of a start and a due date from was to now, each "" for
// none: one entry, also when both changed. It is false when neither did.
func (a DateActions) Said(e Event, was, now [2]string) (Event, bool) {
	switch {
	case now == was:
		return e, false
	case now[0] == was[0]:
		e.Action, e.From, e.To = a.Due, was[1], now[1]
	case now[1] == was[1]:
		e.Action, e.From, e.To = a.Start, was[0], now[0]
	default:
		e.Action, e.From, e.To = a.Both, Dates(was[0], was[1]), Dates(now[0], now[1])
	}
	return e, true
}

// Days is a day, or the first and the last of several, as one value.
func Days(first, last string) string {
	if last == "" {
		return first
	}
	return first + betweenDates + last
}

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
	// Before and After are what an attribute held, in words, or a logbook's
	// entry, as the logbook writes it. The history keeps them only for an
	// attribute a log is compared with (#3713). For the rest they are what an
	// automation that runs for the change is told of it (#3740).
	Before, After string
}

// What an automation runs for (#3740), as script_project_handlers.events holds it.
// The last three are no change of these: one is a day that passed, one a sum
// that was reached, and a comment is written where discussions are kept.
const (
	OnCreated   = "created"
	OnState     = "state"
	OnAssigned  = "assigned"
	OnDue       = "due"
	OnMoved     = "moved"
	OnArchived  = "archived"
	OnAttribute = "attribute"
	OnEntry     = "entry"
	OnMember    = "member"
	OnLinked    = "linked"
	OnLate      = "late"
	OnBudget    = "budget"
	OnComment   = "comment"
)

// On is every one of them.
var On = []string{
	OnCreated, OnState, OnAssigned, OnDue, OnLate, OnMoved, OnArchived, OnAttribute, OnEntry, OnBudget, OnComment, OnMember, OnLinked,
}

// The actions of the three that are no change in a project's history.
const (
	BecameLate    = "became_late"
	BudgetReached = "budget_reached"
	Commented     = "commented"
)

// StatusArchived is the status of an epic that is archived, which is a status
// and not a change of its own.
const StatusArchived = "archived"

// runsFor is what an automation runs for, by the change that is it.
var runsFor = map[string][]string{
	WorkCreated: {OnCreated}, EpicCreated: {OnCreated},
	WorkState: {OnState}, EpicStatus: {OnState},
	WorkAssigned: {OnAssigned}, EpicOwner: {OnAssigned},
	WorkDue: {OnDue}, EpicDue: {OnDue}, WorkDates: {OnDue}, EpicDates: {OnDue},
	WorkMoved:    {OnMoved},
	WorkArchived: {OnArchived}, WorkRestored: {OnArchived},
	AttributeSet:  {OnAttribute},
	LogEntryAdded: {OnEntry}, LogEntryChanged: {OnEntry}, LogEntryRemoved: {OnEntry},
	MemberAdded: {OnMember}, MemberGone: {OnMember},
	Linked: {OnLinked},
}

// on is what an automation runs for that e is, the closest first: none for a
// change no automation is run for.
func (e *Event) on() []string {
	switch e.Action {
	case EpicStatus:
		if e.From == StatusArchived || e.To == StatusArchived {
			return []string{OnArchived, OnState}
		}
	case WorkAssigned, EpicOwner:
		if e.To == "" {
			return nil
		}
	}
	return runsFor[e.Action]
}

// writeSQL adds the events to the history, and each once to every handler that
// runs for it (project_handlers_for), in one statement: an event no handler runs
// for costs a look at the handlers.
const writeSQL = `
	WITH given AS (
		SELECT e.*, e.kind = 'attribute' AND EXISTS (SELECT 1 FROM project_logs WHERE budget_attribute = e.subject) AS budget
		  FROM unnest($1::text[], $2::text[], $3::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::bool[], $10::text[], $11::text[], $12::text[])
		       WITH ORDINALITY AS e(project, action, actor, kind, subject, was, now, managers, before, after, runs, n)
	), written AS (
		INSERT INTO project_events (project_id, action, actor, by_agent, subject_kind, subject_id, from_value, to_value, managers_only, value_before, value_after, created_at)
		SELECT e.project, e.action, e.actor, $4, e.kind, e.subject, e.was, e.now, e.managers,
		       CASE WHEN e.budget THEN e.before ELSE '' END, CASE WHEN e.budget THEN e.after ELSE '' END, clock_timestamp()
		  FROM given e ORDER BY e.n
		RETURNING id
	), placed AS (
		SELECT e.*, w.id AS change FROM given e JOIN (SELECT id, row_number() OVER (ORDER BY id) AS n FROM written) w ON w.n = e.n
	)
	INSERT INTO project_handler_events (handler_id, event, call_id, action, project_id, change_id, subject_kind, subject_id, item_id,
	                                    from_value, to_value, value_before, value_after, actor, by_agent, run_id)
	SELECT h.handler_id, h.event, COALESCE(NULLIF($13, ''), 'tx' || pg_current_xact_id()::text), e.action, e.project, e.change, e.kind, e.subject,
	       CASE WHEN e.kind IN ('work_item', 'epic') THEN e.subject WHEN e.kind IN ('attribute', 'log_entry') THEN e.was ELSE '' END,
	       e.was, e.now, e.before, e.after, e.actor, $4, $14
	  FROM placed e CROSS JOIN LATERAL project_handlers_for(e.project, string_to_array(NULLIF(e.runs, ''), ',')) h
	 ORDER BY e.n`

// Write records events in tx, the transaction of the change they record, in the
// order given, and hands each to the automations that run for it.
func Write(ctx context.Context, tx *sql.Tx, events ...Event) error {
	n := len(events)
	if n == 0 {
		return nil
	}
	projects, actions, actors, kinds := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	subjects, from, to, managers := make([]string, n), make([]string, n), make([]string, n), make([]bool, n)
	before, after, runs := make([]string, n), make([]string, n), make([]string, n)
	for i := range events {
		e := &events[i]
		projects[i], actions[i], actors[i], kinds[i] = e.Project, e.Action, e.Actor, e.SubjectKind
		subjects[i], from[i], to[i], managers[i] = e.SubjectID, e.From, e.To, e.ManagersOnly
		before[i], after[i], runs[i] = e.Before, e.After, strings.Join(e.on(), ",")
	}
	if _, err := tx.ExecContext(ctx, writeSQL,
		pq.Array(projects), pq.Array(actions), pq.Array(actors), producedby.ByAgent(ctx), pq.Array(kinds), pq.Array(subjects),
		pq.Array(from), pq.Array(to), pq.Array(managers), pq.Array(before), pq.Array(after), pq.Array(runs),
		producedby.CallID(ctx), producedby.RunID(ctx)); err != nil {
		return fmt.Errorf("record project history: %w", err)
	}
	return nil
}
