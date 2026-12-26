// Package siteopeners says who can open and change a site, and why (#3387,
// #3396): every grant with what it gives, every reason one person has, and who
// would lose access with a grant. A test holds its answers against the check a
// visitor's request meets.
package siteopeners

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// The ways somebody has access.
const (
	Owner         = "owner"
	Administrator = "administrator"
	Someone       = "person"
	Persona       = "persona"
	Team          = "team"
	Organization  = "organization"
)

// Reason is one way somebody has access.
type Reason struct {
	Kind string `json:"kind" enums:"owner,administrator,person,persona,team,organization" example:"team"`
	// Level is what it gives: manage, in every environment, or view, in
	// Environments.
	Level        string   `json:"level" example:"view"`
	Environments []string `json:"environments" example:"dev"`
	Persona      string   `json:"persona,omitempty"`
	// ProjectID is the team's project, which is how its access is changed or
	// taken away. ProjectName is its name and Role the person's on the team,
	// both empty for a project the reader cannot open.
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty" example:"Spring sale"`
	Role        string `json:"role,omitempty" example:"lead"`

	key string
}

// Entry is a line of who has access.
type Entry struct {
	Reason
	Email string `json:"email,omitempty" example:"sam@example.com"`
	// People is how many people a persona, a team or the organization has now.
	People    int        `json:"people,omitempty" example:"14"`
	GrantedBy string     `json:"granted_by,omitempty"`
	GrantedAt *time.Time `json:"granted_at,omitempty"`
	// NotSignedIn, External and Closed are said of a person.
	NotSignedIn bool `json:"not_signed_in,omitempty"`
	External    bool `json:"external,omitempty"`
	Closed      bool `json:"closed,omitempty"`
	// Also are the other ways a person has access.
	Also []Reason `json:"also,omitempty"`

	name string
}

// Name is the person's, for a search.
func (e *Entry) Name() string { return e.name }

// Person is what one person can do, and why.
type Person struct {
	Email string `json:"email" example:"sam@example.com"`
	// Level is manage, view, or empty for no access.
	Level        string   `json:"level" example:"manage"`
	Environments []string `json:"environments" example:"dev,prod"`
	Reasons      []Reason `json:"reasons"`
	NotSignedIn  bool     `json:"not_signed_in,omitempty"`
	External     bool     `json:"external,omitempty"`
	Closed       bool     `json:"closed,omitempty"`
}

// Loss is what taking one grant away would do.
type Loss struct {
	Environments []string `json:"environments" example:"dev"`
	// Lose is how many people could then no longer open one of them, and Keep
	// how many have access another way.
	Lose int `json:"lose" example:"11"`
	Keep int `json:"keep" example:"3"`
	// Reasons are the other ways, for a grant to one person.
	Reasons []Reason `json:"reasons,omitempty"`
}

// Teams are the grants to teams, and how people stand on them.
type Teams interface {
	List(ctx context.Context, actor sitesvc.Actor, ref string) ([]siteteam.Grant, error)
	Stands(ctx context.Context, projectID string) (func(email string, personas []string, external bool) teamgrant.Standing, error)
}

// Store reads the grants to people and personas.
type Store interface {
	Grants(ctx context.Context, siteID string) ([]site.Grant, error)
}

// Service reads who has access.
type Service struct {
	Store  Store
	Teams  Teams
	People roster.Read
	// Admin reports whether a persona administers the platform.
	Admin func(persona string) bool
}

type team struct {
	siteteam.Grant
	stands func(email string, personas []string, external bool) teamgrant.Standing
}

// Audience is who has access to one site, as one reader may know it.
type Audience struct {
	st     *site.Site
	grants []site.Grant
	teams  []team
	people map[string]roster.Person
	admin  func(persona string) bool
}

// Of reads who has access to st, for someone who manages it.
func (s *Service) Of(ctx context.Context, actor sitesvc.Actor, st *site.Site) (*Audience, error) {
	a := &Audience{st: st, admin: s.Admin, people: map[string]roster.Person{}}
	var err error
	if a.grants, err = s.Store.Grants(ctx, st.ID); err != nil {
		return nil, err
	}
	teams, err := s.Teams.List(ctx, actor, st.ID)
	if err != nil {
		return nil, err
	}
	for _, g := range teams {
		stands, err := s.Teams.Stands(ctx, g.ProjectID)
		if err != nil {
			return nil, fmt.Errorf("reading a team: %w", err)
		}
		a.teams = append(a.teams, team{Grant: g, stands: stands})
	}
	people, err := s.People(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading people: %w", err)
	}
	for _, p := range people {
		p.Email = site.NormalizeEmail(p.Email)
		a.people[p.Email] = p
	}
	return a, nil
}

