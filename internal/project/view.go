package project

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// Ref names another project as the reader may see it.
type Ref struct {
	ID string `json:"id,omitempty"`
	// Name is "" for a parent the reader does not see: the page says "a
	// parent project".
	Name   string `json:"name"`
	Status string `json:"status,omitempty"`
	Label  string `json:"label,omitempty"`
	// LabelOther is what the other project reads of a relation, where that is
	// not the same words.
	LabelOther string `json:"label_other,omitempty"`
}

// InheritedMember is a member of an ancestor's team.
type InheritedMember struct {
	Member
	From string `json:"from"`
	// FromName is that project's name, empty when the reader cannot open it.
	FromName string `json:"from_name,omitempty"`
}

// Team is the project's own team and the members it inherits.
type Team struct {
	Own       []Member          `json:"own"`
	Inherited []InheritedMember `json:"inherited"`
}

// View is a project as its reader sees it.
type View struct {
	Project
	Role   string `json:"role" example:"lead"`
	Admin  bool   `json:"admin,omitempty"`
	Parent *Ref   `json:"parent,omitempty"`
	// Attributes is the attribute groups the project carries, with the values
	// the reader may see (#3156).
	Attributes *attribute.Card `json:"attributes"`
	Team       Team            `json:"team"`
	Children   []Ref           `json:"children"`
	// SubProjects are the children the reader can open, with what a
	// parent's Overview shows of each (#2987); Ancestors is the breadcrumb.
	SubProjects []SubProject      `json:"sub_projects"`
	Ancestors   []Crumb           `json:"ancestors"`
	Related     []Ref             `json:"related"`
	Brief       *Page             `json:"brief,omitempty"`
	Items       map[string][]Item `json:"items"`
	// ItemsHidden counts, by kind, the links the reader cannot open: counted,
	// never named (#2996).
	ItemsHidden map[string]int `json:"items_hidden"`
	// Uses is what the project's work uses that it does not link (#2996):
	// manage_project get carries it; the page reads it from its own route
	// (#3000).
	Uses *Uses `json:"uses,omitempty"`
}

// Get is a project as actor sees it, without what its work uses: the
// page shows it from UsesOf, in its own request, so the header and tabs do
// not wait for it (#3000). ErrNotFound when actor does not see it.
func (s *Service) Get(ctx context.Context, actor Actor, id string) (*View, error) {
	v, _, err := s.view(WithReadMemo(ctx), actor, id)
	return v, err
}

// GetWithUses is Get with what the project's work uses, each work item's
// uses included: manage_project get, which answers in one call.
func (s *Service) GetWithUses(ctx context.Context, actor Actor, id string) (*View, error) {
	ctx = WithReadMemo(ctx)
	v, links, err := s.view(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if v.Uses, err = s.workUses(ctx, actor, v.Items, links); err != nil {
		return nil, err
	}
	return v, nil
}

// UsesOf is what the project's linked work uses that the project does not
// link, for actor (#2996, #3000).
func (s *Service) UsesOf(ctx context.Context, actor Actor, id string) (*Uses, error) {
	ctx = WithReadMemo(ctx)
	if _, err := s.seen(ctx, actor, id); err != nil {
		return nil, err
	}
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	work, err := s.resolveKinds(ctx, actor, links, workKinds, "")
	if err != nil {
		return nil, err
	}
	return s.workUses(ctx, actor, work, links)
}

// view is the project as actor sees it, with its links.
func (s *Service) view(ctx context.Context, actor Actor, id string) (*View, []Link, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, nil, err
	}
	v := &View{Project: *a.project, Role: a.role, Admin: actor.Admin, Team: team(a)}
	s.nameAncestors(ctx, actor, v.Team.Inherited)
	s.markUnknown(&v.Team)
	if v.Attributes, err = s.attributesOf(ctx, actor, id); err != nil {
		return nil, nil, err
	}
	v.Parent = s.parentRef(ctx, actor, a.project.ParentID)
	if err := s.family(ctx, actor, v); err != nil {
		return nil, nil, err
	}
	v.Ancestors = s.ancestors(ctx, actor, a)
	if s.Pages != nil && a.project.BriefPageID != "" {
		if p, err := s.Pages.Read(ctx, a.project.ID, a.project.BriefPageID); err == nil {
			v.Brief = p
		}
	}
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, nil, err
	}
	// A secret an administrator linked is one of the project's secrets, which
	// have their own answer with the reader's own rule (#3158).
	links = slices.DeleteFunc(links, func(l Link) bool { return l.Kind == KindSecret })
	if v.Items, err = s.itemsIn(ctx, actor, links, "", ""); err != nil {
		return nil, nil, err
	}
	v.ItemsHidden = hiddenLinks(links, v.Items)
	return v, links, nil
}

