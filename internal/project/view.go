package project

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Ref names another project as the reader may see it.
type Ref struct {
	ID string `json:"id,omitempty"`
	// Name is "" for a parent the reader does not see: the page says "a
	// parent project".
	Name   string `json:"name"`
	Status string `json:"status,omitempty"`
	Label  string `json:"label,omitempty"`
}

// FieldValue is a field the reader may see, with its value.
type FieldValue struct {
	Field
	Value string `json:"value"`
	// Hidden is a connection field set to a connection the reader does not
	// see: it reads as set, without the name.
	Hidden bool `json:"hidden,omitempty"`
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
	Role     string       `json:"role" example:"lead"`
	Admin    bool         `json:"admin,omitempty"`
	Parent   *Ref         `json:"parent,omitempty"`
	Fields   []FieldValue `json:"fields"`
	Team     Team         `json:"team"`
	Children []Ref        `json:"children"`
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
	// Uses is what the project's work uses that it does not link (#2996).
	Uses *Uses `json:"uses"`
}

// Get is a project as actor sees it: ErrNotFound when they do not.
func (s *Service) Get(ctx context.Context, actor Actor, id string) (*View, error) {
	a, err := s.open(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	v := &View{Project: *a.project, Role: a.role, Admin: actor.Admin, Team: team(a)}
	s.nameAncestors(ctx, actor, v.Team.Inherited)
	s.markUnknown(&v.Team)
	if v.Fields, err = s.fieldValues(ctx, actor, a); err != nil {
		return nil, err
	}
	v.Parent = s.parentRef(ctx, actor, a.project.ParentID)
	all, err := s.List(ctx, actor, ListFilter{Status: StatusAny})
	if err != nil {
		return nil, err
	}
	if v.Children, v.Related, err = s.neighborsIn(ctx, id, all); err != nil {
		return nil, err
	}
	v.SubProjects = s.subProjects(ctx, actor, id, all)
	v.Ancestors = s.ancestors(ctx, actor, a)
	if s.Pages != nil && a.project.BriefPageID != "" {
		if p, err := s.Pages.Read(ctx, a.project.ID, a.project.BriefPageID); err == nil {
			v.Brief = p
		}
	}
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	if v.Items, err = s.itemsIn(ctx, actor, links, "", ""); err != nil {
		return nil, err
	}
	v.ItemsHidden = hiddenLinks(links, v.Items)
	if v.Uses, err = s.usesOf(ctx, actor, v.Items, links); err != nil {
		return nil, err
	}
	return v, nil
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
			if a, err := s.open(ctx, actor, m.From); err == nil {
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
	if a, err := s.open(ctx, actor, parent); err == nil {
		return &Ref{ID: parent, Name: a.project.Name, Status: a.project.Status}
	}
	return &Ref{}
}

// neighbors is the children and related projects actor sees.
func (s *Service) neighborsIn(ctx context.Context, id string, all []Summary) (children, related []Ref, err error) {
	seen := map[string]Summary{}
	children = []Ref{}
	for _, p := range all {
		seen[p.ID] = p
		if p.ParentID == id {
			children = append(children, Ref{ID: p.ID, Name: p.Name, Status: p.Status})
		}
	}
	rels, err := s.Repo.Relations(ctx, id)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the store says what failed
	}
	related = []Ref{}
	for _, r := range rels {
		other := r.A
		if other == id {
			other = r.B
		}
		if p, ok := seen[other]; ok {
			related = append(related, Ref{ID: p.ID, Name: p.Name, Status: p.Status, Label: r.Label})
		}
	}
	return children, related, nil
}

// fieldValues is every field actor may see with its value.
func (s *Service) fieldValues(ctx context.Context, actor Actor, a *access) ([]FieldValue, error) {
	fields, err := s.Repo.Fields(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	values, err := s.Repo.Values(ctx, a.project.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	out := []FieldValue{}
	for _, f := range fields {
		if f.Visibility == VisibleLeads && !a.atLeast(RoleLead) {
			continue
		}
		fv := FieldValue{Field: f, Value: values[f.ID]}
		if s.hidesConnection(ctx, actor, fv) {
			fv.Value, fv.Hidden = "", true
		}
		out = append(out, fv)
	}
	return out, nil
}

// hidesConnection reports whether a connection field names a connection
// actor does not see, so its name is withheld.
func (s *Service) hidesConnection(ctx context.Context, actor Actor, fv FieldValue) bool {
	if fv.Type != FieldConnection || fv.Value == "" || actor.Admin {
		return false
	}
	return s.ConnectionVisible == nil || !s.ConnectionVisible(ctx, actor, fv.Value)
}

// ItemsOf is the items linked to a project that actor may open, by kind,
// narrowed to one kind and to a search over name and facts.
func (s *Service) ItemsOf(ctx context.Context, actor Actor, id, kind, search string) (map[string][]Item, error) {
	if _, err := s.open(ctx, actor, id); err != nil {
		return nil, err
	}
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	return s.itemsIn(ctx, actor, links, kind, search)
}

// itemsIn resolves a project's links, which its caller has opened, for
// actor: by kind, narrowed to one kind and to a search.
func (s *Service) itemsIn(ctx context.Context, actor Actor, links []Link, kind, search string) (map[string][]Item, error) {
	ctx = WithLinked(ctx)
	byKind := map[string][]string{}
	for _, l := range links {
		if kind == "" || l.Kind == kind {
			byKind[l.Kind] = append(byKind[l.Kind], l.ItemID)
		}
	}
	out := map[string][]Item{}
	if s.Items == nil {
		return out, nil
	}
	for _, k := range Kinds {
		items, err := s.resolveKind(ctx, actor, k, byKind[k], search)
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			out[k] = items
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

// Fields is the field definitions; any signed-in person reads them, since
// a project form shows them, but leads-only ones are listed to administrators
// and leads only by Get.
func (s *Service) Fields(ctx context.Context) ([]Field, error) {
	return s.Repo.Fields(ctx) //nolint:wrapcheck // the store says what failed
}

// maxLabelChars is the longest field label.
const maxLabelChars = 80

// errFieldsAdmin refuses a field change by anyone but an administrator.
var errFieldsAdmin = notAllowed("project fields are defined by administrators")

// SaveField adds or changes a field definition (administrators).
func (s *Service) SaveField(ctx context.Context, actor Actor, f Field) (*Field, error) {
	if !actor.Admin {
		return nil, errFieldsAdmin
	}
	if err := normalizeField(&f); err != nil {
		return nil, err
	}
	if err := s.fieldChange(ctx, &f); err != nil {
		return nil, err
	}
	if err := s.Repo.SaveField(ctx, &f, actor.Email); err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	s.record(ctx, actor, "save_field", "", map[string]any{"field": f.ID, "label": f.Label, "type": f.Type, "visibility": f.Visibility})
	return &f, nil
}

// normalizeField trims and defaults a field definition and refuses one that
// is not whole.
func normalizeField(f *Field) error {
	f.Label = strings.TrimSpace(f.Label)
	if f.Label == "" || len(f.Label) > maxLabelChars {
		return refused(fmt.Sprintf("a field's label is 1 to %d characters", maxLabelChars))
	}
	if !slices.Contains(FieldTypes, f.Type) {
		return refused("a field's type is one of " + strings.Join(FieldTypes, ", "))
	}
	if f.Visibility == "" {
		f.Visibility = VisibleTeam
	}
	if f.Visibility != VisibleTeam && f.Visibility != VisibleLeads {
		return refused("a field is visible to the team or to leads")
	}
	if f.Options == nil {
		f.Options = []string{}
	}
	if f.Type == FieldChoice && len(f.Options) == 0 {
		return refused("a choice field lists its options")
	}
	return nil
}

// fieldChange gives a new field its id, and refuses changing the type of a
// field with values or removing an option a project uses.
func (s *Service) fieldChange(ctx context.Context, f *Field) error {
	if f.ID == "" {
		f.ID = NewID("fld_")
		return nil
	}
	fields, err := s.Repo.Fields(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the store says what failed
	}
	i := slices.IndexFunc(fields, func(o Field) bool { return o.ID == f.ID })
	if i < 0 {
		return refused(fmt.Sprintf("no project field %q", f.ID))
	}
	old := fields[i]
	if old.Type != f.Type {
		if err := s.unused(ctx, f.ID, "", func(n int) string {
			return fmt.Sprintf("%s has values on %d projects; its type stays %s", old.Label, n, old.Type)
		}); err != nil {
			return err
		}
	}
	for _, o := range old.Options {
		if slices.Contains(f.Options, o) {
			continue
		}
		if err := s.unused(ctx, f.ID, o, func(n int) string {
			return fmt.Sprintf("%d projects use %q; change their %s first", n, o, old.Label)
		}); err != nil {
			return err
		}
	}
	return nil
}

// unused refuses, with why's sentence, a field value (or option) some
// project holds.
func (s *Service) unused(ctx context.Context, fieldID, option string, why func(n int) string) error {
	n, err := s.Repo.FieldUses(ctx, fieldID, option)
	if err != nil {
		return fmt.Errorf("counting the projects using a field: %w", err)
	}
	if n > 0 {
		return refused(why(n))
	}
	return nil
}

// DeleteField removes a field and every project's value for it.
func (s *Service) DeleteField(ctx context.Context, actor Actor, id string) error {
	if !actor.Admin {
		return errFieldsAdmin
	}
	if err := s.Repo.DeleteField(ctx, id); err != nil {
		return err //nolint:wrapcheck // the store says what failed
	}
	s.record(ctx, actor, "delete_field", "", map[string]any{"field": id})
	return nil
}

// Knowledge is the project's pages, the brief first.
func (s *Service) Knowledge(ctx context.Context, actor Actor, id string) ([]Page, error) {
	a, err := s.open(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if s.Pages == nil {
		return []Page{}, nil
	}
	pages, err := s.Pages.List(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the page store says what failed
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

// ReadPage is one of the project's pages; the brief when pageID is "".
func (s *Service) ReadPage(ctx context.Context, actor Actor, id, pageID string) (*Page, error) {
	a, err := s.open(ctx, actor, id)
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
		return nil, err //nolint:wrapcheck // the page store says what failed
	}
	if !slices.ContainsFunc(pages, func(p Page) bool { return p.ID == pageID }) {
		return nil, refused(fmt.Sprintf("project %s has no page %q", a.project.Name, pageID))
	}
	return s.Pages.Read(ctx, id, pageID) //nolint:wrapcheck // the page store says what failed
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
	if s.Pages == nil {
		return "", refused("this deployment keeps no knowledge pages")
	}
	pid, err := s.Pages.Create(ctx, id, in, actor.Email)
	if err != nil {
		return "", err //nolint:wrapcheck // the page store says what failed
	}
	s.record(ctx, actor, "add_page", id, map[string]any{"page": pid, "title": title})
	return pid, nil
}
