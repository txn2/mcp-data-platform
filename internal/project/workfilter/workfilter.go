// Package workfilter is what narrows and orders a list of epics or work items,
// as conditions of the statements in worksql. A list is always of the projects
// its reader opens; a filter only narrows that.
package workfilter

import (
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// closeParen ends a condition opened around a value.
const closeParen = ")"

// dateForm is how a date is written and read.
const dateForm = "2006-01-02"

// fromBacklog is the outcome of an item archived from Backlog, which has none.
const fromBacklog = "backlog"

// Items narrows a list of work items. Every list is of the projects the
// reader opens; a filter only narrows that.
type Items struct {
	// Projects keeps these projects' items.
	Projects []string
	// Epic keeps one epic's items, by its page id.
	Epic string
	// States keeps items in these states.
	States []string
	// WaitsFor keeps the items blocked by the one with this page id.
	WaitsFor string
	// Assignee keeps one person's items, by address; "none" keeps the items
	// no one is assigned.
	Assignee string
	// Late keeps open items past their due date.
	Late bool
	// DueBy keeps items due on or before a date (YYYY-MM-DD).
	DueBy string
	// Query keeps items whose title or text holds it.
	Query string
	// ClosedSince leaves out the items closed before it. AllClosed keeps a
	// board from setting it, for every closed item.
	ClosedSince time.Time
	AllClosed   bool
	// IDs keeps these items, by page id, archived or not.
	IDs []string
	// Archived says whether the list holds archived items: it leaves them out
	// when unset.
	Archived Archived
	// Archive narrows and orders a list of archived items.
	Archive Archive
	// Attributes keeps the items these attributes match (#3711), Found is what
	// they were read to be, once for the rows and every count beside them.
	Attributes workattr.Filter
	Found      workattr.Held
	// Body reads each item's text.
	Body  bool
	Limit int
}

// Conditions adds the filter's conditions to s.
func (f *Items) Conditions(s *worksql.Statement, today string) {
	f.Found.Keep(s)
	if len(f.Projects) > 0 {
		s.Where("w.project_id = ANY(", pq.Array(f.Projects), closeParen)
	}
	if f.Epic != "" {
		s.Where("w.epic_id = ", f.Epic, "")
	}
	if len(f.States) > 0 {
		s.Where(worksql.StateOption+" = ANY(", pq.Array(optionIDs(worksql.OptionWork, f.States)), closeParen)
	}
	if f.WaitsFor != "" {
		s.Where(worksql.WaitingFor, f.WaitsFor, worksql.EndHeld)
	}
	f.person(s)
	f.dates(s, today)
	s.Text(f.Query)
	if len(f.IDs) > 0 {
		s.Where("w.page_id = ANY(", pq.Array(f.IDs), closeParen)
		return
	}
	f.archived(s)
}

func (f *Items) person(s *worksql.Statement) {
	switch a := strings.ToLower(strings.TrimSpace(f.Assignee)); a {
	case "":
	case "none":
		s.Keep("COALESCE(asg.text_value, '') = ''")
	default:
		s.Where(worksql.AssignedTo, a, worksql.EndHeld)
	}
}

func (f *Items) dates(s *worksql.Statement, today string) {
	if f.Late {
		s.Where("COALESCE(st.text_value, '') <> 'ato_work_closed' AND due.text_value <> '' AND due.text_value < ", today, "")
	}
	if f.DueBy != "" {
		s.Where("due.text_value <> '' AND due.text_value <= ", f.DueBy, "")
	}
	if !f.ClosedSince.IsZero() {
		s.Where("(COALESCE(st.text_value, '') <> 'ato_work_closed' OR st.set_at >= ", f.ClosedSince, closeParen)
	}
}

// optionIDs is the option ids of keys under a prefix.
func optionIDs(prefix string, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, prefix+k)
	}
	return out
}

// Epics narrows a list of epics.
type Epics struct {
	Projects []string
	IDs      []string
	// Open leaves out closed and archived epics.
	Open bool
	// Query keeps epics whose title, text or discussion holds it, or that it
	// names by reference.
	Query string
	Body  bool
	Limit int
	// Found is what a filter by attributes keeps.
	Found workattr.Held
}

