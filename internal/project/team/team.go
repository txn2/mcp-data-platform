// Package team is a project's team as its page shows it (#3327): every line
// with its name and how many people it brings, the role that counts for each
// person where several lines name them, and what a change would do before it is
// made. Who counts as what is project.RoleIn, the rule that opens a project.
package team

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/roster"
)

// maxNamed is the most people one answer names; how many there are is always
// said.
const maxNamed = 200

// Projects is what the package reads of projects.
type Projects interface {
	Open(ctx context.Context, actor project.Actor, id, role, what string) (*project.Opened, error)
	CheckMove(ctx context.Context, actor project.Actor, id, to string) error
}

// Service answers the team page.
type Service struct {
	Projects Projects
	People   roster.Read
	// Persona reports whether a persona is named so; nil checks nothing.
	Persona func(name string) (exists, external bool)
}

// Counted is the role a person has on a project and the line it comes from.
type Counted struct {
	// Role is lead, member or viewer, "" for none.
	Role string `json:"role" example:"member"`
	// Persona is the persona the line names, "" when it names the person.
	Persona string `json:"persona,omitempty" example:"web-team"`
	// ProjectID and ProjectName are the project above the line stands on, ""
	// for the project itself. HiddenAbove is one the reader cannot open.
	ProjectID   string `json:"project_id,omitempty"`
	ProjectName string `json:"project_name,omitempty" example:"Store openings"`
	HiddenAbove bool   `json:"hidden_above,omitempty"`
}

// Line is a person or a persona on a team.
type Line struct {
	Email   string    `json:"email,omitempty" example:"sam@example.com"`
	Persona string    `json:"persona,omitempty" example:"web-team"`
	Name    string    `json:"name,omitempty" example:"Sam Ortiz"`
	Role    string    `json:"role" example:"member"`
	AddedBy string    `json:"added_by"`
	AddedAt time.Time `json:"added_at"`
	// People is how many people a persona brings now.
	People int `json:"people,omitempty" example:"14"`
	// UnknownPersona is a persona that no longer exists: the line gives nobody
	// access.
	UnknownPersona bool `json:"unknown_persona,omitempty"`
	// NeverSignedIn is a person the directory does not know yet.
	NeverSignedIn bool `json:"never_signed_in,omitempty"`
	// Counts is the role that counts for the person here, set where it is not
	// this line's own.
	Counts *Counted `json:"counts,omitempty"`
}

// Above is the team of a project above this one.
type Above struct {
	ID string `json:"id,omitempty"`
	// Name is "" with open false for a project the reader cannot open.
	Name  string `json:"name,omitempty" example:"Store openings"`
	Open  bool   `json:"open"`
	Lines []Line `json:"lines"`
}

// You is how the reader stands on the project.
type You struct {
	Counted
	// Named is a line of this project naming the reader, which they can take
	// off themselves; OnlyLead is why they cannot.
	Named    bool `json:"named"`
	OnlyLead bool `json:"only_lead,omitempty"`
}

// View is the team page.
type View struct {
	Own []Line `json:"own"`
	// Above are the teams above, the nearest first.
	Above []Above `json:"above"`
	// People is how many people can open the project through all of them.
	People int `json:"people" example:"14"`
	You    You `json:"you"`
}

// opened is a project with the people behind its teams.
type opened struct {
	*project.Opened
	people *roster.Roster
	// names are the projects of the chain the reader opens.
	names map[string]string
}

func (s *Service) open(ctx context.Context, actor project.Actor, id, role, what string) (*opened, error) {
	o, err := s.names(ctx, actor, id, role, what)
	if err != nil {
		return nil, err
	}
	list, err := s.People(ctx)
	if err != nil {
		return nil, err
	}
	o.people = roster.Of(list)
	return o, nil
}

