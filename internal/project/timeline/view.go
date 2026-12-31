package timeline

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/timeline/discussed"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

const (
	// maxPast is how many items a project linked once and links no more are
	// looked up, the latest unlinked first. An older unlink names its kind alone.
	maxPast = 500
	// kindsAtOnce is how many kinds are resolved at the same time.
	kindsAtOnce = 4
)

// item is one linked item the reader opens, with what its history is read by.
type item struct {
	Reach
	Kind    string `json:"kind"`
	Item    string `json:"item"`
	Project string `json:"project"`
	// UID is Key for the kinds whose tables hold it as a UUID, null for others.
	UID    *string `json:"uid"`
	linked time.Time
}

func newItem(kind, id string, r Reach) item {
	it := item{Reach: r, Kind: kind, Item: id}
	if kind == project.KindAutomation || kind == project.KindPrompt {
		it.UID = &r.Key
	}
	return it
}

// view is what one reader may see of a timeline: the projects it covers, the
// items of them they open and how much of each one's history.
type view struct {
	*project.Reading
	reader project.Actor
	// discusses is a reader of discussions, and sharedOnly one who reads those
	// that are shared with people outside the organization and no others.
	discusses, sharedOnly bool
	items                 []item
	// held is each of items by its kind and id.
	held map[string]*item
	// names is every item an entry may name, by its kind and id.
	names map[string]project.Item
	// projects is each covered project's name.
	projects map[string]string
	zone     *time.Location
}

func ref(kind, id string) string { return kind + "/" + id }

// view resolves what actor may see for q. A query that leaves out the project's
// own changes resolves only the kinds it asks for.
func (s *Service) view(ctx context.Context, actor project.Actor, q *Query) (*view, error) {
	ctx = project.WithReadMemo(ctx)
	reading, err := s.Projects.Reading(ctx, actor, q.Project, q.IncludeSubProjects)
	if err != nil {
		return nil, err
	}
	v := &view{Reading: reading, reader: actor, items: []item{}, held: map[string]*item{}, names: map[string]project.Item{}, projects: map[string]string{}, zone: q.Zone}
	if s.Discussions != nil {
		v.discusses, v.sharedOnly = s.Discussions(actor)
	}
	for _, p := range reading.Projects {
		v.projects[p.ID] = p.Name
	}
	links, err := s.Projects.Repo.Links(ctx, v.ids())
	if err != nil {
		return nil, err
	}
	if err := s.resolve(project.WithLinked(ctx), actor, v, byKind(links, q), true); err != nil {
		return nil, err
	}
	v.place(links)
	if !q.wants(KindProject, projectevent.Linked, projectevent.Unlinked) {
		return v, nil
	}
	past, err := s.past(ctx, v.ids())
	if err != nil {
		return nil, err
	}
	// An item no longer linked is opened as itself: what a link alone showed the
	// team went with the link.
	return v, s.resolve(ctx, actor, v, byKind(past, nil), false)
}

// ids is the covered projects.
func (v *view) ids() []string {
	out := make([]string, 0, len(v.Projects))
	for _, p := range v.Projects {
		out = append(out, p.ID)
	}
	return out
}

// managed is the covered projects the reader manages.
func (v *view) managed() []string {
	return slices.DeleteFunc(v.ids(), func(id string) bool { return !v.Manages[id] })
}

// byKind is the ids of links by kind: with q, only the kinds its entries may
// name, which is every kind when it asks for the project's own changes.
func byKind(links []project.Link, q *Query) map[string][]string {
	out := map[string][]string{}
	all := q == nil || q.wants(KindProject, projectevent.Linked, projectevent.Unlinked)
	for _, l := range links {
		if (all || q.wants(l.Kind, Actions...)) && !slices.Contains(out[l.Kind], l.ItemID) {
			out[l.Kind] = append(out[l.Kind], l.ItemID)
		}
	}
	return out
}

// resolve adds the items of kinds the reader opens to v's names and, with
// histories, how much of each one's history they are shown.
func (s *Service) resolve(ctx context.Context, actor project.Actor, v *view, kinds map[string][]string, histories bool) error {
	if s.Projects.Items == nil {
		return nil
	}
	order := slices.Sorted(maps.Keys(kinds))
	got := make([]answer, len(order))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(kindsAtOnce)
	for n, kind := range order {
		g.Go(func() (err error) {
			got[n], err = s.opened(gctx, actor, kind, kinds[kind], histories)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("read linked work: %w", err)
	}
	for n, kind := range order {
		for id, it := range got[n].opens {
			v.names[ref(kind, id)] = it
		}
		for id, r := range got[n].reach {
			v.items = append(v.items, newItem(kind, id, r))
		}
	}
	slices.SortFunc(v.items, func(a, b item) int { return strings.Compare(ref(a.Kind, a.Item), ref(b.Kind, b.Item)) })
	return nil
}

// answer is the items of one kind a reader opens, and how much of each one's
// history they are shown.
type answer struct {
	opens map[string]project.Item
	reach map[string]Reach
}

func (s *Service) opened(ctx context.Context, actor project.Actor, kind string, ids []string, histories bool) (out answer, err error) {
	out.opens, err = s.Projects.Items.Resolve(ctx, actor, kind, ids)
	if err == nil && histories && len(out.opens) > 0 && slices.Contains(Kinds, kind) {
		out.reach, err = s.Histories.Histories(ctx, actor, kind, slices.Sorted(maps.Keys(out.opens)))
	}
	return out, err
}

// place gives each item the project it is linked to; one linked to several is
// the nearest's, and its history is read once.
func (v *view) place(links []project.Link) {
	near := map[string]int{}
	for n, p := range v.Projects {
		near[p.ID] = n
	}
	slices.SortStableFunc(links, func(a, b project.Link) int { return near[a.ProjectID] - near[b.ProjectID] })
	for n := range v.items {
		it := &v.items[n]
		v.held[ref(it.Kind, it.Item)] = it
		for _, l := range links {
			if l.Kind == it.Kind && l.ItemID == it.Item {
				it.Project, it.linked = l.ProjectID, l.LinkedAt
				break
			}
		}
	}
}

// past is the items the projects linked once, latest unlinked first.
func (s *Service) past(ctx context.Context, projects []string) ([]project.Link, error) {
	out := []project.Link{}
	err := s.each(ctx, "unlinked work", `
		SELECT e.subject_kind, e.subject_id FROM project_events e
		 WHERE e.project_id = ANY($1) AND e.action = $2
		   AND NOT EXISTS (SELECT 1 FROM project_links l WHERE l.project_id = ANY($1) AND l.kind = e.subject_kind AND l.item_id = e.subject_id)
		 GROUP BY 1, 2 ORDER BY max(e.created_at) DESC LIMIT $3`, []any{pq.Array(projects), projectevent.Unlinked, maxPast}, func(scan discussed.Scan) error {
		var l project.Link
		if err := scan(&l.Kind, &l.ItemID); err != nil {
			return err
		}
		out = append(out, l)
		return nil
	})
	return out, err
}