// Conditions adds the filter's conditions to s.
func (f *Epics) Conditions(s *worksql.Statement) {
	f.Found.Keep(s)
	if len(f.Projects) > 0 {
		s.Where("w.project_id = ANY(", pq.Array(f.Projects), closeParen)
	}
	if len(f.IDs) > 0 {
		s.Where("w.page_id = ANY(", pq.Array(f.IDs), closeParen)
	}
	if f.Open {
		s.Keep("COALESCE(es.text_value, '') NOT IN ('ato_epic_closed', 'ato_epic_archived')")
	}
	s.Text(f.Query)
}

// Archived says which work items a list holds.
type Archived int

// The archived items a list leaves out, holds alone, or holds with the rest.
const (
	ArchivedOut Archived = iota
	ArchivedOnly
	ArchivedToo
)

// The orders of an archive list.
const (
	SortArchived  = "archived"
	SortClosed    = "closed"
	SortReference = "reference"
	SortTitle     = "title"
)

// Sorts is every order of an archive list, the first the one used when none is
// named.
var Sorts = []string{SortArchived, SortClosed, SortReference, SortTitle}

const archivedAt = "w.archived_at"

// sortSQL is what each order compares. The item's id settles a tie, so a page
// never repeats or skips one.
var sortSQL = map[string]string{
	SortArchived:  archivedAt,
	SortClosed:    "CASE WHEN st.text_value = 'ato_work_closed' THEN st.set_at END",
	SortReference: "w.number",
	SortTitle:     "LOWER(pg.title)",
}

// Archive narrows and orders a list of archived items. A date is
// YYYY-MM-DD, a day in UTC, and both ends of a range are in it.
type Archive struct {
	// Outcome is done or dropped for closed items, backlog for the ones
	// archived from Backlog.
	Outcome string
	// ClosedFrom and ClosedTo are when an item was closed, ArchivedFrom and
	// ArchivedTo when it was archived.
	ClosedFrom, ClosedTo, ArchivedFrom, ArchivedTo string
	// Sort is one of Sorts, latest or last first unless Ascending.
	Sort      string
	Ascending bool
	// Offset is how many items of the list to pass over.
	Offset int
}

// archived adds which archived items the list holds to s, and narrows them.
func (f *Items) archived(s *worksql.Statement) {
	switch f.Archived {
	case ArchivedToo:
	case ArchivedOnly:
		s.Keep("w.archived_at IS NOT NULL")
		f.Archive.conditions(s)
	default:
		s.Keep("w.archived_at IS NULL")
	}
}

func (f *Archive) conditions(s *worksql.Statement) {
	const closedAt = "st.text_value = 'ato_work_closed' AND st.set_at"
	switch f.Outcome {
	case "":
	case fromBacklog:
		s.Keep("NOT w.archived_closed")
	default:
		s.Where("oc.text_value = ", worksql.OptionWork+f.Outcome, "")
	}
	for _, r := range []struct{ at, op, day string }{
		{closedAt, " >= ", f.ClosedFrom},
		{closedAt, " < ", dayAfter(f.ClosedTo)},
		{archivedAt, " >= ", f.ArchivedFrom},
		{archivedAt, " < ", dayAfter(f.ArchivedTo)},
	} {
		if r.day != "" {
			s.Where(r.at+r.op, r.day+"T00:00:00Z", "::timestamptz")
		}
	}
}

// dayAfter is the day after a date, "" for none.
func dayAfter(date string) string {
	t, err := time.Parse(dateForm, date)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, 1).Format(dateForm)
}

// Order is the list's order: the board's, or the one an archive list names.
func (f *Items) Order() string {
	by, ok := sortSQL[f.Archive.Sort]
	if f.Archived != ArchivedOnly || !ok {
		return worksql.ItemOrder
	}
	way := " DESC"
	if f.Archive.Ascending {
		way = " ASC"
	}
	return " ORDER BY " + by + way + " NULLS LAST, w.page_id"
}
