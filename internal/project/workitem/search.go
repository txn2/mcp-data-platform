package workitem

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// Source is the search source of epics and work items. It answers only a
// search that names it: a plain search leaves work out.
const Source = knowledge.SourceWork

// Searcher is work as a search source.
type Searcher struct {
	Service *Service
	// Actor is the person a search is made for.
	Actor func(knowledge.Caller) project.Actor
	// PortalBase is the portal's address, "" for none.
	PortalBase string
}

var _ knowledge.Provider = (*Searcher)(nil)

// Name is the source's name.
func (*Searcher) Name() string { return Source }

// Scope is per person: what it answers depends on the projects they open.
func (*Searcher) Scope() knowledge.Scope { return knowledge.ScopePerUser }

// Search is the epics and work items whose title, text or discussion holds
// the query, or that it names by reference (WEB-42), of the projects the
// caller opens now. The statements join those projects, and each hit is
// checked again against them before it is returned.
func (s *Searcher) Search(ctx context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
	if !named(q.Sources) || strings.TrimSpace(q.Intent) == "" || s.Service == nil || s.Actor == nil {
		return []knowledge.Hit{}, nil
	}
	r, err := s.Service.readable(ctx, s.Actor(q.Caller))
	if err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 || limit > maxHits {
		limit = maxHits
	}
	return s.found(ctx, r, q.Intent, limit)
}

// found is the epics and work items r opens that the query finds, at most
// limit of them, epics first.
func (s *Searcher) found(ctx context.Context, r *reader, query string, limit int) ([]knowledge.Hit, error) {
	epics, err := s.Service.epicList(ctx, r, EpicFilter{Query: query, Limit: limit})
	if err != nil {
		return nil, err
	}
	items, err := s.Service.items(ctx, r, ItemFilter{Query: query, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := []knowledge.Hit{}
	for _, e := range epics {
		if r.opens(e.Project) {
			out = append(out, s.hit(workHit{id: e.ID, project: e.Project, ref: e.Reference, text: epicText(&e), status: e.Status}, len(out)))
		}
	}
	for _, it := range items {
		if r.opens(it.Project) {
			out = append(out, s.hit(workHit{id: it.ID, project: it.Project, ref: it.Reference, text: itemText(&it), status: it.State}, len(out)))
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// maxHits is the most hits one search answers.
const maxHits = 50

// named reports whether the search names the work source.
func named(sources []string) bool {
	return slices.ContainsFunc(sources, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), Source) })
}

// itemText is a work item as a hit reads: its reference, title, state,
// assignee, epic and project.
func itemText(it *Item) string {
	text := it.Reference + " " + it.Title + " (" + it.State
	if it.Assignee != "" {
		text += ", " + it.Assignee
	}
	return text + ") in " + it.EpicTitle + ", " + it.ProjectName
}

// epicText is an epic as a hit reads.
func epicText(e *Epic) string {
	text := "Epic " + e.Reference + " " + e.Title + " (" + e.Status
	if e.Owner != "" {
		text += ", " + e.Owner
	}
	return text + ") in " + e.ProjectName
}

// workHit is an epic or a work item as search answers it.
type workHit struct{ id, project, ref, text, status string }

// hit is w as a search hit at rank, 0 the first.
func (s *Searcher) hit(w workHit, rank int) knowledge.Hit {
	h := knowledge.Hit{Text: w.text, Source: Source, Ref: w.id, Score: 1 / float64(rank+1), Status: w.status}
	if s.PortalBase != "" {
		h.PortalURL = strings.TrimRight(s.PortalBase, "/") + WorkPath(w.project, w.ref)
	}
	return h
}

// WorkPath is where an epic or a work item opens in the portal.
func WorkPath(projectID, ref string) string {
	return "/portal/projects/" + url.PathEscape(projectID) + "/work/" + url.PathEscape(ref)
}

// WithPortalURLs sets portal_url on every epic and work item v holds, as base
// serves them; with no base it sets none. A nil v is answered as it is.
func WithPortalURLs(base string, v any) any {
	base = strings.TrimRight(base, "/")
	if base == "" {
		return v
	}
	switch x := v.(type) {
	case *Item:
		x.link(base)
	case *Epic:
		x.link(base)
	case []Item:
		itemURLs(base, x)
	case []Epic:
		epicURLs(base, x)
	case *Board:
		x.link(base)
	case *Standing:
		x.link(base)
	case *MyWork:
		x.link(base)
	}
	return v
}

func (it *Item) link(base string) {
	if it != nil {
		it.PortalURL = base + WorkPath(it.Project, it.Reference)
	}
}

func (e *Epic) link(base string) {
	if e != nil {
		e.PortalURL = base + WorkPath(e.Project, e.Reference)
	}
}

func (b *Board) link(base string) {
	if b != nil {
		itemURLs(base, b.Items)
		epicURLs(base, b.Epics)
	}
}

func (st *Standing) link(base string) {
	if st != nil {
		epicURLs(base, st.Epics)
		itemURLs(base, st.Late, st.Blocked, st.ClosedLately, st.OffTeam)
	}
}

func (m *MyWork) link(base string) {
	if m != nil {
		for i := range m.Groups {
			itemURLs(base, m.Groups[i].Items)
		}
	}
}

func itemURLs(base string, lists ...[]Item) {
	for _, list := range lists {
		for i := range list {
			list[i].link(base)
		}
	}
}

func epicURLs(base string, list []Epic) {
	for i := range list {
		list[i].link(base)
	}
}
