// Package projecttest keeps projects, their pages and their items in memory, for
// the tests of what reads and writes them. projectstore's own tests hold
// PostgreSQL to the same answers.
package projecttest

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Repo is project.Repo in memory.
type Repo struct {
	Projects map[string]*project.Project
	members  []project.Member
	// LinkList is every link of every project.
	LinkList  []project.Link
	relations []project.Relation
}

// New is an empty Repo.
func New() *Repo {
	return &Repo{Projects: map[string]*project.Project{}}
}

// Service is projects with their pages in memory, whose readers open the items
// open lists for them.
func Service(open map[string][]string) (*project.Service, *Repo) {
	repo := New()
	return &project.Service{Repo: repo, Pages: &Pages{}, Items: Items{Open: open}}, repo
}

// Insert implements project.Repo.
func (m *Repo) Insert(_ context.Context, p *project.Project, first project.Member) error {
	cp := *p
	cp.CreatedAt, cp.UpdatedAt = time.Now(), time.Now()
	m.Projects[p.ID] = &cp
	m.members = append(m.members, first)
	return nil
}

// Get implements project.Repo.
func (m *Repo) Get(_ context.Context, id string) (*project.Project, error) {
	p, ok := m.Projects[id]
	if !ok {
		return nil, project.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

// Chain implements project.Repo.
func (m *Repo) Chain(_ context.Context, id string) ([]string, error) {
	out := []string{}
	for p := m.Projects[id]; p != nil; p = m.Projects[p.ParentID] {
		out = append(out, p.ID)
	}
	return out, nil
}

// Height implements project.Repo.
func (m *Repo) Height(_ context.Context, id string) (int, error) {
	best := 1
	for _, p := range m.Projects {
		if p.ParentID == id {
			h, _ := m.Height(context.Background(), p.ID)
			best = max(best, h+1)
		}
	}
	return best, nil
}

// Visible implements project.Repo.
func (m *Repo) Visible(_ context.Context, email string, personas []string) ([]project.Project, error) {
	seen := map[string]bool{}
	for _, mb := range m.members {
		if (strings.EqualFold(mb.Email, email) && mb.Email != "") || (mb.Persona != "" && slices.Contains(personas, mb.Persona)) {
			seen[mb.ProjectID] = true
		}
	}
	for m.spread(seen) {
	}
	out := []project.Project{}
	for _, p := range m.sorted() {
		if seen[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

// spread adds the projects right below the ones in seen, and reports whether
// there was one.
func (m *Repo) spread(seen map[string]bool) bool {
	n := len(seen)
	for _, p := range m.Projects {
		if seen[p.ParentID] {
			seen[p.ID] = true
		}
	}
	return len(seen) > n
}

func (m *Repo) sorted() []project.Project {
	out := make([]project.Project, 0, len(m.Projects))
	for _, p := range m.Projects {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b project.Project) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return out
}

// All implements project.Repo.
func (m *Repo) All(context.Context) ([]project.Project, error) { return m.sorted(), nil }

// Update implements project.Repo.
func (m *Repo) Update(_ context.Context, id string, in project.Patch, _ string) (*project.Project, error) {
	is := in.On(*m.Projects[id])
	m.Projects[id] = &is
	return &is, nil
}

// SetBrief implements project.Repo.
func (m *Repo) SetBrief(_ context.Context, id, pageID string) error {
	m.Projects[id].BriefPageID = pageID
	return nil
}

// SetPageArrangement implements project.Repo.
func (m *Repo) SetPageArrangement(_ context.Context, id string, order []string, pinned string) error {
	m.Projects[id].PageOrder, m.Projects[id].PinnedPage = order, pinned
	return nil
}

// Delete implements project.Repo.
func (m *Repo) Delete(_ context.Context, id, _ string) error {
	delete(m.Projects, id)
	m.members = slices.DeleteFunc(m.members, func(x project.Member) bool { return x.ProjectID == id })
	m.LinkList = slices.DeleteFunc(m.LinkList, func(x project.Link) bool { return x.ProjectID == id })
	return nil
}

// Children implements project.Repo.
func (m *Repo) Children(_ context.Context, ids []string) ([]project.Project, error) {
	out := []project.Project{}
	for _, p := range m.sorted() {
		if slices.Contains(ids, p.ParentID) {
			out = append(out, p)
		}
	}
	return out, nil
}

// HasChildren implements project.Repo.
func (m *Repo) HasChildren(_ context.Context, id string) (bool, error) {
	for _, p := range m.Projects {
		if p.ParentID == id {
			return true, nil
		}
	}
	return false, nil
}

// Members implements project.Repo.
func (m *Repo) Members(_ context.Context, ids []string) (map[string][]project.Member, error) {
	out := map[string][]project.Member{}
	for _, mb := range m.members {
		if slices.Contains(ids, mb.ProjectID) {
			out[mb.ProjectID] = append(out[mb.ProjectID], mb)
		}
	}
	return out, nil
}

// SetMembers implements project.Repo.
func (m *Repo) SetMembers(_ context.Context, ms []project.Member) ([]time.Time, error) {
	out := make([]time.Time, 0, len(ms))
	for _, x := range ms {
		out = append(out, m.setMember(x))
	}
	return out, nil
}

// addedOn is the day a member without one was added.
const addedOn = "2026-12-01"

func (m *Repo) setMember(mb project.Member) time.Time {
	for i, x := range m.members {
		if x.ProjectID == mb.ProjectID && strings.EqualFold(x.Email, mb.Email) && x.Persona == mb.Persona {
			m.members[i].Role = mb.Role
			return x.AddedAt
		}
	}
	if mb.AddedAt.IsZero() {
		mb.AddedAt, _ = time.Parse(time.DateOnly, addedOn)
	}
	m.members = append(m.members, mb)
	return mb.AddedAt
}

// RemoveMember implements project.Repo.
func (m *Repo) RemoveMember(_ context.Context, projectID, email, persona, _ string) (bool, error) {
	n := len(m.members)
	m.members = slices.DeleteFunc(m.members, func(x project.Member) bool {
		return x.ProjectID == projectID && strings.EqualFold(x.Email, email) && x.Persona == persona
	})
	return len(m.members) < n, nil
}

// Links implements project.Repo.
func (m *Repo) Links(_ context.Context, ids []string) ([]project.Link, error) {
	out := []project.Link{}
	for _, l := range m.LinkList {
		if slices.Contains(ids, l.ProjectID) {
			out = append(out, l)
		}
	}
	return out, nil
}

// ProjectsOf implements project.Repo.
func (m *Repo) ProjectsOf(_ context.Context, kind, item string) ([]string, error) {
	out := []string{}
	for _, l := range m.LinkList {
		if l.Kind == kind && l.ItemID == item {
			out = append(out, l.ProjectID)
		}
	}
	return out, nil
}

// AddLink implements project.Repo.
func (m *Repo) AddLink(_ context.Context, l project.Link) error {
	if !slices.ContainsFunc(m.LinkList, func(x project.Link) bool {
		return x.ProjectID == l.ProjectID && x.Kind == l.Kind && x.ItemID == l.ItemID
	}) {
		m.LinkList = append(m.LinkList, l)
	}
	return nil
}

// RemoveLink implements project.Repo.
func (m *Repo) RemoveLink(_ context.Context, l project.Link, _ string) (bool, error) {
	n := len(m.LinkList)
	m.LinkList = slices.DeleteFunc(m.LinkList, func(x project.Link) bool {
		return x.ProjectID == l.ProjectID && x.Kind == l.Kind && x.ItemID == l.ItemID
	})
	return len(m.LinkList) < n, nil
}

// Relations implements project.Repo.
func (m *Repo) Relations(_ context.Context, id string) ([]project.Relation, error) {
	out := []project.Relation{}
	for _, r := range m.relations {
		if r.A == id || r.B == id {
			out = append(out, r)
		}
	}
	return out, nil
}

// Relate implements project.Repo.
func (m *Repo) Relate(_ context.Context, r project.Relation) error {
	m.relations = append(m.relations, r)
	return nil
}

// Unrelate implements project.Repo.
func (m *Repo) Unrelate(_ context.Context, a, b, _ string) error {
	m.relations = slices.DeleteFunc(m.relations, func(r project.Relation) bool { return (r.A == a && r.B == b) || (r.A == b && r.B == a) })
	return nil
}

// Pages is project.Pages in memory.
type Pages struct {
	pages []project.Page
	owner map[string]string
}

// Create implements project.Pages.
func (p *Pages) Create(_ context.Context, projectID string, in project.PageInput, by string) (string, error) {
	id := project.NewID("kp_")
	if p.owner == nil {
		p.owner = map[string]string{}
	}
	p.owner[id] = projectID
	p.pages = append(p.pages, project.Page{ID: id, Title: in.Title, Body: in.Body, ParentPageID: in.ParentPageID, UpdatedBy: by, Version: 1})
	return id, nil
}

// List implements project.Pages.
func (p *Pages) List(_ context.Context, projectID string) ([]project.Page, error) {
	out := []project.Page{}
	for _, pg := range p.pages {
		if p.owner[pg.ID] == projectID {
			pg.Body = ""
			out = append(out, pg)
		}
	}
	return out, nil
}

// Read implements project.Pages.
func (p *Pages) Read(_ context.Context, _, id string) (*project.Page, error) {
	for _, pg := range p.pages {
		if pg.ID == id {
			return &pg, nil
		}
	}
	return nil, project.ErrNotFound
}

// Items opens the items its table lists for each reader.
type Items struct {
	// Open maps a reader's email to the "kind/id" items they may open.
	Open map[string][]string
}

// Resolve implements project.Items.
func (i Items) Resolve(_ context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if actor.Admin || slices.Contains(i.Open[actor.Email], kind+"/"+id) {
			out[id] = project.Item{Kind: kind, ID: id, Name: "name of " + id, Facts: map[string]any{"status": "ok"}}
		}
	}
	return out, nil
}

// ProjectsOfItems implements project.Repo.
func (m *Repo) ProjectsOfItems(ctx context.Context, kind string, items []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, item := range items {
		ids, _ := m.ProjectsOf(ctx, kind, item)
		if len(ids) > 0 {
			out[item] = ids
		}
	}
	return out, nil
}

// Update implements project.Pages.
func (p *Pages) Update(_ context.Context, _ string, edit project.PageWrite) error {
	for i, pg := range p.pages {
		if pg.ID == edit.PageID {
			if pg.Version != edit.Base {
				return project.ErrPageMoved
			}
			if edit.Title != nil {
				p.pages[i].Title = *edit.Title
			}
			if edit.Body != nil {
				p.pages[i].Body = *edit.Body
			}
			p.pages[i].UpdatedBy, p.pages[i].Version = edit.By, pg.Version+1
			return nil
		}
	}
	return project.ErrNotFound
}
