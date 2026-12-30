// Package workitem is a project's epics and work items (#3259, #3261): what is
// to be done, who is doing it and how far it is.
//
// An epic belongs to one project and a work item to one epic. Each is a
// knowledge page the project owns, so its text, versions and team access are
// the ones project pages have; its state, assignee, owner and dates are values
// of two built-in attribute groups no administrator can change. A reference
// such as WEB-42 is the project's key and the number of the item in it.
//
// One Service reads and changes them, for the portal's board and pages,
// manage_project, My work and search alike. Every read is of the projects the
// reader can open at that moment, joined in the statement, so a list, a count
// and a total hold only what the reader may see. A reference in a project the
// reader cannot open answers exactly as one that does not exist.
//
// An archived item (#3575) keeps its state and its reference and is out of
// every list, count and total that does not ask for it. workarchive puts items
// in the archive and takes them out; everything here refuses to change one.
package workitem

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
)

// The two kinds.
const (
	KindEpic = "epic"
	KindItem = "work_item"
)

// The states of a work item, in the order the board shows them.
const (
	StateBacklog = "backlog"
	StateTodo    = "todo"
	StateBlocked = "blocked"
	StateClosed  = "closed"
)

// States is every state, in the board's order.
var States = []string{StateBacklog, StateTodo, StateBlocked, StateClosed}

// The outcomes of a closed work item.
const (
	OutcomeDone    = "done"
	OutcomeDropped = "dropped"
)

// The statuses of an epic: a dated one is open or closed, a perpetual one
// active or archived.
const (
	EpicOpen     = "open"
	EpicClosed   = "closed"
	EpicActive   = "active"
	EpicArchived = "archived"
)

// OngoingTitle is the perpetual epic every project starts with.
const OngoingTitle = "Ongoing work"

// LatelyDays is how far back "lately closed" reaches.
const LatelyDays = 14

// dateForm is how a due date is written and read.
const dateForm = "2006-01-02"

// Errors read by identity.
var (
	// ErrNotFound is an epic or a work item that does not exist or that the
	// reader cannot open: the two answer alike.
	ErrNotFound = errors.New("no such epic or work item")
	// ErrNotAllowed is a change the reader's role does not make.
	ErrNotAllowed = errors.New("not allowed")
)

// RefusedError is a request the rules refuse, with the reason a person reads.
// It names what is missing, never a value that was sent.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

func refused(msg string) error { return &RefusedError{Msg: msg} }

// archivedRefusal refuses a change to an archived item.
func archivedRefusal(ref string) error {
	return refused(ref + " is archived: a Lead restores it before it can be changed")
}

// ConflictError is a change made against a version that is no longer the
// current one. It says who changed it since and what they changed.
type ConflictError struct {
	Msg string
	By  string
	At  time.Time
}

func (e *ConflictError) Error() string { return e.Msg }

// NotFoundError is a reference no epic or work item the reader opens has, in
// words that are the same whether something is there or not.
type NotFoundError struct{ Ref string }

func (e *NotFoundError) Error() string {
	return "no epic or work item " + workref.Quoted(e.Ref) + " in a project you are on the team of"
}

func (*NotFoundError) Unwrap() error { return ErrNotFound }

// AmbiguousError is a reference that fits several items the reader opens, as
// two projects may share a key: it lists them.
type AmbiguousError struct {
	Ref     string
	Matches []Match
}

// Match is one item a reference fits.
type Match struct {
	ID          string `json:"id"`
	Reference   string `json:"reference"`
	Title       string `json:"title"`
	Project     string `json:"project"`
	ProjectName string `json:"project_name"`
}

func (e *AmbiguousError) Error() string {
	parts := make([]string, 0, len(e.Matches))
	for _, m := range e.Matches {
		parts = append(parts, m.Title+" in "+m.ProjectName+" (id "+m.ID+")")
	}
	return workref.Quoted(e.Ref) + " is in more than one of your projects: " + strings.Join(parts, "; ") + ". Name it by its id, or with project"
}

