package projecttool

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// memRepo is Repo in memory.
type memRepo struct {
	projects  map[string]*project.Project
	members   []project.Member
	fields    []project.Field
	values    map[string]map[string]string
	links     []project.Link
	relations []project.Relation
}

func newMem() *memRepo {
	return &memRepo{projects: map[string]*project.Project{}, values: map[string]map[string]string{}}
}

func (m *memRepo) Insert(_ context.Context, p *project.Project, first project.Member) error {
	cp := *p
	cp.CreatedAt, cp.UpdatedAt = time.Now(), time.Now()
	m.projects[p.ID] = &cp
	m.members = append(m.members, first)
	return nil
}

func (m *memRepo) Get(_ context.Context, id string) (*project.Project, error) {
	p, ok := m.projects[id]
	if !ok {
		return nil, project.ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (m *memRepo) Chain(_ context.Context, id string) ([]string, error) {
	out := []string{}
	for p := m.projects[id]; p != nil; p = m.projects[p.ParentID] {
		out = append(out, p.ID)
	}
	return out, nil
}

func (m *memRepo) Height(_ context.Context, id string) (int, error) {
	best := 1
	for _, p := range m.projects {
		if p.ParentID == id {
			h, _ := m.Height(context.Background(), p.ID)
			best = max(best, h+1)
		}
	}
	return best, nil
}

func (m *memRepo) Visible(_ context.Context, email string, personas []string) ([]project.Project, error) {
	seen := map[string]bool{}
	for _, mb := range m.members {
		if (strings.EqualFold(mb.Email, email) && mb.Email != "") || (mb.Persona != "" && slices.Contains(personas, mb.Persona)) {
			seen[mb.ProjectID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, p := range m.projects {
			if !seen[p.ID] && seen[p.ParentID] {
				seen[p.ID], changed = true, true
			}
		}
	}
	out := []project.Project{}
	for _, p := range m.sorted() {
		if seen[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memRepo) sorted() []project.Project {
	out := make([]project.Project, 0, len(m.projects))
	for _, p := range m.projects {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b project.Project) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return out
}

func (m *memRepo) All(context.Context) ([]project.Project, error) { return m.sorted(), nil }

func (m *memRepo) Update(_ context.Context, p *project.Project) error {
	cp := *p
	m.projects[p.ID] = &cp
	return nil
}

func (m *memRepo) SetBrief(_ context.Context, id, pageID string) error {
	m.projects[id].BriefPageID = pageID
	return nil
}

func (m *memRepo) SetPageArrangement(_ context.Context, id string, order []string, pinned string) error {
	m.projects[id].PageOrder, m.projects[id].PinnedPage = order, pinned
	return nil
}

func (m *memRepo) Delete(_ context.Context, id string) error {
	delete(m.projects, id)
	m.members = slices.DeleteFunc(m.members, func(x project.Member) bool { return x.ProjectID == id })
	m.links = slices.DeleteFunc(m.links, func(x project.Link) bool { return x.ProjectID == id })
	delete(m.values, id)
	return nil
}

func (m *memRepo) Children(_ context.Context, ids []string) ([]project.Project, error) {
	out := []project.Project{}
	for _, p := range m.sorted() {
		if slices.Contains(ids, p.ParentID) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memRepo) HasChildren(_ context.Context, id string) (bool, error) {
	for _, p := range m.projects {
		if p.ParentID == id {
			return true, nil
		}
	}
	return false, nil
}

func (m *memRepo) Members(_ context.Context, ids []string) (map[string][]project.Member, error) {
	out := map[string][]project.Member{}
	for _, mb := range m.members {
		if slices.Contains(ids, mb.ProjectID) {
			out[mb.ProjectID] = append(out[mb.ProjectID], mb)
		}
	}
	return out, nil
}

func (m *memRepo) SetMember(_ context.Context, mb project.Member) (time.Time, error) {
	for i, x := range m.members {
		if x.ProjectID == mb.ProjectID && strings.EqualFold(x.Email, mb.Email) && x.Persona == mb.Persona {
			m.members[i].Role = mb.Role
			return x.AddedAt, nil
		}
	}
	if mb.AddedAt.IsZero() {
		mb.AddedAt = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	}
	m.members = append(m.members, mb)
	return mb.AddedAt, nil
}

func (m *memRepo) RemoveMember(_ context.Context, projectID, email, persona string) (bool, error) {
	n := len(m.members)
	m.members = slices.DeleteFunc(m.members, func(x project.Member) bool {
		return x.ProjectID == projectID && strings.EqualFold(x.Email, email) && x.Persona == persona
	})
	return len(m.members) < n, nil
}

func (m *memRepo) Fields(context.Context) ([]project.Field, error) {
	return append([]project.Field{}, m.fields...), nil
}

func (m *memRepo) SaveField(_ context.Context, f *project.Field, _ string) error {
	for i, x := range m.fields {
		if x.ID == f.ID {
			m.fields[i] = *f
			return nil
		}
	}
	m.fields = append(m.fields, *f)
	return nil
}

func (m *memRepo) DeleteField(_ context.Context, id string) error {
	m.fields = slices.DeleteFunc(m.fields, func(f project.Field) bool { return f.ID == id })
	for _, v := range m.values {
		delete(v, id)
	}
	return nil
}

func (m *memRepo) FieldUses(_ context.Context, fieldID, value string) (int, error) {
	n := 0
	for _, v := range m.values {
		if got, ok := v[fieldID]; ok && (value == "" || got == value) {
			n++
		}
	}
	return n, nil
}

func (m *memRepo) FieldUseCounts(context.Context) (map[string]int, error) {
	out := map[string]int{}
	for _, v := range m.values {
		for id := range v {
			out[id]++
		}
	}
	return out, nil
}

func (m *memRepo) Values(_ context.Context, id string) (map[string]string, error) {
	out := map[string]string{}
	maps.Copy(out, m.values[id])
	return out, nil
}

func (m *memRepo) SetValues(_ context.Context, id string, values map[string]string, _ string) error {
	if m.values[id] == nil {
		m.values[id] = map[string]string{}
	}
	for k, v := range values {
		if v == "" {
			delete(m.values[id], k)
		} else {
			m.values[id][k] = v
		}
	}
	return nil
}

func (m *memRepo) Links(_ context.Context, ids []string) ([]project.Link, error) {
	out := []project.Link{}
	for _, l := range m.links {
		if slices.Contains(ids, l.ProjectID) {
			out = append(out, l)
		}
	}
	return out, nil
}

func (m *memRepo) ProjectsOf(_ context.Context, kind, item string) ([]string, error) {
	out := []string{}
	for _, l := range m.links {
		if l.Kind == kind && l.ItemID == item {
			out = append(out, l.ProjectID)
		}
	}
	return out, nil
}

func (m *memRepo) AddLink(_ context.Context, l project.Link) error {
	if !slices.ContainsFunc(m.links, func(x project.Link) bool {
		return x.ProjectID == l.ProjectID && x.Kind == l.Kind && x.ItemID == l.ItemID
	}) {
		m.links = append(m.links, l)
	}
	return nil
}

func (m *memRepo) RemoveLink(_ context.Context, id, kind, item string) (bool, error) {
	n := len(m.links)
	m.links = slices.DeleteFunc(m.links, func(x project.Link) bool { return x.ProjectID == id && x.Kind == kind && x.ItemID == item })
	return len(m.links) < n, nil
}

func (m *memRepo) Relations(_ context.Context, id string) ([]project.Relation, error) {
	out := []project.Relation{}
	for _, r := range m.relations {
		if r.A == id || r.B == id {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRepo) Relate(_ context.Context, r project.Relation) error {
	m.relations = append(m.relations, r)
	return nil
}

func (m *memRepo) Unrelate(_ context.Context, a, b string) error {
	m.relations = slices.DeleteFunc(m.relations, func(r project.Relation) bool { return (r.A == a && r.B == b) || (r.A == b && r.B == a) })
	return nil
}

// memPages is Pages in memory.
type memPages struct {
	pages []project.Page
	owner map[string]string
}

func (p *memPages) Create(_ context.Context, projectID string, in project.PageInput, by string) (string, error) {
	id := project.NewID("kp_")
	if p.owner == nil {
		p.owner = map[string]string{}
	}
	p.owner[id] = projectID
	p.pages = append(p.pages, project.Page{ID: id, Title: in.Title, Body: in.Body, ParentPageID: in.ParentPageID, UpdatedBy: by, Version: 1})
	return id, nil
}

func (p *memPages) List(_ context.Context, projectID string) ([]project.Page, error) {
	out := []project.Page{}
	for _, pg := range p.pages {
		if p.owner[pg.ID] == projectID {
			pg.Body = ""
			out = append(out, pg)
		}
	}
	return out, nil
}

func (p *memPages) Read(_ context.Context, _, id string) (*project.Page, error) {
	for _, pg := range p.pages {
		if pg.ID == id {
			return &pg, nil
		}
	}
	return nil, project.ErrNotFound
}

// memItems opens the items its table lists for each reader.
type memItems struct {
	// open maps a reader's email to the "kind/id" items they may open.
	open map[string][]string
}

func (i memItems) Resolve(_ context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for _, id := range ids {
		if actor.Admin || slices.Contains(i.open[actor.Email], kind+"/"+id) {
			out[id] = project.Item{Kind: kind, ID: id, Name: "name of " + id, Facts: map[string]any{"status": "ok"}}
		}
	}
	return out, nil
}

func (m *memRepo) ProjectsOfItems(ctx context.Context, kind string, items []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, item := range items {
		ids, _ := m.ProjectsOf(ctx, kind, item)
		if len(ids) > 0 {
			out[item] = ids
		}
	}
	return out, nil
}

func (p *memPages) Update(_ context.Context, _ string, edit project.PageWrite) error {
	for i, pg := range p.pages {
		if pg.ID == edit.PageID {
			if pg.Version != edit.Base {
				return project.ErrPageMoved
			}
			p.pages[i].Body, p.pages[i].UpdatedBy, p.pages[i].Version = edit.Body, edit.By, pg.Version+1
			return nil
		}
	}
	return project.ErrNotFound
}