// family sets the view's children, its sub-projects table and its related
// projects, read from the project's own children and relations (#3000).
func (s *Service) family(ctx context.Context, actor Actor, v *View) error {
	children, err := s.Repo.Children(ctx, []string{v.ID})
	if err != nil {
		return err
	}
	v.Children = refsOf(children)
	if v.Related, err = s.related(ctx, actor, v.ID); err != nil {
		return err
	}
	v.SubProjects, err = s.subProjects(ctx, actor, children)
	return err
}

func team(a *access) Team {
	t := Team{Own: append([]Member{}, a.members[a.project.ID]...), Inherited: []InheritedMember{}}
	for _, id := range a.chain[1:] {
		for _, m := range a.members[id] {
			if !shadowed(t, m) {
				t.Inherited = append(t.Inherited, InheritedMember{Member: m, From: id})
			}
		}
	}
	return t
}

// markUnknown marks each team entry naming a persona the deployment does not
// have (#2988).
func (s *Service) markUnknown(t *Team) {
	if s.Persona == nil {
		return
	}
	unknown := func(m *Member) {
		if m.Persona != "" {
			exists, _ := s.Persona(m.Persona)
			m.UnknownPersona = !exists
		}
	}
	for i := range t.Own {
		unknown(&t.Own[i])
	}
	for i := range t.Inherited {
		unknown(&t.Inherited[i].Member)
	}
}

// nameAncestors names the project each inherited member is named on, for a
// reader who can open it; a reader on this project alone sees it unnamed.
func (s *Service) nameAncestors(ctx context.Context, actor Actor, inherited []InheritedMember) {
	names := map[string]string{}
	for i, m := range inherited {
		name, ok := names[m.From]
		if !ok {
			if a, err := s.seen(ctx, actor, m.From); err == nil {
				name = a.project.Name
			}
			names[m.From] = name
		}
		inherited[i].FromName = name
	}
}

// shadowed reports whether a nearer project already names m.
func shadowed(t Team, m Member) bool {
	same := func(o Member) bool { return strings.EqualFold(o.Email, m.Email) && o.Persona == m.Persona }
	return slices.ContainsFunc(t.Own, same) || slices.ContainsFunc(t.Inherited, func(i InheritedMember) bool { return same(i.Member) })
}

func (s *Service) parentRef(ctx context.Context, actor Actor, parent string) *Ref {
	if parent == "" {
		return nil
	}
	if a, err := s.seen(ctx, actor, parent); err == nil {
		return &Ref{ID: parent, Name: a.project.Name, Status: a.project.Status}
	}
	return &Ref{}
}

// refsOf names projects. A reader who opens a project sees each of its
// children: a team's reach runs down the tree.
func refsOf(ps []Project) []Ref {
	out := make([]Ref, 0, len(ps))
	for _, p := range ps {
		out = append(out, Ref{ID: p.ID, Name: p.Name, Status: p.Status})
	}
	return out
}