// Epic is an epic as its reader sees it.
type Epic struct {
	ID          string `json:"id" example:"kp_51b2..."`
	Reference   string `json:"reference" example:"WEB-3"`
	Number      int    `json:"number" example:"3"`
	Project     string `json:"project" example:"prj_7c1f..."`
	ProjectName string `json:"project_name" example:"Acme website"`
	Title       string `json:"title" example:"Survey launch"`
	// Text is the epic's page body; lists leave it out.
	Text string `json:"text,omitempty"`
	// Version rises with every change; a change sent with an older one is
	// refused.
	Version int    `json:"version"`
	Owner   string `json:"owner,omitempty" example:"priya@example.com"`
	// Perpetual is an epic with no due date that is never closed.
	Perpetual bool   `json:"perpetual"`
	Status    string `json:"status" example:"open"`
	Due       string `json:"due,omitempty" example:"2027-01-15"`
	// Late is a dated epic past its due date and not closed.
	Late bool `json:"late"`
	// SubProject is the sub-project the epic led to, when the reader opens it.
	SubProject *SubProject `json:"sub_project,omitempty"`
	Counts     Counts      `json:"counts"`
	// Moved is the open work items the change that answers with this epic moved
	// to another one, by id (#3321).
	Moved []string `json:"moved,omitempty"`
	// AtRisk lists the open work items due after a dated epic is.
	AtRisk    []Ref     `json:"at_risk"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// PortalURL is where a person opens it, set where the deployment names
	// its portal's address.
	PortalURL string `json:"portal_url,omitempty"`
	// History is each change of status, owner and due date, oldest first,
	// read with one epic and never in a list.
	History []Change `json:"history,omitempty"`
	Attributes
}

// SubProject is the project an epic led to.
type SubProject struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Counts is how an epic's work items stand. Closed lately is within LatelyDays.
type Counts struct {
	Total        int `json:"total"`
	Open         int `json:"open"`
	Closed       int `json:"closed"`
	ClosedLately int `json:"closed_lately"`
	Late         int `json:"late"`
	Blocked      int `json:"blocked"`
}

// Ref names another item briefly.
type Ref struct {
	ID        string `json:"id"`
	Reference string `json:"reference"`
	Title     string `json:"title"`
	Due       string `json:"due,omitempty"`
	// State and Assignee are how the item a Blocked one waits on stands, and
	// how each that waits for one does (#3320).
	State    string `json:"state,omitempty" example:"todo"`
	Assignee string `json:"assignee,omitempty" example:"sam@example.com"`
	// Archived marks an item in the archive.
	Archived bool `json:"archived,omitempty"`
}

// Item is a work item as its reader sees it.
type Item struct {
	ID          string `json:"id" example:"kp_9a10..."`
	Reference   string `json:"reference" example:"WEB-42"`
	Number      int    `json:"number" example:"42"`
	Project     string `json:"project" example:"prj_7c1f..."`
	ProjectName string `json:"project_name" example:"Acme website"`
	Epic        string `json:"epic" example:"kp_51b2..."`
	EpicRef     string `json:"epic_reference" example:"WEB-3"`
	EpicTitle   string `json:"epic_title" example:"Survey launch"`
	Title       string `json:"title" example:"Send the survey text after the sale"`
	// Text is the item's page body; lists leave it out.
	Text string `json:"text,omitempty"`
	// Version rises with every change; a change sent with an older one is
	// refused.
	Version int    `json:"version"`
	State   string `json:"state" example:"todo"`
	// Rank is where the item stands in its board column, lowest first.
	Rank float64 `json:"rank"`
	// BlockedReason is the line a Blocked item gives, and BlockedBy the work
	// item it waits on, when that is the reason.
	BlockedReason string `json:"blocked_reason,omitempty"`
	BlockedBy     *Ref   `json:"blocked_by,omitempty"`
	Outcome       string `json:"outcome,omitempty" example:"done"`
	Assignee      string `json:"assignee,omitempty" example:"sam@example.com"`
	// AssigneeOffTeam marks an assignee who can no longer open the project.
	AssigneeOffTeam bool   `json:"assignee_off_team,omitempty"`
	Due             string `json:"due,omitempty" example:"2026-12-19"`
	// Late is an item past its due date and not closed.
	Late    bool      `json:"late"`
	StateAt time.Time `json:"state_at"`
	// ArchivedAt and ArchivedBy are when the item was archived and by whom;
	// both are left out of an item that is not. It keeps its state.
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	ArchivedBy string     `json:"archived_by,omitempty" example:"dana@example.com"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	// UpdatedAt is the last change of its text or of a value such as its state.
	UpdatedAt time.Time `json:"updated_at"`
	PortalURL string    `json:"portal_url,omitempty"`
	// Waiting is the open work items blocked by this one, read with one item
	// and never in a list (#3320).
	Waiting []Ref `json:"waiting,omitempty"`
	// History is each change of state, assignee, due date, epic, title and
	// text, oldest first, read with one item and never in a list: what its
	// discussion shows between the replies. A change of title or text has the
	// page's version before and after as its values, and a change of an
	// attribute its label as To (#3711).
	History []Change `json:"history,omitempty"`
	Attributes
}

// Attributes is what an epic or a work item holds of the groups an
// administrator defines (#3711), as its reader sees them.
type Attributes struct {
	// Groups is each group with its values: all of a group's attributes on an
	// item read alone, and in a tool's list only the ones that hold a value.
	Groups []attribute.GroupView `json:"attributes,omitzero"`
	// Shown is the values a list of the portal has a column for.
	Shown []linkfilter.RowAttribute `json:"shown,omitzero"`
	// Logged is what is recorded on it, and beneath an epic, in each log, with
	// its budget (#3713): in a list alone, and left out where there are no logs.
	Logged []logview.Logged `json:"logged,omitzero"`
}

// Change is one recorded change of an epic or a work item: the value before
// and after, who made it and whether an agent made it for them.
type Change struct {
	Action string    `json:"action" example:"work_assigned"`
	Actor  string    `json:"actor" example:"dana@example.com"`
	Agent  bool      `json:"agent"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	At     time.Time `json:"at"`
	// Entry is the entry of a log a change is about, whose log is To (#3712).
	Entry string `json:"entry,omitempty" example:"ent_91b2..."`
	// Before and After are what an attribute held that a log is compared with
	// (#3713), for a reader of the attribute: "" for nothing, and both left out
	// for any other change.
	Before *string `json:"before,omitempty" example:"8h"`
	After  *string `json:"after,omitempty" example:"12h"`
}

// open reports whether the item is not closed.
func (it *Item) open() bool { return it.State != StateClosed }

// closedSince reports whether the item closed at or after t.
func (it *Item) closedSince(t time.Time) bool {
	return it.State == StateClosed && !it.StateAt.Before(t)
}

// late reports whether a due date is before today.
func late(due string, today time.Time) bool {
	if due == "" {
		return false
	}
	d, err := time.Parse(dateForm, due)
	return err == nil && d.Before(day(today))
}

// day is t's date at midnight UTC.
func day(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// validState reports whether s is a state.
func validState(s string) bool { return slices.Contains(States, s) }

// parseDue is a due date in its one form, "" for none.
func parseDue(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if t, err := time.Parse(dateForm, raw); err == nil {
		return t.Format(dateForm), nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC().Format(dateForm), nil
	}
	return "", refused("a due date is written as YYYY-MM-DD")
}
