package planned

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectdate"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/span"
)

// ActionPlanned is the action of an entry of what is ahead.
const ActionPlanned = "planned"

const (
	idPrefix     = "planned:"
	usualEntries = 50
)

// History is a project's history with what is planned before it, for a caller
// that asks for a time that ends after today (#3594). Entries are the latest
// first, so what is furthest ahead comes first.
type History struct {
	Past interface {
		List(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Page, error)
	}
	Planned *Service
}

// List is a page of it. The next page starts after the entry a cursor names, by
// its day and id, so work planned while a caller pages moves none of the others.
func (h *History) List(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Page, error) {
	after, ahead := strings.CutPrefix(q.Cursor, idPrefix)
	ask, some := h.ahead(&q)
	if !some || (q.Cursor != "" && !ahead) {
		return h.Past.List(ctx, actor, q)
	}
	limit := min(cmp.Or(max(q.Limit, 0), usualEntries), timeline.MaxLimit)
	found, err := h.Planned.Of(ctx, actor, ask)
	if err != nil {
		return nil, err
	}
	entries := entriesOf(found, ask.First, ask.Last)
	entries = slices.DeleteFunc(entries, func(e timeline.Entry) bool { return after != "" && placeOf(&e) >= after })
	q.Cursor, q.Limit = "", max(limit-len(entries), 1)
	page, err := h.Past.List(ctx, actor, q)
	if err != nil {
		return nil, err
	}
	if len(entries) < limit {
		page.Entries = append(entries, page.Entries...)
		return page, nil
	}
	page.Entries = entries[:limit]
	page.NextCursor = idPrefix + placeOf(&entries[limit-1])
	return page, nil
}

// ahead is what q asks for of the days from today on, and whether it asks for any.
func (h *History) ahead(q *timeline.Query) (Ask, bool) {
	today := h.Planned.today()
	first, last := span.Days(q.From, q.To, time.UTC)
	ask := Ask{Project: q.Project, IncludeSubProjects: q.IncludeSubProjects, First: today, Last: last}
	if !q.From.IsZero() {
		ask.First = max(first, today)
	}
	if q.Actor != "" {
		ask.People = []string{strings.TrimSpace(q.Actor)}
	}
	return ask, !q.To.IsZero() && last >= today && plannedToo(q)
}

// plannedToo reports whether what q asks for can be planned: work and dates are
// of the project's own kind, and none of the actions of its history.
func plannedToo(q *timeline.Query) bool {
	return len(q.Actions) == 0 && (len(q.Kinds) == 0 || slices.Contains(q.Kinds, timeline.KindProject))
}

// placeOf is where an entry stands among the others.
func placeOf(e *timeline.Entry) string {
	return e.At.Format(time.DateOnly) + ":" + strings.TrimPrefix(e.ID, idPrefix)
}

// entriesOf is the open work and the dates of p that start, are due or end in the
// days from first to last, the last first. Each stands at the first such day it
// has: what only goes on through them has none and is left out.
func entriesOf(p *Planned, first, last string) []timeline.Entry {
	out := []timeline.Entry{}
	add := func(e timeline.Entry, id string, days ...string) {
		slices.Sort(days)
		for _, day := range days {
			if day < first || day > last {
				continue
			}
			at, err := time.Parse(time.DateOnly, day)
			if err != nil {
				continue // a value written before dates had one form
			}
			e.ID, e.At, e.Kind, e.Action, e.Planned = idPrefix+id, at, timeline.KindProject, ActionPlanned, true
			out = append(out, e)
			return
		}
	}
	for i := range p.Lines {
		l := &p.Lines[i]
		if l.Closed || l.State == stateClosed {
			continue
		}
		add(timeline.Entry{Name: l.Reference + " " + l.Title, Summary: l.said(), Path: l.Path, Project: l.Project, ProjectName: l.ProjectName}, l.ID, l.Start, l.Due)
	}
	for i := range p.Dates {
		d := &p.Dates[i]
		add(timeline.Entry{Name: d.Name, Summary: saidDate(d), Note: d.Note, Path: "/portal/projects/" + url.PathEscape(d.Project) + "/details", Project: d.Project, ProjectName: d.ProjectName}, d.ID, d.First, d.Last)
	}
	slices.SortFunc(out, func(a, b timeline.Entry) int { return cmp.Compare(placeOf(&b), placeOf(&a)) })
	return out
}

// said is "WEB-42 Order the tills, starts 2027-02-01, due 2027-02-05, for dana@example.com".
func (l *Line) said() string {
	var out strings.Builder
	_, _ = out.WriteString(l.Reference + " " + l.Title)
	for _, part := range [][2]string{{", starts ", l.Start}, {", due ", l.Due}, {", for ", l.Assignee}} {
		if part[1] != "" {
			_, _ = out.WriteString(part[0] + part[1])
		}
	}
	return out.String()
}

func saidDate(d *projectdate.Date) string {
	if d.Last == "" {
		return d.Name + ", " + d.First
	}
	return d.Name + ", " + d.First + " to " + d.Last
}
