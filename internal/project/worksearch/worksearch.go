// Package worksearch is a project's epics and work items as search answers
// them (#3261), and where each opens in the portal.
package worksearch

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// Source is the search source of epics and work items. It answers a search that
// names it and a person's own in the portal: an assistant's plain search leaves
// work out.
const Source = knowledge.SourceWork

// Searcher is work as a search source.
type Searcher struct {
	Service *workitem.Service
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
// caller opens now. Archived work items are left out unless the query asks for
// them, and each one answered is marked.
func (s *Searcher) Search(ctx context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
	if !q.Person && !named(q.Sources) || strings.TrimSpace(q.Intent) == "" || s.Service == nil || s.Actor == nil {
		return []knowledge.Hit{}, nil
	}
	limit := q.Limit
	if limit <= 0 || limit > maxHits {
		limit = maxHits
	}
	epics, items, err := s.Service.Find(ctx, s.Actor(q.Caller), workitem.Search{Query: q.Intent, Archived: q.Archived, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := []knowledge.Hit{}
	for _, e := range epics {
		out = append(out, s.hit(workHit{id: e.ID, project: e.Project, ref: e.Reference, title: e.Title, text: epicText(&e), status: e.Status}, len(out)))
	}
	for _, it := range items {
		out = append(out, s.hit(workHit{
			id: it.ID, project: it.Project, ref: it.Reference, title: it.Title, text: itemText(&it), status: it.State, archived: it.ArchivedAt != nil,
		}, len(out)))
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
func itemText(it *workitem.Item) string {
	text := it.Reference + " " + it.Title + " (" + it.State
	if it.ArchivedAt != nil {
		text += ", archived"
	}
	if it.Assignee != "" {
		text += ", " + it.Assignee
	}
	return text + ") in " + it.EpicTitle + ", " + it.ProjectName
}

// epicText is an epic as a hit reads.
func epicText(e *workitem.Epic) string {
	text := "Epic " + e.Reference + " " + e.Title + " (" + e.Status
	if e.Owner != "" {
		text += ", " + e.Owner
	}
	return text + ") in " + e.ProjectName
}

// workHit is an epic or a work item as search answers it.
type workHit struct {
	id, project, ref, title, text, status string
	archived                              bool
}

// hit is w as a search hit at rank, 0 the first.
func (s *Searcher) hit(w workHit, rank int) knowledge.Hit {
	h := knowledge.Hit{Text: w.text, Source: Source, Ref: w.id, Score: 1 / float64(rank+1), Status: w.status, Archived: w.archived, Match: knowledge.MatchText, Names: []string{w.title, w.ref}}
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
	case *workitem.Item:
		linkItem(base, x)
	case *workitem.Epic:
		linkEpic(base, x)
	case []workitem.Item:
		itemURLs(base, x)
	case []workitem.Epic:
		epicURLs(base, x)
	case *workitem.Board:
		if x != nil {
			itemURLs(base, x.Items)
			epicURLs(base, x.Epics)
		}
	case *workitem.Standing:
		if x != nil {
			epicURLs(base, x.Epics)
			itemURLs(base, x.Late, x.Blocked, x.ClosedLately, x.OffTeam)
		}
	case *workitem.MyWork:
		linkMine(base, x)
	}
	return v
}

func linkMine(base string, m *workitem.MyWork) {
	if m != nil {
		for i := range m.Groups {
			itemURLs(base, m.Groups[i].Items)
		}
	}
}

func linkItem(base string, it *workitem.Item) {
	if it != nil {
		it.PortalURL = base + WorkPath(it.Project, it.Reference)
	}
}

func linkEpic(base string, e *workitem.Epic) {
	if e != nil {
		e.PortalURL = base + WorkPath(e.Project, e.Reference)
	}
}

func itemURLs(base string, lists ...[]workitem.Item) {
	for _, list := range lists {
		for i := range list {
			linkItem(base, &list[i])
		}
	}
}

func epicURLs(base string, list []workitem.Epic) {
	for i := range list {
		linkEpic(base, &list[i])
	}
}