func (a *Audience) all() []string {
	out := make([]string, 0, len(a.st.Environments))
	for i := range a.st.Environments {
		out = append(out, a.st.Environments[i].Name)
	}
	return out
}

func (a *Audience) opened(opens func(env string) bool) []string {
	return slices.DeleteFunc(a.all(), func(env string) bool { return !opens(env) })
}

func (a *Audience) internal() []string {
	return a.opened(func(env string) bool { return a.st.Environment(env).InternalView })
}

// reasons are the ways a person has access, without the grant skipped.
func (a *Audience) reasons(p roster.Person, skip string) []Reason {
	var out []Reason
	add := func(r Reason) { out = append(out, r) }
	if p.Email == site.NormalizeEmail(a.st.OwnerEmail) {
		add(Reason{Kind: Owner, Level: site.LevelManage, Environments: a.all(), key: Owner})
	}
	if !p.Out && slices.ContainsFunc(p.Personas, a.admin) {
		add(Reason{Kind: Administrator, Level: site.LevelManage, Environments: a.all(), key: Administrator})
	}
	for i := range a.grants {
		g := &a.grants[i]
		if reaches(g, p) {
			add(a.granted(g, p.Out))
		}
	}
	for i := range a.teams {
		add(a.throughTeam(&a.teams[i], p))
	}
	if !p.Out && len(p.Personas) > 0 {
		add(Reason{Kind: Organization, Level: site.LevelView, Environments: a.internal(), key: Organization})
	}
	return slices.DeleteFunc(out, func(r Reason) bool { return len(r.Environments) == 0 || r.key == skip })
}

func reaches(g *site.Grant, p roster.Person) bool {
	if g.Email != "" {
		return g.Email == p.Email
	}
	return slices.Contains(p.Personas, g.Persona)
}

// throughTeam is the access a person has as one of a project's team.
func (a *Audience) throughTeam(t *team, p roster.Person) Reason {
	stand := t.stands(p.Email, p.Personas, p.Out)
	if !stand.ByEmail && !stand.ByPersona {
		return Reason{} // opens nothing
	}
	r := a.byTeam(t)
	if t.ProjectName != "" {
		r.Role = stand.Role
	}
	if !stand.Manages {
		r.Level = site.LevelView
	}
	return r
}

// granted is a grant to a person or a persona. Somebody of another
// organization manages nothing.
func (a *Audience) granted(g *site.Grant, outside bool) Reason {
	r := Reason{Kind: Someone, Level: g.Level, Environments: a.opened(g.Opens), key: Someone + g.Email}
	if g.Persona != "" {
		r.Kind, r.Persona, r.key = Persona, g.Persona, Persona+g.Persona
	}
	if outside {
		r.Level = site.LevelView
	}
	return r
}

func (a *Audience) byTeam(t *team) Reason {
	return Reason{Kind: Team, Level: t.Level, Environments: a.opened(t.Opens), ProjectID: t.ProjectID, ProjectName: t.ProjectName, key: Team + t.ProjectID}
}

func opensAll(reasons []Reason) []string {
	out := []string{}
	for _, r := range reasons {
		for _, env := range r.Environments {
			if !slices.Contains(out, env) {
				out = append(out, env)
			}
		}
	}
	return out
}

func (a *Audience) known(email string) (roster.Person, bool) {
	p, ok := a.people[email]
	p.Email = email
	return p, ok
}

// Person is what the person at an address can do. Someone without access any
// more has none, whatever they were given.
func (a *Audience) Person(email string) Person {
	email = site.NormalizeEmail(email)
	p, signedIn := a.known(email)
	out := Person{Email: email, NotSignedIn: !signedIn, Closed: p.Closed, External: p.Out && !p.Closed, Reasons: []Reason{}, Environments: []string{}}
	if p.Closed {
		return out
	}
	out.Reasons = append(out.Reasons, a.reasons(p, "")...)
	have := opensAll(out.Reasons)
	out.Environments = slices.DeleteFunc(a.all(), func(env string) bool { return !slices.Contains(have, env) })
	if len(out.Environments) > 0 {
		out.Level = site.LevelView
	}
	if slices.ContainsFunc(out.Reasons, func(r Reason) bool { return r.Level == site.LevelManage }) {
		out.Level = site.LevelManage
	}
	return out
}

