package workitem

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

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

// ArchiveFilter narrows and orders a list of archived items. A date is
// YYYY-MM-DD, a day in UTC, and both ends of a range are in it.
type ArchiveFilter struct {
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

// checked is the filter with its words and dates checked.
func (f ArchiveFilter) checked() (ArchiveFilter, error) {
	f.Outcome, f.Sort = strings.ToLower(strings.TrimSpace(f.Outcome)), strings.ToLower(strings.TrimSpace(f.Sort))
	if f.Sort == "" {
		f.Sort = SortArchived
	}
	if !slices.Contains(Sorts, f.Sort) {
		return f, refused("sort is one of " + strings.Join(Sorts, ", "))
	}
	if !slices.Contains([]string{"", OutcomeDone, OutcomeDropped, StateBacklog}, f.Outcome) {
		return f, refused("outcome is done, dropped or backlog")
	}
	for _, d := range []*string{&f.ClosedFrom, &f.ClosedTo, &f.ArchivedFrom, &f.ArchivedTo} {
		on, err := parseDue(*d)
		if err != nil {
			return f, refused("a date is written as YYYY-MM-DD")
		}
		*d = on
	}
	f.Offset = max(f.Offset, 0)
	return f, nil
}

// archive adds which archived items the list holds to s, and narrows them.
func (f *ItemFilter) archive(s *worksql.Statement) {
	switch f.Archived {
	case ArchivedToo:
	case ArchivedOnly:
		s.Keep("w.archived_at IS NOT NULL")
		f.Archive.conditions(s)
	default:
		s.Keep("w.archived_at IS NULL")
	}
}

func (f *ArchiveFilter) conditions(s *worksql.Statement) {
	const closedAt = "st.text_value = 'ato_work_closed' AND st.set_at"
	switch f.Outcome {
	case "":
	case StateBacklog:
		s.Keep("NOT w.archived_closed")
	default:
		s.Where("oc.text_value = ", optionPrefixWork+f.Outcome, "")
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

// order is the list's order: the board's, or the one an archive list names.
func (f *ItemFilter) order() string {
	by, ok := sortSQL[f.Archive.Sort]
	if f.Archived != ArchivedOnly || !ok {
		return itemOrder
	}
	way := " DESC"
	if f.Archive.Ascending {
		way = " ASC"
	}
	return " ORDER BY " + by + way + " NULLS LAST, w.page_id"
}

// stateRefusal refuses a word that is not a state, naming the ones there are.
func stateRefusal() error { return refused("a state is one of " + strings.Join(States, ", ")) }

// checkStates refuses a list asked for by a state there is not.
func checkStates(states []string) error {
	if slices.ContainsFunc(states, func(s string) bool { return !validState(s) }) {
		return stateRefusal()
	}
	return nil
}

// ArchivePage is one page of archived work items.
type ArchivePage struct {
	Items []Item `json:"items"`
	// Total is how many archived items the filters keep.
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	// CanArchive is whether the reader restores items here: Lead.
	CanArchive bool `json:"can_archive"`
}

// Page sizes of the archive.
const (
	archivePage    = 50
	maxArchivePage = 200
)

// ArchiveOf is a page of a project's archived work items, for anyone who opens
// the project, or of every project actor opens when projectID is "".
func (s *Service) ArchiveOf(ctx context.Context, actor project.Actor, projectID string, f ItemFilter) (*ArchivePage, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, err
	}
	if projectID != "" && !r.opens(projectID) {
		return nil, project.ErrNotFound
	}
	f.Archived = ArchivedOnly
	if f, err = s.listFilter(ctx, r, f, projectID); err != nil {
		return nil, err
	}
	if f.Archive, err = f.Archive.checked(); err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = archivePage
	}
	f.Limit = min(f.Limit, maxArchivePage)
	out := &ArchivePage{Limit: f.Limit, Offset: f.Archive.Offset, CanArchive: r.leads(projectID)}
	if out.Items, err = s.items(ctx, r, f); err != nil {
		return nil, err
	}
	out.Total, err = s.countItems(ctx, r, f)
	return out, err
}

// Led is the work item each of refs names, for a change only a Lead makes, or
// why it is refused: a reference the caller does not open, an epic, or a
// project they do not lead. what names the change, as "archiving".
func (w *Writer) Led(ctx context.Context, refs []string, in, what string) []Changed {
	out := make([]Changed, len(refs))
	found, ids := make([]ledItem, 0, len(refs)), make([]string, 0, len(refs))
	for i, ref := range refs {
		f, err := w.s.locate(ctx, w.r, ref, in)
		switch {
		case err != nil:
			out[i].Err = err
		case f.kind != KindItem:
			out[i].Err = refused(workref.Quoted(ref) + " is an epic; " + what + " is for work items")
		case !w.r.leads(f.project):
			out[i].Err = w.LeadOf(f.project, what)
		default:
			found, ids = append(found, ledItem{at: i, ref: ref, id: f.id}), append(ids, f.id)
		}
	}
	if len(ids) > 0 {
		w.readLed(ctx, ids, found, out)
	}
	return out
}

// ledItem is a reference that names a work item the caller leads.
type ledItem struct {
	at      int
	ref, id string
}

// readLed fills out with the items found.
func (w *Writer) readLed(ctx context.Context, ids []string, found []ledItem, out []Changed) {
	byID, err := w.ByID(ctx, ids)
	for _, f := range found {
		it, ok := byID[f.id]
		switch {
		case err != nil:
			out[f.at].Err = err
		case !ok:
			out[f.at].Err = &NotFoundError{Ref: f.ref}
		default:
			out[f.at].Item = it
		}
	}
}

// LeadOf refuses a change only a Lead makes to a project the caller does not
// open, as one that does not exist, or does not lead.
func (w *Writer) LeadOf(projectID, what string) error {
	switch {
	case !w.r.opens(projectID):
		return project.ErrNotFound
	case !w.r.leads(projectID):
		return fmt.Errorf("refused: %s work items needs Lead on project %s: %w", what, w.r.projects[projectID].Name, ErrNotAllowed)
	}
	return nil
}

// Search is what the work search source looks for.
type Search struct {
	Query string
	// Archived adds the archived work items.
	Archived bool
	Limit    int
}

// Find is the epics and the work items a search finds among the projects actor
// opens now, each checked again against them.
func (s *Service) Find(ctx context.Context, actor project.Actor, q Search) ([]Epic, []Item, error) {
	r, err := s.readable(ctx, actor)
	if err != nil {
		return nil, nil, err
	}
	epics, err := s.epicList(ctx, r, EpicFilter{Query: q.Query, Limit: q.Limit})
	if err != nil {
		return nil, nil, err
	}
	f := ItemFilter{Query: q.Query, Limit: q.Limit}
	if q.Archived {
		f.Archived = ArchivedToo
	}
	items, err := s.items(ctx, r, f)
	if err != nil {
		return nil, nil, err
	}
	epics = slices.DeleteFunc(epics, func(e Epic) bool { return !r.opens(e.Project) })
	return epics, slices.DeleteFunc(items, func(it Item) bool { return !r.opens(it.Project) }), nil
}
