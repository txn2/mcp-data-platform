package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	// maxNameChars is the longest project name, and maxPurposeChars the
	// longest description a person can give one (#3328).
	maxNameChars    = 120
	maxPurposeChars = 1000
	// maxChain bounds a walk up the parent chain, well past MaxDepth, so a
	// cycle a bad row could make ends.
	maxChain = 16
	// keyName is the name in an audit record's detail.
	keyName = "name"
)

// notAllowed is a change the caller's role does not make, saying why.
func notAllowed(why string) error { return &notAllowedError{why: why} }

type notAllowedError struct{ why string }

func (e *notAllowedError) Error() string { return e.why + ": " + ErrNotAllowed.Error() }
func (*notAllowedError) Unwrap() error   { return ErrNotAllowed }

// Repo is what the service keeps projects in (Store).
type Repo interface {
	Insert(ctx context.Context, p *Project, first Member) error
	Get(ctx context.Context, id string) (*Project, error)
	Chain(ctx context.Context, id string) ([]string, error)
	Height(ctx context.Context, id string) (int, error)
	Visible(ctx context.Context, email string, personas []string) ([]Project, error)
	All(ctx context.Context) ([]Project, error)
	// Update writes p for by.
	// Update writes the fields in names, checked, for by, onto the project as it
	// is held, and answers it. Its attributes are not the record's.
	Update(ctx context.Context, id string, in Patch, by string) (*Project, error)
	SetBrief(ctx context.Context, id, pageID string) error
	// SetPageArrangement records the order of the project's linked pages and
	// the one pinned to the top (#3145).
	SetPageArrangement(ctx context.Context, id string, order []string, pinned string) error
	// Delete removes the project for by, and keeps its name for the people who
	// could open it (#3316).
	Delete(ctx context.Context, id, by string) error
	HasChildren(ctx context.Context, id string) (bool, error)
	// Children is every project whose parent is one of ids, by name.
	Children(ctx context.Context, ids []string) ([]Project, error)
	Members(ctx context.Context, ids []string) (map[string][]Member, error)
	// SetMembers stores lines of one team, all of them or none, and answers
	// each one's added_at: the time it was first added, kept when only the
	// role changes (#2973).
	SetMembers(ctx context.Context, ms []Member) ([]time.Time, error)
	RemoveMember(ctx context.Context, projectID, email, persona, by string) (bool, error)
	Links(ctx context.Context, projectIDs []string) ([]Link, error)
	ProjectsOf(ctx context.Context, kind, itemID string) ([]string, error)
	ProjectsOfItems(ctx context.Context, kind string, itemIDs []string) (map[string][]string, error)
	AddLink(ctx context.Context, l Link) error
	RemoveLink(ctx context.Context, l Link, by string) (bool, error)
	Relations(ctx context.Context, id string) ([]Relation, error)
	Relate(ctx context.Context, r Relation) error
	Unrelate(ctx context.Context, a, b, by string) error
}

