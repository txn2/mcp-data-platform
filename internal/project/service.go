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

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

const (
	// maxNameChars is the longest project name.
	maxNameChars = 120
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
	Update(ctx context.Context, p *Project, by string) error
	SetBrief(ctx context.Context, id, pageID string) error
	// SetPageArrangement records the order of the project's linked pages and
	// the one pinned to the top (#3145).
	SetPageArrangement(ctx context.Context, id string, order []string, pinned string) error
	Delete(ctx context.Context, id string) error
	HasChildren(ctx context.Context, id string) (bool, error)
	// Children is every project whose parent is one of ids, by name.
	Children(ctx context.Context, ids []string) ([]Project, error)
	Members(ctx context.Context, ids []string) (map[string][]Member, error)
	// SetMember stores m and answers the row's added_at: the time it was
	// first added, kept when only the role changes (#2973).
	SetMember(ctx context.Context, m Member) (time.Time, error)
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
	// Update writes the edit's body as the page's next version, made against
	// its base version: ErrPageMoved when the page was saved since (#3128).
	Update(ctx context.Context, projectID string, w PageWrite) error
}

// PageWrite is one write of a project page's next version (#3128): the page,
// its whole new body, the version it was made against and who made it.
type PageWrite struct {
	PageID string
	Body   string
	Base   int
	By     string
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

// open reads a project the actor sees, ErrNotFound when they do not.
func (s *Service) open(ctx context.Context, actor Actor, id string) (*access, error) {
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
	a := &access{project: p, chain: chain, members: members, role: effectiveRole(actor, chain, members), admin: actor.Admin}
	if !a.admin && a.role == "" {
		return nil, ErrNotFound
	}
	return a, nil
}

// Opens reports whether actor can open a project now: the decision every
// project read makes, for a person who is not the caller (#3259).
func (s *Service) Opens(ctx context.Context, actor Actor, id string) bool {
	_, err := s.open(ctx, actor, id)
	return err == nil
}

// need opens a project and refuses an actor below role.
func (s *Service) need(ctx context.Context, actor Actor, id, role, what string) (*access, error) {
	a, err := s.open(ctx, actor, id)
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

// Reach is the projects a person sees and the ones they write: Member or
// Lead. It is what a project's folder and pages are read and written by.
func (s *Service) Reach(ctx context.Context, email string, personas []string) (read, write []string, err error) {
	visible, err := s.Repo.Visible(ctx, email, personas)
	if err != nil {
		return nil, nil, err
	}
	roles, err := s.roles(ctx, Actor{Email: email, Personas: personas}, visible)
	if err != nil {
		return nil, nil, err
	}
	read, write = []string{}, []string{}
	for _, p := range visible {
		read = append(read, p.ID)
		if AtLeast(roles[p.ID], RoleMember) {
			write = append(write, p.ID)
		}
	}
	return read, write, nil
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
		out[p.ID] = effectiveRole(actor, chain, members)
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

// Create makes a project with the actor its first Lead, its brief page and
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
		if err := s.placeUnder(ctx, actor, in.Parent, 1); err != nil {
			return nil, err
		}
	}
	p := &Project{ID: NewID("prj_"), Name: name, Description: strings.TrimSpace(in.Description), Status: StatusActive, ParentID: in.Parent, CreatedBy: actor.Email, PageOrder: []string{}}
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
	if name == "" || len(name) > maxNameChars {
		return "", refused(fmt.Sprintf("a project's name is 1 to %d characters", maxNameChars))
	}
	return name, nil
}

// addBrief gives a new project its brief page. A project is made without
// one when the page cannot be written, and that is logged.
func (s *Service) addBrief(ctx context.Context, actor Actor, p *Project) {
	if s.Pages == nil {
		return
	}
	id, err := s.Pages.Create(ctx, p.ID, PageInput{Title: "Brief", Body: briefTemplate}, actor.Email)
	if err == nil {
		p.BriefPageID = id
		err = s.Repo.SetBrief(ctx, p.ID, id)
	}
	if err != nil {
		slog.WarnContext(ctx, "project made without its brief", "project", p.ID, "error", logsan.SanitizeForLog(err.Error())) // #nosec G706 -- structured slog call; error sanitized
	}
}

// briefTemplate is a new project's brief.
const briefTemplate = "**Goal.** What this project is for, and by when.\n\n**Who it is for.**\n\n**Where we are.**\n\n**Decisions.**\n"

// named refuses an actor who is not a named, internal person.
func named(actor Actor) error {
	if actor.Email == "" {
		return refused("a project is made by a signed-in person")
	}
	if actor.External {
		return notAllowed("people of an external persona do not work in projects yet")
	}
	return nil
}

// placeUnder checks a project of the given height may sit under parent: the
// actor is Member or Lead there, and the depth stays within MaxDepth.
func (s *Service) placeUnder(ctx context.Context, actor Actor, parent string, height int) error {
	a, err := s.need(ctx, actor, parent, RoleMember, "a project under "+parent)
	if err != nil {
		return err
	}
	if len(a.chain)+height > MaxDepth {
		return refused(fmt.Sprintf("projects go %d levels deep; under %s this would be level %d", MaxDepth, a.project.Name, len(a.chain)+height))
	}
	return nil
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
	p := *a.project
	if err := s.applyRecord(ctx, actor, &p, in); err != nil {
		return nil, err
	}
	attributes, err := s.plan(ctx, actor, id, in.Attributes)
	if err != nil {
		return nil, err
	}
	if in.record() {
		if err := s.Repo.Update(ctx, &p, actor.Email); err != nil {
			return nil, err
		}
		s.record(ctx, actor, "update", p.ID, map[string]any{keyName: p.Name, "status": p.Status, "parent": p.ParentID})
	}
	return &p, attributes.Write(ctx)
}

// applyRecord writes the patch's record fields onto p after checking them.
func (s *Service) applyRecord(ctx context.Context, actor Actor, p *Project, in Patch) error {
	if err := setRecordFields(p, in); err != nil {
		return err
	}
	if in.Parent != nil && *in.Parent != p.ParentID {
		return s.move(ctx, actor, p, *in.Parent)
	}
	return nil
}

// setRecordFields writes a patch's name, description and status onto p.
func setRecordFields(p *Project, in Patch) error {
	if in.Name != nil {
		name, err := projectName(*in.Name)
		if err != nil {
			return err
		}
		p.Name = name
	}
	if in.Description != nil {
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.Status != nil {
		if *in.Status != StatusActive && *in.Status != StatusArchived {
			return refused("status is active or archived")
		}
		p.Status = *in.Status
	}
	return nil
}

// move puts p under parent ("" for none), refusing a cycle and a depth past
// MaxDepth.
func (s *Service) move(ctx context.Context, actor Actor, p *Project, parent string) error {
	if parent != "" {
		chain, err := s.Repo.Chain(ctx, parent)
		if err != nil {
			return err
		}
		if slices.Contains(chain, p.ID) {
			return refused("a project cannot sit under itself or one of its own sub-projects")
		}
		height, err := s.Repo.Height(ctx, p.ID)
		if err != nil {
			return err
		}
		if err := s.placeUnder(ctx, actor, parent, height); err != nil {
			return err
		}
	}
	p.ParentID = parent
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
	if err := s.Repo.Delete(ctx, id); err != nil {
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

// SetMember adds a person or persona with a role, or changes their role.
func (s *Service) SetMember(ctx context.Context, actor Actor, id string, in MemberInput, external func(string) bool) (*Member, error) {
	a, err := s.need(ctx, actor, id, RoleLead, "managing the team")
	if err != nil {
		return nil, err
	}
	m, err := memberOf(id, in.Email, in.Persona, in.Role, actor.Email)
	if err != nil {
		return nil, err
	}
	if m.Email != "" && external != nil && external(m.Email) {
		return nil, refused(fmt.Sprintf("%s is a person of an external persona, who cannot be on a project's team yet", m.Email))
	}
	if err := s.checkPersona(m.Persona); err != nil {
		return nil, err
	}
	if m.Role != RoleLead && m.Email != "" {
		if err := lastLead(a, m.Email); err != nil {
			return nil, err
		}
	}
	added, err := s.Repo.SetMember(ctx, m)
	if err != nil {
		return nil, err
	}
	m.AddedAt = added
	s.record(ctx, actor, "set_member", id, map[string]any{"member": m.Email + m.Persona, "role": m.Role})
	return &m, nil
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
		return refused(fmt.Sprintf("%s is an external persona, whose people cannot be on a project's team yet", name))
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

// lastLead refuses taking the Lead role from the project's last named Lead.
func lastLead(a *access, email string) error {
	leads := 0
	isLead := false
	for _, m := range a.members[a.project.ID] {
		if m.Email != "" && m.Role == RoleLead {
			leads++
			if strings.EqualFold(m.Email, email) {
				isLead = true
			}
		}
	}
	if isLead && leads == 1 {
		return refused(fmt.Sprintf("%s is the last named Lead of %s; make someone else Lead first", email, a.project.Name))
	}
	return nil
}

// RemoveMember removes a person or persona from the project's own team.
func (s *Service) RemoveMember(ctx context.Context, actor Actor, id, email, persona string) error {
	a, err := s.need(ctx, actor, id, RoleLead, "managing the team")
	if err != nil {
		return err
	}
	if email != "" {
		if err := lastLead(a, email); err != nil {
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
	if _, err := s.need(ctx, actor, id, RoleMember, "unlinking an item"); err != nil {
		return "", err
	}
	if err := adminNamed(actor, kind); err != nil {
		return "", err
	}
	itemID := strings.TrimSpace(item)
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

// Relate relates two projects the actor sees, Member or Lead on the first.
func (s *Service) Relate(ctx context.Context, actor Actor, id, other, label string) error {
	if id == other {
		return refused("a project is not related to itself")
	}
	if _, err := s.need(ctx, actor, id, RoleMember, "relating projects"); err != nil {
		return err
	}
	if _, err := s.open(ctx, actor, other); err != nil {
		return err
	}
	if err := s.Repo.Relate(ctx, Relation{A: id, B: other, Label: strings.TrimSpace(label), CreatedBy: actor.Email}); err != nil {
		return err
	}
	s.record(ctx, actor, "relate", id, map[string]any{"related": other, "label": label})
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
		a, err := s.open(ctx, actor, id)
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
			if a, err := s.open(ctx, actor, id); err == nil {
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
