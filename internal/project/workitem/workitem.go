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
package workitem

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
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
	StateDoing   = "doing"
	StateBlocked = "blocked"
	StateClosed  = "closed"
)

// States is every state, in the board's order.
var States = []string{StateBacklog, StateTodo, StateDoing, StateBlocked, StateClosed}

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

// The fixed ids of the built-in groups' attributes and options (migration
// 000335).
const (
	attrState         = "atr_work_state"
	attrAssignee      = "atr_work_assignee"
	attrDue           = "atr_work_due"
	attrBlockedReason = "atr_work_blocked_reason"
	attrBlockedBy     = "atr_work_blocked_by"
	attrOutcome       = "atr_work_outcome"
	attrEpicStatus    = "atr_epic_status"
	attrEpicOwner     = "atr_epic_owner"
	attrEpicDue       = "atr_epic_due"
	groupItem         = "agr_project_work_item"
	groupEpic         = "agr_project_epic"
	optionPrefixWork  = "ato_work_"
	optionPrefixEpic  = "ato_epic_"
)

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

// ConflictError is a change made against a version that is no longer the
// current one. It says who changed it since and what they changed.
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// NotFoundError is a reference no epic or work item the reader opens has, in
// words that are the same whether something is there or not.
type NotFoundError struct{ Ref string }

func (e *NotFoundError) Error() string {
	return "no epic or work item " + quoted(e.Ref) + " in a project you are on the team of"
}

func (*NotFoundError) Unwrap() error { return ErrNotFound }

// quoted is a reference as an answer repeats it: one that is not in a
// reference's form is not repeated, as it may be anything.
func quoted(ref string) string {
	if refForm(ref) {
		return `"` + ref + `"`
	}
	return "(not a reference)"
}

// maxRefLen is the longest text read as a reference or a page id.
const maxRefLen = 80

// refForm reports whether s looks like a reference or a page id.
func refForm(s string) bool {
	if s == "" || len(s) > maxRefLen {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return !refRune(r) }) < 0
}

// refRune reports whether r may be in a reference or a page id.
func refRune(r rune) bool {
	return r == '-' || r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9')
}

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
	return quoted(e.Ref) + " is in more than one of your projects: " + strings.Join(parts, "; ") + ". Name it by its id, or with project"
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
	Doing        int `json:"doing"`
}

// Ref names another item briefly.
type Ref struct {
	ID        string `json:"id"`
	Reference string `json:"reference"`
	Title     string `json:"title"`
	Due       string `json:"due,omitempty"`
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
	State   string `json:"state" example:"doing"`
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
	Late      bool      `json:"late"`
	StateAt   time.Time `json:"state_at"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	PortalURL string    `json:"portal_url,omitempty"`
	// History is each change of state, assignee, due date and epic, oldest
	// first, read with one item and never in a list: what its discussion
	// shows between the replies.
	History []Change `json:"history,omitempty"`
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

// Reference is a project's key and a number, as in WEB-42.
func Reference(key string, n int) string {
	if key == "" {
		key = "WORK"
	}
	return key + "-" + strconv.Itoa(n)
}

// splitRef reads WEB-42 as the key and the number; ok is false for anything
// else.
func splitRef(ref string) (key string, n int, ok bool) {
	ref = strings.TrimSpace(ref)
	i := strings.LastIndexByte(ref, '-')
	if i <= 0 || i == len(ref)-1 {
		return "", 0, false
	}
	for _, r := range ref[i+1:] {
		if r < '0' || r > '9' {
			return "", 0, false
		}
		n = n*decimal + int(r-'0')
		if n > maxNumber {
			return "", 0, false
		}
	}
	return strings.ToUpper(ref[:i]), n, true
}

// decimal is the base a reference's number is written in.
const decimal = 10

// MaxKeyLen is the longest project key.
const MaxKeyLen = 10

// ValidKey reports whether k is a project key: 1 to 10 capital letters and
// digits, starting with a letter.
func ValidKey(k string) bool {
	if k == "" || len(k) > MaxKeyLen || k[0] < 'A' || k[0] > 'Z' {
		return false
	}
	return strings.IndexFunc(k, notKeyRune) < 0
}

// notKeyRune reports whether r is neither a capital letter nor a digit.
func notKeyRune(r rune) bool {
	return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
}

const (
	// suggestedFromOne is how many letters of a one-word name a suggested
	// key takes, and suggestedWords how many words' first letters a longer
	// name's does.
	suggestedFromOne = 3
	suggestedWords   = 4
	// maxNumber is the largest number a reference is read with.
	maxNumber = 1 << 30
)

// SuggestKey is the key suggested from a project's name, as migration 000335
// writes it: the first letters of its first four words, or the first three
// letters of a one-word name.
func SuggestKey(name string) string {
	words := strings.FieldsFunc(strings.ToUpper(name), notKeyRune)
	switch {
	case len(words) == 0:
		return "WORK"
	case len(words) == 1:
		w := words[0]
		if len(w) > suggestedFromOne {
			w = w[:suggestedFromOne]
		}
		return w
	}
	initials := make([]byte, 0, suggestedWords)
	for i := 0; i < len(words) && i < suggestedWords; i++ {
		initials = append(initials, words[i][0])
	}
	return string(initials)
}
