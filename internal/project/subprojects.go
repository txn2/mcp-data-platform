package project

import (
	"context"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// Crumb is one ancestor in a project's breadcrumb (#2987). One the reader
// cannot open carries neither id nor name: the page reads "A project you are
// not on".
type Crumb struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Open bool   `json:"open"`
}

// SubProject is a sub-project as a parent's Overview and manage_project get
// list it (#2987): what it is, where it stands, its Leads, the attributes
// marked to show in lists, and how much it holds that the reader can open.
type SubProject struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Status      string           `json:"status"`
	Leads       []string         `json:"leads"`
	Attributes  []attribute.View `json:"attributes"`
	ItemCount   int              `json:"item_count"`
	TeamSize    int              `json:"team_size"`
	SubProjects int              `json:"sub_projects"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

// ancestors is the breadcrumb from the root down to id's parent.
func (s *Service) ancestors(ctx context.Context, actor Actor, a *access) []Crumb {
	out := []Crumb{}
	for i := len(a.chain) - 1; i >= 1; i-- {
		id := a.chain[i]
		if other, err := s.seen(ctx, actor, id); err == nil {
			out = append(out, Crumb{ID: id, Name: other.project.Name, Open: true})
			continue
		}
		out = append(out, Crumb{})
	}
	return out
}

// subProjects is each of children that the reader can open, archived ones
// included: the page hides those behind Show archived. Each counts its own
// children: a reader who opens a project sees every project below it.
func (s *Service) subProjects(ctx context.Context, actor Actor, children []Project) ([]SubProject, error) {
	out := []SubProject{}
	if len(children) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(children))
	for _, p := range children {
		ids = append(ids, p.ID)
	}
	below, err := s.Repo.Children(ctx, ids)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, p := range below {
		count[p.ParentID]++
	}
	shown, err := s.shownInLists(ctx, actor, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range children {
		sp, err := s.subProject(ctx, actor, p.ID)
		if err != nil {
			continue // one the reader cannot open is not shown or counted
		}
		sp.SubProjects = count[p.ID]
		sp.Attributes = append(sp.Attributes, shown[p.ID]...)
		out = append(out, *sp)
	}
	return out, nil
}

func (s *Service) subProject(ctx context.Context, actor Actor, id string) (*SubProject, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	own := a.members[id]
	sp := &SubProject{
		ID: id, Name: a.project.Name, Description: a.project.Description, Status: a.project.Status,
		Leads: []string{}, Attributes: []attribute.View{}, TeamSize: len(own), UpdatedAt: a.project.UpdatedAt,
	}
	for _, m := range own {
		if m.Role == RoleLead && m.Email != "" {
			sp.Leads = append(sp.Leads, m.Email)
		}
	}
	items, err := s.ItemsOf(ctx, actor, id, "", "")
	if err != nil {
		return nil, err
	}
	for _, list := range items {
		sp.ItemCount += len(list)
	}
	return sp, nil
}

// LinkedItem is a linked item labeled with the project it is linked to,
// for a list that includes sub-projects.
type LinkedItem struct {
	Item
	Project     string `json:"project"`
	ProjectName string `json:"project_name"`
}

// ItemsWithin is the items linked to id and to every sub-project below it
// that the reader can open (#2987), each labeled with its project; an item
// linked to several is listed once, under the nearest.
func (s *Service) ItemsWithin(ctx context.Context, actor Actor, id, kind, search string) (map[string][]LinkedItem, error) {
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	order, err := s.Within(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	out := map[string][]LinkedItem{}
	seen := map[string]bool{}
	for _, p := range order {
		items, err := s.ItemsOf(ctx, actor, p.ID, kind, search)
		if err != nil {
			continue // a project the reader cannot open adds nothing
		}
		for _, k := range Kinds {
			for _, it := range items[k] {
				key := k + "\x00" + it.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				out[k] = append(out[k], LinkedItem{Item: it, Project: p.ID, ProjectName: p.Name})
			}
		}
	}
	return out, nil
}

// Within is project id and, with sub, every project below it that the reader
// opens, nearest first. A project the reader cannot open is ErrNotFound.
func (s *Service) Within(ctx context.Context, actor Actor, id string, sub bool) ([]Ref, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !sub {
		return refsOf([]Project{*a.project}), nil
	}
	all, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
	if err != nil {
		return nil, err
	}
	out := nearestFirst(id, all)
	out[0] = refsOf([]Project{*a.project})[0]
	return out, nil
}

// Reading is what a reader of one project may see around it: the project and,
// where asked for, every project below it, which of them the reader manages,
// and the name of every project the reader opens.
type Reading struct {
	Projects []Ref
	Manages  map[string]bool
	Opens    map[string]string
	// Created is when the project asked about was made, by CreatedBy.
	Created   time.Time
	CreatedBy string
}

// Reading reads id for actor, ErrNotFound when they do not open it (#3159).
func (s *Service) Reading(ctx context.Context, actor Actor, id string, sub bool) (*Reading, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	all, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
	if err != nil {
		return nil, err
	}
	out := &Reading{Projects: refsOf([]Project{*a.project}), Manages: map[string]bool{}, Opens: map[string]string{}, Created: a.project.CreatedAt, CreatedBy: a.project.CreatedBy}
	if sub {
		out.Projects = append(out.Projects, nearestFirst(id, all)[1:]...)
	}
	for _, p := range all {
		out.Opens[p.ID] = p.Name
		out.Manages[p.ID] = actor.Admin || p.Role == RoleLead
	}
	return out, nil
}

// Trees is each active project the reader is on, followed when sub by every
// project below it, nearest first: what a count for each project adds up.
func (s *Service) Trees(ctx context.Context, actor Actor, sub bool) ([][]Ref, error) {
	all, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
	if err != nil {
		return nil, err
	}
	out := [][]Ref{}
	for _, p := range all {
		if p.Status != StatusActive {
			continue
		}
		tree := nearestFirst(p.ID, all)
		if !sub {
			tree = tree[:1]
		}
		out = append(out, tree)
	}
	return out, nil
}

// nearestFirst is id and every project below it among all, the nearest first, each
// named.
func nearestFirst(id string, all []Summary) []Ref {
	byID := make(map[string]Project, len(all))
	for _, p := range all {
		byID[p.ID] = p.Project
	}
	order := descendants(id, all)
	out := make([]Project, 0, len(order))
	for _, pid := range order {
		out = append(out, byID[pid])
	}
	return refsOf(out)
}

// descendants is id and every project below it among all, nearest first.
func descendants(id string, all []Summary) []string {
	out := []string{id}
	for i := 0; i < len(out) && len(out) <= len(all)+1; i++ {
		for _, p := range all {
			if p.ParentID == out[i] && !slices.Contains(out, p.ID) {
				out = append(out, p.ID)
			}
		}
	}
	return out
}

// LinkedIDs is the ids of the items of kind linked to project id, and with sub
// to every sub-project below it the reader can open (#2990): what a kind's
// list tool narrows its list to. A project the reader cannot open is refused
// as not found, so a list says no more about it than Get does. The ids are
// links only; the list that reads them applies its own read rule.
func (s *Service) LinkedIDs(ctx context.Context, actor Actor, id, kind string, sub bool) ([]string, error) {
	if !slices.Contains(Kinds, kind) {
		return nil, refused("unknown project item kind " + kind)
	}
	if _, err := s.seen(ctx, actor, id); err != nil {
		return nil, err
	}
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	projects := []string{id}
	if sub {
		all, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
		if err != nil {
			return nil, err
		}
		projects = slices.DeleteFunc(descendants(id, all), func(pid string) bool {
			_, err := s.seen(ctx, actor, pid)
			return pid != id && err != nil
		})
	}
	links, err := s.Repo.Links(ctx, projects)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, l := range links {
		if l.Kind == kind && !slices.Contains(ids, l.ItemID) {
			ids = append(ids, l.ItemID)
		}
	}
	return ids, nil
}

// KindCounts is how many items of kind each active project the reader is on
// holds that the reader can open, its sub-projects' included with sub (#2990):
// the counts the Project filter shows.
func (s *Service) KindCounts(ctx context.Context, actor Actor, kind string, sub bool) (map[string]int, error) {
	if !slices.Contains(Kinds, kind) {
		return nil, refused("unknown project item kind " + kind)
	}
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	all, err := s.List(ctx, actor, ListFilter{Status: StatusActive})
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(all))
	for _, p := range all {
		ids, err := s.LinkedIDs(ctx, actor, p.ID, kind, sub)
		if err != nil || s.Items == nil {
			continue // a project the reader cannot open counts nothing
		}
		items, err := s.resolveKind(ctx, actor, kind, ids, "")
		if err != nil {
			return nil, err
		}
		out[p.ID] = len(items)
	}
	return out, nil
}