// Entries are who has access: the owner, then the people who manage the site,
// the organization, teams, personas and people.
func (a *Audience) Entries() []Entry {
	owner := a.entry(Reason{Kind: Owner, Level: site.LevelManage, Environments: a.all(), key: Owner}, site.NormalizeEmail(a.st.OwnerEmail))
	out := []Entry{owner}
	var personas, people []Entry
	for i := range a.grants {
		g := &a.grants[i]
		e := a.entry(a.granted(g, false), g.Email)
		e.GrantedBy, e.GrantedAt = g.GrantedBy, &g.CreatedAt
		switch {
		case g.Persona != "":
			e.People = a.count(func(p roster.Person) bool { return slices.Contains(p.Personas, g.Persona) })
			personas = append(personas, e)
		case g.Email == owner.Email:
		case g.Level == site.LevelManage:
			out = append(out, e)
		default:
			people = append(people, e)
		}
	}
	if envs := a.internal(); len(envs) > 0 {
		e := Entry{Kind: Organization, Level: site.LevelView, Environments: envs, key: Organization}
		e.People = a.count(func(p roster.Person) bool { return !p.Out && len(p.Personas) > 0 })
		out = append(out, e)
	}
	for i := range a.teams {
		t := &a.teams[i]
		e := Entry{Reason: a.byTeam(t), GrantedBy: t.GrantedBy, GrantedAt: &t.CreatedAt}
		e.People = len(a.on(t))
		out = append(out, e)
	}
	return append(append(out, personas...), people...)
}

func (a *Audience) entry(r Reason, email string) Entry {
	e := Entry{Reason: r, Email: email}
	if email == "" {
		return e
	}
	p, signedIn := a.known(email)
	e.name, e.NotSignedIn, e.Closed, e.External = p.Name, !signedIn, p.Closed, p.Out && !p.Closed
	if !p.Closed && r.Kind != Owner {
		e.Also = a.reasons(p, r.key)
	}
	return e
}

func (a *Audience) count(who func(roster.Person) bool) int {
	n := 0
	for _, p := range a.people {
		if !p.Closed && who(p) {
			n++
		}
	}
	return n
}

// Member is somebody on a team that has access.
type Member struct {
	Email string `json:"email" example:"sam@example.com"`
	Role  string `json:"role" example:"lead"`
}

// on is everyone on a team: the people it names, and those of its personas.
func (a *Audience) on(t *team) []Member {
	out := []Member{}
	add := func(p roster.Person) {
		if s := t.stands(p.Email, p.Personas, p.Out); s.Role != "" {
			out = append(out, Member{Email: p.Email, Role: s.Role})
		}
	}
	for _, p := range a.people {
		add(p)
	}
	for _, email := range t.People {
		if p, signedIn := a.known(site.NormalizeEmail(email)); !signedIn {
			add(p)
		}
	}
	slices.SortFunc(out, func(x, y Member) int { return strings.Compare(a.sortName(x.Email), a.sortName(y.Email)) })
	return out
}

func (a *Audience) sortName(email string) string {
	p, _ := a.known(email)
	return strings.ToLower(p.Name + " " + email)
}

// Members is everyone on the team of a project the reader can open.
func (a *Audience) Members(projectID string) ([]Member, bool) {
	for i := range a.teams {
		if t := &a.teams[i]; t.ProjectID == projectID && t.ProjectName != "" {
			return a.on(t), true
		}
	}
	return nil, false
}

// Without is what taking away one grant would do: to a person, a persona, the
// team of a project or the organization. It reports false for none such.
func (a *Audience) Without(kind, id string) (*Loss, bool) {
	key := kind + id
	if kind == Someone {
		key = kind + site.NormalizeEmail(id)
	}
	entries := a.Entries()
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.key == key && e.Kind != Owner })
	if i < 0 {
		return nil, false
	}
	e := entries[i]
	out := &Loss{Environments: e.Environments}
	if kind == Someone {
		out.Reasons = e.Also
		a.tally(out, e.Also)
		return out, true
	}
	for _, p := range a.people {
		if p.Closed || !slices.ContainsFunc(a.reasons(p, ""), func(r Reason) bool { return r.key == key }) {
			continue
		}
		a.tally(out, a.reasons(p, key))
	}
	return out, true
}

func (*Audience) tally(l *Loss, left []Reason) {
	have := opensAll(left)
	if slices.ContainsFunc(l.Environments, func(env string) bool { return !slices.Contains(have, env) }) {
		l.Lose++
		return
	}
	l.Keep++
}