// names is a project with the projects above it that the reader opens.
func (s *Service) names(ctx context.Context, actor project.Actor, id, role, what string) (*opened, error) {
	p, err := s.Projects.Open(ctx, actor, id, role, what)
	if err != nil {
		return nil, err
	}
	o := &opened{Opened: p, names: map[string]string{id: p.Project.Name}}
	for _, up := range p.Chain[1:] {
		got, err := s.Projects.Open(ctx, actor, up, project.RoleViewer, "")
		if errors.Is(err, project.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		o.names[up] = got.Project.Name
	}
	return o, nil
}

// Of is the team of a project for its reader.
func (s *Service) Of(ctx context.Context, actor project.Actor, id string) (*View, error) {
	o, err := s.open(ctx, actor, id, project.RoleViewer, "")
	if err != nil {
		return nil, err
	}
	out := &View{Own: s.lines(o, id), Above: []Above{}}
	for _, up := range o.Chain[1:] {
		name, open := o.names[up]
		a := Above{Name: name, Open: open, Lines: s.lines(o, up)}
		if open {
			a.ID = up
		}
		if len(a.Lines) > 0 {
			out.Above = append(out.Above, a)
		}
	}
	out.People = len(o.people.On(o.lines()))
	out.You = o.you(actor)
	return out, nil
}

// You is how actor stands on a project they open.
func (s *Service) You(ctx context.Context, actor project.Actor, id string) (*You, error) {
	o, err := s.names(ctx, actor, id, project.RoleViewer, "")
	if err != nil {
		return nil, err
	}
	you := o.you(actor)
	return &you, nil
}

// lines are everyone every team of the chain names.
func (o *opened) lines() []project.Member {
	out := []project.Member{}
	for _, id := range o.Chain {
		out = append(out, o.Members[id]...)
	}
	return out
}

// lines are the lines of one project's own team.
func (s *Service) lines(o *opened, id string) []Line {
	out := make([]Line, 0, len(o.Members[id]))
	for _, m := range o.Members[id] {
		l := Line{Email: m.Email, Persona: m.Persona, Role: m.Role, AddedBy: m.AddedBy, AddedAt: m.AddedAt}
		if m.Persona != "" {
			l.People = len(o.people.Behind(m.Persona))
			if s.Persona != nil {
				exists, _ := s.Persona(m.Persona)
				l.UnknownPersona = !exists
			}
			out = append(out, l)
			continue
		}
		p, known := o.people.Known(m.Email)
		l.Name, l.NeverSignedIn = p.Name, !known
		if c, line := o.counted(p); line == nil || line.ProjectID != id || line.Email == "" {
			l.Counts = &c
		}
		out = append(out, l)
	}
	return out
}

// counted is the role p has on the project and the line that gives it: the
// nearest project naming them decides, and there the strongest line, their own
// before a persona's.
func (o *opened) counted(p roster.Person) (Counted, *project.Member) {
	return countedIn(p, o.Chain, o.Members, o.names)
}

func countedIn(p roster.Person, chain []string, members map[string][]project.Member, names map[string]string) (Counted, *project.Member) {
	actor := project.Actor{Email: p.Email, Personas: p.Personas}
	if p.Out {
		return Counted{}, nil
	}
	for i, id := range chain {
		role := project.RoleIn(actor, []string{id}, members)
		if role == "" {
			continue
		}
		at := lineOf(actor, role, members[id])
		c := Counted{Role: role, Persona: at.Persona}
		if i > 0 {
			name, open := names[id]
			c.ProjectName, c.HiddenAbove = name, !open
			if open {
				c.ProjectID = id
			}
		}
		return c, at
	}
	return Counted{}, nil
}

// lineOf is the line of a team that gives actor role.
func lineOf(actor project.Actor, role string, members []project.Member) *project.Member {
	var by *project.Member
	for i := range members {
		m := &members[i]
		if m.Role != role || project.RoleIn(actor, []string{m.ProjectID}, map[string][]project.Member{m.ProjectID: {*m}}) == "" {
			continue
		}
		if m.Email != "" {
			return m
		}
		if by == nil {
			by = m
		}
	}
	if by == nil {
		return &project.Member{}
	}
	return by
}

func (o *opened) you(actor project.Actor) You {
	c, _ := o.counted(roster.Person{Email: actor.Email, Personas: actor.Personas, Out: actor.External})
	out := You{Counted: c}
	leads := 0
	for _, m := range o.Members[o.Project.ID] {
		if m.Email == "" {
			continue
		}
		mine := strings.EqualFold(m.Email, actor.Email)
		out.Named = out.Named || mine
		if m.Role == project.RoleLead {
			leads++
			out.OnlyLead = out.OnlyLead || mine
		}
	}
	out.OnlyLead = out.OnlyLead && leads == 1
	return out
}

// People are people of a project, and how many there are.
type People struct {
	People []Named `json:"people"`
	Total  int     `json:"total" example:"31"`
}

// Named is a person on a project.
type Named struct {
	Email string `json:"email" example:"sam@example.com"`
	Name  string `json:"name,omitempty" example:"Sam Ortiz"`
	Role  string `json:"role,omitempty" example:"member"`
}

// On are the people who can open a project, for a reader who can: with a
// persona, those it brings, and with q those whose name or address holds it.
// They are who work can be given to.
func (s *Service) On(ctx context.Context, actor project.Actor, id, persona, q string) (*People, error) {
	o, err := s.open(ctx, actor, id, project.RoleViewer, "")
	if err != nil {
		return nil, err
	}
	lines := o.lines()
	if persona != "" {
		lines = slices.DeleteFunc(lines, func(m project.Member) bool { return m.Persona != persona })
	}
	out := &People{People: []Named{}}
	q = strings.ToLower(strings.TrimSpace(q))
	for _, p := range o.people.On(lines) {
		if q != "" && !strings.Contains(strings.ToLower(p.Name+"\n"+p.Email), q) {
			continue
		}
		out.Total++
		if len(out.People) < maxNamed {
			c, _ := o.counted(p)
			out.People = append(out.People, Named{Email: p.Email, Name: p.Name, Role: c.Role})
		}
	}
	return out, nil
}

// everyone are the people two sets of lines could name.
func (o *opened) everyone(lines ...[]project.Member) []roster.Person {
	return o.people.On(slices.Concat(lines...))
}

func rank(role string) int {
	return slices.Index([]string{"", project.RoleViewer, project.RoleMember, project.RoleLead}, role)
}

// Shift is a person whose role a change would alter.
type Shift struct {
	Email string  `json:"email" example:"sam@example.com"`
	Name  string  `json:"name,omitempty" example:"Sam Ortiz"`
	Now   Counted `json:"now"`
	Then  Counted `json:"then"`
	// Less is one who could do less than now.
	Less bool `json:"less,omitempty"`
}

// Effect is what a change to a team would do.
type Effect struct {
	// Shifts are the people on the project whose role would be another one,
	// those who could do less first; Total is how many there are. People who
	// would be new are counted in Adds and not named: who is in a persona is
	// for its administrator to say until the persona is on the team.
	Shifts []Shift `json:"shifts"`
	Total  int     `json:"total" example:"3"`
	// Adds is how many people would get in who cannot now, and Drops how many
	// would no longer.
	Adds  int `json:"adds" example:"31"`
	Drops int `json:"drops" example:"0"`
	// You is the reader's own role now and then, set when it changes.
	You *Shift `json:"you,omitempty"`
	// People is how many people could open the project then.
	People int `json:"people" example:"45"`
}

// effect compares who can do what before and after.
func (o *opened) effect(actor project.Actor, chain []string, members map[string][]project.Member, names map[string]string) *Effect {
	after := []project.Member{}
	for _, id := range chain {
		after = append(after, members[id]...)
	}
	out := &Effect{Shifts: []Shift{}}
	me := roster.Person{Email: strings.ToLower(actor.Email), Personas: actor.Personas, Out: actor.External}
	for _, p := range o.everyone(o.lines(), after) {
		if p.Email == me.Email {
			p.Personas = me.Personas
		}
		now, _ := o.counted(p)
		then, _ := countedIn(p, chain, members, names)
		if then.Role != "" {
			out.People++
		}
		if now.Role == then.Role {
			continue
		}
		shift := Shift{Email: p.Email, Name: p.Name, Now: now, Then: then, Less: rank(then.Role) < rank(now.Role)}
		if p.Email == me.Email {
			out.You = &shift
		}
		out.add(shift)
	}
	slices.SortStableFunc(out.Shifts, lessFirst)
	out.Shifts = out.Shifts[:min(len(out.Shifts), maxNamed)]
	return out
}

// add counts a person whose role changes, and names one who has a role now.
func (e *Effect) add(s Shift) {
	if s.Now.Role == "" {
		e.Adds++
		return
	}
	if s.Then.Role == "" {
		e.Drops++
	}
	e.Total++
	e.Shifts = append(e.Shifts, s)
}

func lessFirst(a, b Shift) int {
	switch {
	case a.Less == b.Less:
		return 0
	case a.Less:
		return -1
	}
	return 1
}