// Page is one of a project's knowledge pages, as the project reads it.
type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Summary is the page's description, what a search of the page list
	// matches besides the title (#3145).
	Summary      string    `json:"summary,omitempty"`
	Body         string    `json:"body,omitempty"`
	ParentPageID string    `json:"parent_page_id,omitempty"`
	UpdatedBy    string    `json:"updated_by,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	Version      int       `json:"version"`
	// PortalURL is where a person reads the page inside its project
	// (#3143), answered by manage_project.
	PortalURL string `json:"portal_url,omitempty"`
}

// Pages is the knowledge system as a project uses it: the pages it owns.
type Pages interface {
	Create(ctx context.Context, projectID string, page PageInput, by string) (string, error)
	List(ctx context.Context, projectID string) ([]Page, error)
	// Read is one page of projectID's, an error when the page is not that
	// project's.
	Read(ctx context.Context, projectID, pageID string) (*Page, error)
	// Update writes the edit's body, title or both as the page's next version,
	// made against its base version: ErrPageMoved when the page was saved since
	// (#3128).
	Update(ctx context.Context, projectID string, w PageWrite) error
}

// PageWrite is one write of a project page's next version (#3128): the page,
// its new title and whole new body, each nil to keep what it is, the version it
// was made against, who made it and what the page's history says of it.
type PageWrite struct {
	PageID  string
	Title   *string
	Body    *string
	Base    int
	By      string
	Summary string
}

// Item is a linked item as a reader who may open it sees it: its name, where
// it opens in the portal, and the facts its kind's section shows.
type Item struct {
	Kind  string         `json:"kind"`
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Path  string         `json:"path,omitempty"`
	Facts map[string]any `json:"facts"`
	// Uses is what a linked automation, application or site uses that the
	// reader may open, and UsesHidden how many more it uses that they may
	// not (#2996).
	Uses       []ItemRef `json:"uses,omitempty"`
	UsesHidden int       `json:"uses_hidden,omitempty"`
}

// Items resolves linked items for a reader: only those the reader may open by
// the item's own rules are returned. A kind it cannot read returns none.
type Items interface {
	Resolve(ctx context.Context, actor Actor, kind string, ids []string) (map[string]Item, error)
}

// Recorder records each change for the audit log.
type Recorder func(ctx context.Context, actor Actor, action, projectID string, detail map[string]any)

// Service applies the rules.
type Service struct {
	Repo  Repo
	Pages Pages
	Items Items
	// Uses works out what the project's linked work uses (#2996); nil
	// works out nothing.
	Uses UsesFinder
	// Unlinked is told of links a project dropped: an unlink, and every link
	// of a project being deleted, before it goes. A site grant to the
	// project's team lasts as long as the link (#2910). nil is told nothing.
	Unlinked func(ctx context.Context, actor Actor, projectID string, links []Link)
	// Attributes is the attribute groups projects carry (#3156); nil on a
	// deployment with none.
	Attributes *attribute.Service
	Record     Recorder
	Now        func() time.Time
	// Persona reports whether a persona is named so and whether it is
	// external (#2988, #2986); nil checks nothing.
	Persona func(name string) (exists, external bool)
}

// NewID is a fresh project id.
func NewID(prefix string) string {
	var b [10]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func (s *Service) record(ctx context.Context, actor Actor, action, projectID string, detail map[string]any) {
	if s.Record != nil {
		s.Record(ctx, actor, action, projectID, detail)
	}
}

// access is what the actor holds on one project.
type access struct {
	project *Project
	chain   []string
	members map[string][]Member
	role    string
	admin   bool
}

func (a *access) atLeast(role string) bool { return a.admin || AtLeast(a.role, role) }

// seen reads a project the actor sees, ErrNotFound when they do not.
func (s *Service) seen(ctx context.Context, actor Actor, id string) (*access, error) {
	type opened struct {
		a   *access
		err error
	}
	o := Remember(ctx, "open\x00"+actorKey(actor)+"\x00"+id, func() opened {
		a, err := s.openOnce(ctx, actor, id)
		return opened{a, err}
	})
	return o.a, o.err
}

// actorKey names everything about actor that what a read works out for
// them depends on.
func actorKey(a Actor) string {
	return fmt.Sprintf("%q %q %q %v %v %q", a.Email, a.Subject, a.Personas, a.Admin, a.External, a.Roles)
}

// openOnce reads a project and the reader's role on it.
func (s *Service) openOnce(ctx context.Context, actor Actor, id string) (*access, error) {
	if actor.External && !actor.Admin {
		return nil, ErrNotFound
	}
	p, err := s.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	chain, err := s.Repo.Chain(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := s.Repo.Members(ctx, chain)
	if err != nil {
		return nil, err
	}
	a := &access{project: p, chain: chain, members: members, role: RoleIn(actor, chain, members), admin: actor.Admin}
	if !a.admin && a.role == "" {
		return nil, ErrNotFound
	}
	return a, nil
}

// Opens reports whether actor can open a project now: the decision every
// project read makes, for a person who is not the caller (#3259).
func (s *Service) Opens(ctx context.Context, actor Actor, id string) bool {
	_, err := s.seen(ctx, actor, id)
	return err == nil
}

// need opens a project and refuses an actor below role.
func (s *Service) need(ctx context.Context, actor Actor, id, role, what string) (*access, error) {
	a, err := s.seen(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !a.atLeast(role) {
		return nil, notAllowed(fmt.Sprintf("%s needs %s on project %s", what, roleWord(role), a.project.Name))
	}
	return a, nil
}

func roleWord(role string) string {
	switch role {
	case RoleLead:
		return "Lead"
	case RoleMember:
		return "Member or Lead"
	}
	return "a role"
}

// Folders are the projects whose folder and pages a person reads, the ones
// they write as Member or Lead, and the ones they lead.
type Folders struct{ Read, Write, Lead []string }

// Reach is the projects a person sees, by what they may do there. It is what a
// project's folder and pages are read and written by.
func (s *Service) Reach(ctx context.Context, email string, personas []string) (Folders, error) {
	out := Folders{Read: []string{}, Write: []string{}, Lead: []string{}}
	visible, err := s.Repo.Visible(ctx, email, personas)
	if err != nil {
		return out, err
	}
	roles, err := s.roles(ctx, Actor{Email: email, Personas: personas}, visible)
	if err != nil {
		return out, err
	}
	for _, p := range visible {
		out.Read = append(out.Read, p.ID)
		if AtLeast(roles[p.ID], RoleMember) {
			out.Write = append(out.Write, p.ID)
		}
		if AtLeast(roles[p.ID], RoleLead) {
			out.Lead = append(out.Lead, p.ID)
		}
	}
	return out, nil
}

// LeadsOf is the addresses of the Leads a project's team names, the nearest
// team's of its chain that names one: who is asked about the project. It is
// empty for a project that is gone.
func (s *Service) LeadsOf(ctx context.Context, id string) ([]string, error) {
	lines, err := s.nearestLeads(ctx, id, func(m Member) bool { return m.Email != "" })
	if err != nil {
		return nil, err
	}
	var leads []string
	for _, m := range lines {
		leads = append(leads, m.Email)
	}
	return leads, nil
}

// LeadLines is the Leads a project's team names, people and personas, the
// nearest team's of its chain that names one: who is told about the project.
func (s *Service) LeadLines(ctx context.Context, id string) ([]Member, error) {
	return s.nearestLeads(ctx, id, func(Member) bool { return true })
}

// nearestLeads is the Leads among the lines that count of the nearest team that has
// one.
func (s *Service) nearestLeads(ctx context.Context, id string, counts func(Member) bool) ([]Member, error) {
	chain, err := s.Repo.Chain(ctx, id)
	if err != nil {
		return nil, err
	}
	members, err := s.Repo.Members(ctx, chain)
	if err != nil {
		return nil, err
	}
	for _, at := range chain {
		leads := slices.DeleteFunc(slices.Clone(members[at]), func(m Member) bool { return m.Role != RoleLead || !counts(m) })
		if len(leads) > 0 {
			return leads, nil
		}
	}
	return nil, nil
}

// roles is actor's role on each project of a set closed under descendants.
func (s *Service) roles(ctx context.Context, actor Actor, projects []Project) (map[string]string, error) {
	ids := make([]string, 0, len(projects))
	parent := map[string]string{}
	for _, p := range projects {
		ids = append(ids, p.ID)
		parent[p.ID] = p.ParentID
	}
	members, err := s.Repo.Members(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range projects {
		chain := []string{}
		for id, n := p.ID, 0; id != "" && n < maxChain; id, n = parent[id], n+1 {
			chain = append(chain, id)
		}
		out[p.ID] = RoleIn(actor, chain, members)
	}
	return out, nil
}

// Summary is a project in a list.
type Summary struct {
	Project
	Role string `json:"role" example:"lead"`
	// Parent is the parent's name, "" when it has none or the reader does
	// not see it.
	Parent string `json:"parent,omitempty"`
	// Attributes is the values the project holds that the reader sees (#3156),
	// where the list was asked for them: an empty list for a project with none.
	Attributes []attribute.GroupView `json:"attributes,omitzero"`
}

// ListFilter narrows a list.
type ListFilter struct {
	Query  string
	Status string
	Parent string
	// Attributes keeps the projects holding every value it names (#3156).
	Attributes []attribute.Term
}

// ListWithAttributes is List with each project's attribute values.
func (s *Service) ListWithAttributes(ctx context.Context, actor Actor, f ListFilter) ([]Summary, error) {
	list, err := s.List(ctx, actor, f)
	if err != nil || s.Attributes == nil {
		return list, err
	}
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	views, err := s.Attributes.Views(ctx, who(actor), attribute.KindProject, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range f.Attributes {
		held, err := s.Attributes.Holding(ctx, who(actor), t, attribute.KindProject)
		if err != nil {
			return nil, err
		}
		list = slices.DeleteFunc(list, func(p Summary) bool {
			return !slices.ContainsFunc(held, func(m attribute.Match) bool { return m.ItemID == p.ID })
		})
	}
	for i := range list {
		list[i].Attributes = attribute.Held(views[list[i].ID])
	}
	return list, nil
}

// List is the projects actor sees, filtered by everything but attributes.
func (s *Service) List(ctx context.Context, actor Actor, f ListFilter) ([]Summary, error) {
	if actor.External && !actor.Admin {
		return []Summary{}, nil
	}
	var all []Project
	var err error
	if actor.Admin {
		all, err = s.Repo.All(ctx)
	} else {
		all, err = s.Repo.Visible(ctx, actor.Email, actor.Personas)
	}
	if err != nil {
		return nil, err
	}
	roles, err := s.roles(ctx, actor, all)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range all {
		names[p.ID] = p.Name
	}
	out := []Summary{}
	for _, p := range all {
		if matches(p, f) {
			out = append(out, Summary{Project: p, Role: roles[p.ID], Parent: names[p.ParentID]})
		}
	}
	return out, nil
}

func matches(p Project, f ListFilter) bool {
	if f.Status != "" && f.Status != StatusAny && p.Status != f.Status {
		return false
	}
	if f.Status == "" && p.Status == StatusArchived {
		return false
	}
	if f.Parent != "" && p.ParentID != f.Parent {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	return q == "" || strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Description), q)
}

// CreateInput is a new project.
type CreateInput struct {
	Name        string
	Description string
	Parent      string
	// Attributes is the attribute values it starts with and the group added.
	Attributes attribute.Edit
}

// Create makes a project with the actor its first Lead, its first page and
// its attributes.
func (s *Service) Create(ctx context.Context, actor Actor, in CreateInput) (*Project, error) {
	if err := named(actor); err != nil {
		return nil, err
	}
	name, err := projectName(in.Name)
	if err != nil {
		return nil, err
	}
	if in.Parent != "" {
		if err := s.placeUnder(ctx, actor, "", in.Parent, 1); err != nil {
			return nil, err
		}
	}
	purpose, err := purposeOf(in.Description, "")
	if err != nil {
		return nil, err
	}
	p := &Project{ID: NewID("prj_"), Name: name, Description: purpose, Status: StatusActive, ParentID: in.Parent, CreatedBy: actor.Email, PageOrder: []string{}}
	attributes, err := s.planNew(ctx, actor, p.ID, in.Attributes)
	if err != nil {
		return nil, err
	}
	if err := s.Repo.Insert(ctx, p, Member{ProjectID: p.ID, Email: strings.ToLower(actor.Email), Role: RoleLead, AddedBy: actor.Email}); err != nil {
		return nil, err
	}
	if err := attributes.Write(ctx); err != nil {
		return nil, err
	}
	s.addBrief(ctx, actor, p)
	s.record(ctx, actor, "create", p.ID, map[string]any{keyName: p.Name, "parent": p.ParentID})
	return p, nil
}

// projectName is a project's name trimmed, refused when empty or too long.
func projectName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > maxNameChars {
		return "", refused(fmt.Sprintf("a project's name is 1 to %d characters", maxNameChars))
	}
	return name, nil
}

// purposeOf is a project's description trimmed, refused when it is too long. A
// longer one stored before there was a limit can be saved as it is.
func purposeOf(raw, was string) (string, error) {
	purpose := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(purpose); n > maxPurposeChars && purpose != was {
		return "", refused(fmt.Sprintf("the purpose of a project can have up to %d characters; this one has %d", maxPurposeChars, n))
	}
	return purpose, nil
}

// addBrief gives a new project its first page, which says what it is about. A project is made without
// one when the page cannot be written, and that is logged.
func (s *Service) addBrief(ctx context.Context, actor Actor, p *Project) {
	if s.Pages == nil {
		return
	}
	id, err := s.Pages.Create(ctx, p.ID, PageInput{Title: FirstPageTitle(p.Name), Body: briefTemplate}, actor.Email)
	if err == nil {
		p.BriefPageID = id
		err = s.Repo.SetBrief(ctx, p.ID, id)
	}
	if err != nil {
		warn(ctx, "project made without its first page", p.ID, err)
	}
}

// FirstPageTitle is what a project's first page is called until a person gives
// it a title of their own. Lists and search span projects, so it names its own
// (#3590).
func FirstPageTitle(name string) string { return "About " + name }

// oldFirstTitle is what the page of every project was called before (#3590). A
// replica of that release can still make one while a rollout runs.
const oldFirstTitle = "Brief"

// warn logs what did not work beside a change of project id that did.
func warn(ctx context.Context, what, id string, err error) {
	slog.WarnContext(ctx, what, "project", id, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
}

// followName gives the first page of a renamed project the title of its new
// name, unless a person gave the page one of their own. The project is renamed
// either way: a page that could not be written is logged.
func (s *Service) followName(ctx context.Context, actor Actor, was string, p *Project) {
	if s.Pages == nil || p.BriefPageID == "" || was == p.Name {
		return
	}
	// The version the request began from is the project's, not the page's.
	ctx = basedon.Without(ctx)
	err := s.retitleFirst(ctx, actor, was, p)
	if errors.Is(err, ErrPageMoved) {
		// Saved between the read and the write: once more, against that version.
		err = s.retitleFirst(ctx, actor, was, p)
	}
	if err != nil {
		warn(ctx, "first page kept its title when the project was renamed", p.ID, err)
	}
}

func (s *Service) retitleFirst(ctx context.Context, actor Actor, was string, p *Project) error {
	page, err := s.Pages.Read(ctx, p.ID, p.BriefPageID)
	if err != nil {
		return err
	}
	if page.Title != FirstPageTitle(was) && page.Title != oldFirstTitle {
		return nil
	}
	title := FirstPageTitle(p.Name)
	return s.Pages.Update(ctx, p.ID, PageWrite{PageID: page.ID, Title: &title, Base: page.Version, By: actor.Email, Summary: "Renamed with the project"})
}

// briefTemplate is what a new project's first page starts with.
const briefTemplate = "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n"

// named refuses an actor who is not a named, internal person.
func named(actor Actor) error {
	if actor.Email == "" {
		return refused("a project is made by a signed-in person")
	}
	if actor.External {
		return notAllowed("external accounts cannot create projects")
	}
	return nil
}

// placeUnder checks that the project id, of the given height, may sit under
// parent: the actor is Member or Lead there, and it fits.
func (s *Service) placeUnder(ctx context.Context, actor Actor, id, parent string, height int) error {
	a, err := s.need(ctx, actor, parent, RoleMember, "a project under "+parent)
	if err != nil {
		return err
	}
	return Fits(id, height, a.project.Name, a.chain)
}

// Patch changes a project; nil leaves a field as it is.
type Patch struct {
	Name        *string
	Description *string
	Status      *string
	Parent      *string
	// Attributes changes the project's attributes and the groups it carries.
	Attributes attribute.Edit
}

// On is p with the record's fields the patch names.
func (in Patch) On(p Project) Project {
	for _, f := range []struct{ to, from *string }{{&p.Name, in.Name}, {&p.Description, in.Description}, {&p.Status, in.Status}, {&p.ParentID, in.Parent}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	return p
}

// record reports whether the patch changes the project itself, not only its
// attributes.
func (in Patch) record() bool { return in.leadOnly() || in.Description != nil }

// leadOnly reports whether the patch changes what only a Lead changes.
func (in Patch) leadOnly() bool { return in.Name != nil || in.Status != nil || in.Parent != nil }

// Update applies a patch: the description and the attributes a reader sees need
// Member, the rest Lead. Everything is checked before anything is written.
func (s *Service) Update(ctx context.Context, actor Actor, id string, in Patch) (*Project, error) {
	need := RoleMember
	if in.leadOnly() {
		need = RoleLead
	}
	a, err := s.need(ctx, actor, id, need, "this change")
	if err != nil {
		return nil, err
	}
	if err := s.checkRecord(ctx, actor, a.project, &in); err != nil {
		return nil, err
	}
	attributes, err := s.plan(ctx, actor, id, in.Attributes)
	if err != nil {
		return nil, err
	}
	p := a.project
	was := p.Name
	if in.record() {
		if p, err = s.Repo.Update(ctx, id, in, actor.Email); err != nil {
			return nil, err
		}
		s.followName(ctx, actor, was, p)
		s.record(ctx, actor, "update", p.ID, map[string]any{keyName: p.Name, "status": p.Status, "parent": p.ParentID})
	}
	return p, attributes.Write(ctx)
}

// checkRecord checks the record's fields a patch of p names, and leaves them as
// they are stored. A parent p has already is no change.
func (s *Service) checkRecord(ctx context.Context, actor Actor, p *Project, in *Patch) error {
	if err := checkFields(p, in); err != nil {
		return err
	}
	if in.Parent == nil || *in.Parent == p.ParentID {
		in.Parent = nil
		return nil
	}
	return s.mayMove(ctx, actor, p, *in.Parent)
}

// checkFields checks a patch's name, description and status.
func checkFields(p *Project, in *Patch) error {
	if in.Name != nil {
		name, err := projectName(*in.Name)
		if err != nil {
			return err
		}
		in.Name = &name
	}
	if in.Description != nil {
		purpose, err := purposeOf(*in.Description, p.Description)
		if err != nil {
			return err
		}
		in.Description = &purpose
	}
	if in.Status != nil && *in.Status != StatusActive && *in.Status != StatusArchived {
		return refused("status is active or archived")
	}
	return nil
}

// mayMove refuses a move of p under parent ("" for none) that actor may not
// make, or that Fits refuses.
func (s *Service) mayMove(ctx context.Context, actor Actor, p *Project, parent string) error {
	if parent == "" {
		return nil
	}
	height, err := s.Repo.Height(ctx, p.ID)
	if err != nil {
		return err
	}
	return s.placeUnder(ctx, actor, p.ID, parent, height)
}

// Fits refuses a place for the project id, which spans height levels, under the
// project named parent, whose chain is itself and the ones above it: under
// itself, and past MaxDepth. The store asks again in the transaction that moves
// it, since another move may have been made meanwhile.
func Fits(id string, height int, parent string, chain []string) error {
	if slices.Contains(chain, id) {
		return refused("a project cannot be moved under itself or one of its sub-projects")
	}
	if len(chain)+height > MaxDepth {
		return refused(fmt.Sprintf("projects go %d levels deep; under %s this would be level %d", MaxDepth, parent, len(chain)+height))
	}
	return nil
}

// Delete removes a leaf project with its team, attributes, links and pages.
func (s *Service) Delete(ctx context.Context, actor Actor, id string) error {
	a, err := s.need(ctx, actor, id, RoleLead, "deleting a project")
	if err != nil {
		return err
	}
	if kids, err := s.Repo.HasChildren(ctx, id); err != nil || kids {
		if err != nil {
			return err
		}
		return refused(fmt.Sprintf("project %s has sub-projects; move or delete them first", a.project.Name))
	}
	if s.Unlinked != nil {
		links, err := s.Repo.Links(ctx, []string{id})
		if err != nil {
			return err
		}
		s.Unlinked(ctx, actor, id, links)
	}
	if err := s.Repo.Delete(ctx, id, actor.Email); err != nil {
		return err
	}
	s.record(ctx, actor, "delete", id, map[string]any{keyName: a.project.Name})
	return nil
}

// MemberInput names who a team entry is (an email or a persona) and their
// role.
type MemberInput struct {
	Email   string
	Persona string
	Role    string
}

// maxMembersAtOnce is how many lines one call adds to a team.
const maxMembersAtOnce = 200

// SetMember adds a person or persona with a role, or changes their role.
func (s *Service) SetMember(ctx context.Context, actor Actor, id string, in MemberInput, external func(string) bool) (*Member, error) {
	out, err := s.SetMembers(ctx, actor, id, []MemberInput{in}, external)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// SetMembers adds people and personas with their roles, or changes the roles:
// all of them, or none when one is refused (#3327).
func (s *Service) SetMembers(ctx context.Context, actor Actor, id string, list []MemberInput, external func(string) bool) ([]Member, error) {
	a, err := s.need(ctx, actor, id, RoleLead, "managing the team")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || len(list) > maxMembersAtOnce {
		return nil, refused(fmt.Sprintf("name 1 to %d people and personas at once", maxMembersAtOnce))
	}
	out, err := s.checkMembers(id, list, actor.Email, external)
	if err != nil {
		return nil, err
	}
	if err := keepsALead(a, out); err != nil {
		return nil, err
	}
	added, err := s.Repo.SetMembers(ctx, out)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].AddedAt = added[i]
		s.record(ctx, actor, "set_member", id, map[string]any{"member": out[i].Email + out[i].Persona, "role": out[i].Role})
	}
	return out, nil
}

// checkMembers is the lines a caller asks for, checked, each named once.
func (s *Service) checkMembers(id string, list []MemberInput, by string, external func(string) bool) ([]Member, error) {
	out := make([]Member, 0, len(list))
	for _, in := range list {
		m, err := s.checkMember(id, in, by, external)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(o Member) bool { return o.Email == m.Email && o.Persona == m.Persona }) {
			return nil, refused(m.Email + m.Persona + " is in the list twice")
		}
		out = append(out, m)
	}
	return out, nil
}

// checkMember is one line of a team as a caller asks for it, checked.
func (s *Service) checkMember(id string, in MemberInput, by string, external func(string) bool) (Member, error) {
	m, err := memberOf(id, in.Email, in.Persona, in.Role, by)
	if err != nil {
		return Member{}, err
	}
	if m.Email != "" && external != nil && external(m.Email) {
		return Member{}, refused("No one was added. " + m.Email + " has an external persona and cannot be added to a project. Remove them and add the others.")
	}
	return m, s.checkPersona(m.Persona)
}

// checkPersona refuses a team entry naming a persona the deployment does not
// have, and an external persona, whose people never reach a project (#2988,
// #2986).
func (s *Service) checkPersona(name string) error {
	if name == "" || s.Persona == nil {
		return nil
	}
	exists, external := s.Persona(name)
	switch {
	case !exists:
		return refused(fmt.Sprintf("there is no persona named %q; name a person by their email address, or a persona by its name", name))
	case external:
		return refused(fmt.Sprintf("%s is an external persona and cannot be added to a project team", name))
	}
	return nil
}

func memberOf(id, email, persona, role, by string) (Member, error) {
	email, persona = strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(persona)
	if (email == "") == (persona == "") {
		return Member{}, refused("name a person (email) or a persona, not both")
	}
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			return Member{}, refused(fmt.Sprintf("%q is not an email address", email))
		}
	}
	if role == "" {
		role = RoleMember
	}
	if !validRole(role) {
		return Member{}, refused("role is lead, member or viewer")
	}
	return Member{ProjectID: id, Email: email, Persona: persona, Role: role, AddedBy: by}, nil
}

// keepsALead refuses a change of lines that leaves the project without a named
// Lead.
func keepsALead(a *access, change []Member) error {
	last := ""
	for _, m := range a.members[a.project.ID] {
		if m.Email == "" || m.Role != RoleLead {
			continue
		}
		i := slices.IndexFunc(change, func(c Member) bool { return strings.EqualFold(c.Email, m.Email) })
		if i < 0 || change[i].Role == RoleLead {
			return nil
		}
		last = m.Email
	}
	if last == "" || slices.ContainsFunc(change, func(c Member) bool { return c.Email != "" && c.Role == RoleLead }) {
		return nil
	}
	return LastLead(last, a.project.Name)
}

// LastLead refuses a change that takes the last Lead a project names, email,
// off it. The store asks again in the transaction of the change: two Leads may
// leave at once.
func LastLead(email, name string) error {
	return refused(fmt.Sprintf("%s is the only Lead of %s; assign another Lead first", email, name))
}

// RemoveMember removes a person or persona from the project's own team. A Lead
// removes anyone, and everyone takes off their own line (#3316).
func (s *Service) RemoveMember(ctx context.Context, actor Actor, id, email, persona string) error {
	need := RoleLead
	if persona == "" && email != "" && strings.EqualFold(strings.TrimSpace(email), actor.Email) {
		need = RoleViewer
	}
	a, err := s.need(ctx, actor, id, need, "managing the team")
	if err != nil {
		return err
	}
	if email != "" {
		if err := keepsALead(a, []Member{{Email: strings.TrimSpace(email)}}); err != nil {
			return err
		}
	}
	ok, err := s.Repo.RemoveMember(ctx, id, email, persona, actor.Email)
	if err != nil {
		return err
	}
	if !ok {
		return refused(fmt.Sprintf("%s is not on %s's own team; a member it inherits is removed from the parent project", email+persona, a.project.Name))
	}
	s.record(ctx, actor, "remove_member", id, map[string]any{"member": email + persona})
	return nil
}

// Link links an item the actor may open to the project.
func (s *Service) Link(ctx context.Context, actor Actor, id, kind, itemID string) error {
	_, err := s.linkOne(ctx, actor, id, kind, itemID)
	return err
}

// linkOne links one item, named in any form its kind takes, and returns
// the id it is linked under.
func (s *Service) linkOne(ctx context.Context, actor Actor, id, kind, item string) (string, error) {
	if !ValidKind(kind) {
		return "", refused("kind is one of " + strings.Join(Kinds, ", "))
	}
	if _, err := s.need(ctx, actor, id, RoleMember, "linking an item"); err != nil {
		return "", err
	}
	if err := adminNamed(actor, kind); err != nil {
		return "", err
	}
	if adminLinked(kind) && !actor.Admin {
		return "", notAllowed("only an administrator links a " + strings.ReplaceAll(kind, "_", " "))
	}
	itemID, err := s.itemID(ctx, actor, kind, item)
	if err != nil {
		return "", err
	}
	if !s.canOpen(ctx, actor, kind, itemID) {
		return "", refused(fmt.Sprintf("no %s %q that you can open", strings.ReplaceAll(kind, "_", " "), itemID))
	}
	if err := s.Repo.AddLink(ctx, Link{ProjectID: id, Kind: kind, ItemID: itemID, LinkedBy: actor.Email}); err != nil {
		return "", err
	}
	s.record(ctx, actor, "link", id, map[string]any{"kind": kind, "item": itemID})
	return itemID, nil
}

// MayLink reports whether actor may link the item now: it is one they can open,
// of a kind they link. Their role on a project is asked for besides (Open).
func (s *Service) MayLink(ctx context.Context, actor Actor, kind, itemID string) bool {
	return (actor.Admin || !adminLinked(kind)) && s.canOpen(ctx, actor, kind, itemID)
}

func (s *Service) canOpen(ctx context.Context, actor Actor, kind, itemID string) bool {
	if itemID == "" || s.Items == nil {
		return false
	}
	got, err := s.Items.Resolve(ctx, actor, kind, []string{itemID})
	if err != nil {
		return false
	}
	_, ok := got[itemID]
	return ok
}

// Unlink removes an item from the project.
func (s *Service) Unlink(ctx context.Context, actor Actor, id, kind, itemID string) error {
	_, err := s.unlinkOne(ctx, actor, id, kind, itemID)
	return err
}

// unlinkOne unlinks one item, named by the id it is linked under or, when
// no link has that id, in any other form its kind takes, and returns the
// id it was linked under.
func (s *Service) unlinkOne(ctx context.Context, actor Actor, id, kind, item string) (string, error) {
	a, err := s.need(ctx, actor, id, RoleMember, "unlinking an item")
	if err != nil {
		return "", err
	}
	if err := adminNamed(actor, kind); err != nil {
		return "", err
	}
	itemID := strings.TrimSpace(item)
	if err := s.mayUnlink(ctx, a, actor, kind, itemID); err != nil {
		return "", err
	}
	ok, err := s.Repo.RemoveLink(ctx, Link{ProjectID: id, Kind: kind, ItemID: itemID}, actor.Email)
	if err == nil && !ok {
		if other, lerr := s.itemID(ctx, actor, kind, item); lerr == nil && other != itemID {
			itemID = other
			ok, err = s.Repo.RemoveLink(ctx, Link{ProjectID: id, Kind: kind, ItemID: itemID}, actor.Email)
		}
	}
	if err != nil {
		return "", err
	}
	if !ok {
		return "", refused(fmt.Sprintf("%s %q is not linked to this project", kind, item))
	}
	s.record(ctx, actor, "unlink", id, map[string]any{"kind": kind, "item": itemID})
	if s.Unlinked != nil {
		s.Unlinked(ctx, actor, id, []Link{{ProjectID: id, Kind: kind, ItemID: itemID}})
	}
	return itemID, nil
}

// TakesOut reports whether somebody with role, or an administrator, takes items
// of kind out of a project: a page that is kept elsewhere a Lead, who decides
// which of them the project shows (#3323), a webhook source or a secret an
// administrator, who alone adds them (#3326), anything else a Member too.
func TakesOut(role string, admin bool, kind string) bool {
	switch {
	case admin:
		return true
	case adminLinked(kind):
		return false
	case kind == KindKnowledgePage:
		return AtLeast(role, RoleLead)
	}
	return AtLeast(role, RoleMember)
}

// mayUnlink refuses a kind that actor does not take out of the project. Whoever
// added a page takes that back for as long as an undo lasts.
func (s *Service) mayUnlink(ctx context.Context, a *access, actor Actor, kind, itemID string) error {
	if TakesOut(a.role, a.admin, kind) {
		return nil
	}
	if kind != KindKnowledgePage {
		return notAllowed("only an administrator takes a " + strings.ReplaceAll(kind, "_", " ") + " out of a project")
	}
	links, err := s.Repo.Links(ctx, []string{a.project.ID})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(links, func(l Link) bool {
		return l.Kind == kind && l.ItemID == itemID && actor.Email != "" && strings.EqualFold(l.LinkedBy, actor.Email) && time.Since(l.LinkedAt) < undo.Window
	}) {
		return nil
	}
	return notAllowed("only a Lead takes a page from Knowledge out of the project")
}

// maxLabelChars is the longest text of one side of a relation.
const maxLabelChars = 100

// Relate relates two projects the actor sees, Member or Lead on the first, A.
// Label is what A reads, and LabelOther what B does; empty is the same words on
// both (#3328).
func (s *Service) Relate(ctx context.Context, actor Actor, r Relation) error {
	r.Label, r.LabelOther, r.CreatedBy = strings.TrimSpace(r.Label), strings.TrimSpace(r.LabelOther), actor.Email
	if utf8.RuneCountInString(r.Label) > maxLabelChars || utf8.RuneCountInString(r.LabelOther) > maxLabelChars {
		return refused(fmt.Sprintf("the description of a relation can have up to %d characters", maxLabelChars))
	}
	if r.A == r.B {
		return refused("a project cannot be related to itself")
	}
	if _, err := s.need(ctx, actor, r.A, RoleMember, "relating projects"); err != nil {
		return err
	}
	if _, err := s.seen(ctx, actor, r.B); err != nil {
		return err
	}
	if err := s.Repo.Relate(ctx, r); err != nil {
		return err
	}
	s.record(ctx, actor, "relate", r.A, map[string]any{"related": r.B, "label": r.Label})
	return nil
}

// Unrelate removes a relation.
func (s *Service) Unrelate(ctx context.Context, actor Actor, id, other string) error {
	if _, err := s.need(ctx, actor, id, RoleMember, "relating projects"); err != nil {
		return err
	}
	if err := s.Repo.Unrelate(ctx, id, other, actor.Email); err != nil {
		return err
	}
	s.record(ctx, actor, "unrelate", id, map[string]any{"related": other})
	return nil
}

// ProjectsOf is the projects an item is linked to that actor sees.
func (s *Service) ProjectsOf(ctx context.Context, actor Actor, kind, itemID string) ([]Summary, error) {
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	ids, err := s.Repo.ProjectsOf(ctx, kind, itemID)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, id := range ids {
		a, err := s.seen(ctx, actor, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Summary{Project: *a.project, Role: a.role})
	}
	return out, nil
}

// maxItemsAsked is the most items one ItemsProjects call reads.
const maxItemsAsked = 500

// ItemsProjects is, for each of several items of one kind, the projects it is
// linked to that actor sees (#2990): the tags a list's rows carry. A project
// the reader is not on is left out, never named.
func (s *Service) ItemsProjects(ctx context.Context, actor Actor, kind string, itemIDs []string) (map[string][]Ref, error) {
	if !ValidKind(kind) {
		return nil, refused("kind is one of " + strings.Join(Kinds, ", "))
	}
	if err := adminNamed(actor, kind); err != nil {
		return nil, err
	}
	if len(itemIDs) > maxItemsAsked {
		return nil, refused(fmt.Sprintf("at most %d items at once", maxItemsAsked))
	}
	links, err := s.Repo.ProjectsOfItems(ctx, kind, itemIDs)
	if err != nil {
		return nil, err
	}
	opened := map[string]*Ref{}
	ref := func(id string) *Ref {
		r, seen := opened[id]
		if !seen {
			if a, err := s.seen(ctx, actor, id); err == nil {
				r = &Ref{ID: id, Name: a.project.Name, Status: a.project.Status}
			}
			opened[id] = r
		}
		return r
	}
	out := map[string][]Ref{}
	for _, item := range itemIDs {
		refs := []Ref{}
		for _, id := range links[item] {
			if r := ref(id); r != nil {
				refs = append(refs, *r)
			}
		}
		out[item] = refs
	}
	return out, nil
}