// related is the projects related to id that actor opens.
func (s *Service) related(ctx context.Context, actor Actor, id string) ([]Ref, error) {
	rels, err := s.Repo.Relations(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []Ref{}
	for _, r := range rels {
		other, label, back := r.B, r.Label, r.LabelOther
		if other == id {
			other = r.A
			if back != "" {
				label, back = back, label
			}
		}
		if a, err := s.seen(ctx, actor, other); err == nil {
			out = append(out, Ref{ID: other, Name: a.project.Name, Status: a.project.Status, Label: label, LabelOther: back})
		}
	}
	return out, nil
}

// ItemsOf is the items linked to a project that actor may open, by kind,
// narrowed to one kind and to a search over name and facts.
func (s *Service) ItemsOf(ctx context.Context, actor Actor, id, kind, search string) (map[string][]Item, error) {
	if _, err := s.seen(ctx, actor, id); err != nil {
		return nil, err
	}
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	return s.itemsIn(ctx, actor, links, kind, search)
}

// itemsIn resolves a project's links, which its caller has opened, for
// actor: by kind, narrowed to one kind and to a search.
func (s *Service) itemsIn(ctx context.Context, actor Actor, links []Link, kind, search string) (map[string][]Item, error) {
	kinds := Kinds
	if kind != "" {
		kinds = []string{kind}
	}
	return s.resolveKinds(ctx, actor, links, kinds, search)
}

// resolveKinds resolves the links of kinds for actor, every kind at once
// (#3000): each kind reads its own store.
func (s *Service) resolveKinds(ctx context.Context, actor Actor, links []Link, kinds []string, search string) (map[string][]Item, error) {
	ctx = WithLinked(ctx)
	byKind := map[string][]string{}
	for _, l := range links {
		if slices.Contains(kinds, l.Kind) {
			byKind[l.Kind] = append(byKind[l.Kind], l.ItemID)
		}
	}
	out := map[string][]Item{}
	if s.Items == nil || len(byKind) == 0 {
		return out, nil
	}
	got := make([][]Item, len(Kinds))
	g, gctx := errgroup.WithContext(ctx)
	for i, k := range Kinds {
		if len(byKind[k]) == 0 {
			continue
		}
		g.Go(func() error {
			items, err := s.resolveKind(gctx, actor, k, byKind[k], search)
			got[i] = items
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // resolveKind says which kind failed
	}
	for i, k := range Kinds {
		if len(got[i]) > 0 {
			out[k] = got[i]
		}
	}
	return out, nil
}

// hiddenLinks counts, by kind, the links that resolved to no item the reader
// opens.
func hiddenLinks(links []Link, items map[string][]Item) map[string]int {
	out := map[string]int{}
	for _, l := range links {
		out[l.Kind]++
	}
	for k, n := range out {
		if n -= len(items[k]); n > 0 {
			out[k] = n
		} else {
			delete(out, k)
		}
	}
	return out
}

// resolveKind is the items of one kind actor may open, in link order,
// narrowed by search.
func (s *Service) resolveKind(ctx context.Context, actor Actor, kind string, ids []string, search string) ([]Item, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	got, err := s.Items.Resolve(ctx, actor, kind, ids)
	if err != nil {
		return nil, fmt.Errorf("reading the project's %s items: %w", kind, err)
	}
	var out []Item
	for _, itemID := range ids {
		if it, ok := got[itemID]; ok && found(it, search) {
			out = append(out, it)
		}
	}
	return out, nil
}

func found(it Item, search string) bool {
	q := strings.ToLower(strings.TrimSpace(search))
	if q == "" || strings.Contains(strings.ToLower(it.Name), q) || strings.Contains(strings.ToLower(it.ID), q) {
		return true
	}
	for _, v := range it.Facts {
		if s, ok := v.(string); ok && strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// Knowledge is the project's pages, the one about the project first.
func (s *Service) Knowledge(ctx context.Context, actor Actor, id string) ([]Page, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if s.Pages == nil {
		return []Page{}, nil
	}
	pages, err := s.Pages.List(ctx, id)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(pages, func(x, y Page) int {
		if x.ID == a.project.BriefPageID {
			return -1
		}
		if y.ID == a.project.BriefPageID {
			return 1
		}
		return strings.Compare(strings.ToLower(x.Title), strings.ToLower(y.Title))
	})
	return pages, nil
}

// ReadPage is one of the project's pages; the one about the project when pageID is "".
func (s *Service) ReadPage(ctx context.Context, actor Actor, id, pageID string) (*Page, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if pageID == "" {
		pageID = a.project.BriefPageID
	}
	if s.Pages == nil || pageID == "" {
		return nil, refused("this project has no knowledge pages")
	}
	pages, err := s.Pages.List(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(pages, func(p Page) bool { return p.ID == pageID }) {
		return nil, refused(fmt.Sprintf("project %s has no page %q", a.project.Name, pageID))
	}
	return s.Pages.Read(ctx, id, pageID)
}

// PageInput is a new knowledge page: its title, body, and the page it sits
// under ("" for none).
type PageInput struct {
	Title        string
	Body         string
	ParentPageID string
}

// AddPage adds a knowledge page to the project (Member or Lead).
func (s *Service) AddPage(ctx context.Context, actor Actor, id string, in PageInput) (string, error) {
	if _, err := s.need(ctx, actor, id, RoleMember, "adding a page"); err != nil {
		return "", err
	}
	in.Title = strings.TrimSpace(in.Title)
	title := in.Title
	if title == "" {
		return "", refused("a page has a title")
	}
	if utf8.RuneCountInString(title) > MaxPageTitle {
		return "", refused(fmt.Sprintf("title: at most %d characters", MaxPageTitle))
	}
	if len(in.Body) > MaxPageBody {
		return "", refused(fmt.Sprintf("body: at most %d bytes", MaxPageBody))
	}
	if s.Pages == nil {
		return "", refused("this deployment keeps no knowledge pages")
	}
	if err := s.parentInProject(ctx, id, in.ParentPageID); err != nil {
		return "", err
	}
	pid, err := s.Pages.Create(ctx, id, in, actor.Email)
	if err != nil {
		return "", err
	}
	s.record(ctx, actor, "add_page", id, map[string]any{"page": pid, "title": title})
	return pid, nil
}

// parentInProject refuses a parent that is not one of the project's own
// pages (#3048), in the same words whether it is another project's page or
// no page at all, so the answer tells nobody which.
func (s *Service) parentInProject(ctx context.Context, id, parent string) error {
	if parent == "" {
		return nil
	}
	pages, err := s.Pages.List(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(pages, func(p Page) bool { return p.ID == parent }) {
		return refused("a page is placed under one of the project's own pages")
	}
	return nil
}
