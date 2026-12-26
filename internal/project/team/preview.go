package team

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Change is a change to a project's own team: the lines set and the ones taken
// off.
type Change struct {
	Set    []project.MemberInput
	Remove []project.MemberInput
}

func same(m project.Member, in project.MemberInput) bool {
	return strings.EqualFold(m.Email, strings.TrimSpace(in.Email)) && m.Persona == strings.TrimSpace(in.Persona)
}

// Preview is what a change to a project's own team would do (#3327), for whoever
// may make it: a Lead, and everyone for taking off their own line. Nothing is
// changed.
func (s *Service) Preview(ctx context.Context, actor project.Actor, id string, c Change) (*Effect, error) {
	need := project.RoleLead
	if len(c.Set) == 0 && !slices.ContainsFunc(c.Remove, func(in project.MemberInput) bool {
		return !strings.EqualFold(in.Email, actor.Email) || in.Persona != ""
	}) {
		need = project.RoleViewer
	}
	o, err := s.open(ctx, actor, id, need, "managing the team")
	if err != nil {
		return nil, err
	}
	own := slices.Clone(o.Members[id])
	own = slices.DeleteFunc(own, func(m project.Member) bool {
		return slices.ContainsFunc(slices.Concat(c.Set, c.Remove), func(in project.MemberInput) bool { return same(m, in) })
	})
	for _, in := range c.Set {
		own = append(own, project.Member{ProjectID: id, Email: strings.ToLower(strings.TrimSpace(in.Email)), Persona: strings.TrimSpace(in.Persona), Role: in.Role})
	}
	then := maps.Clone(o.Members)
	then[id] = own
	return o.effect(actor, o.Chain, then, o.names), nil
}

// Move is what moving a project would do to who can open it (#3328).
type Move struct {
	Effect
	// In are the lines of the teams above the new place that would let people
	// in, with how many each would, and Out the ones of today's place that
	// would no longer.
	In  []Way `json:"in"`
	Out []Way `json:"out"`
	// OutHidden is a place today under a project the reader cannot open: some
	// people may lose access, and the reader cannot be told who.
	OutHidden bool `json:"out_hidden,omitempty"`
}

// Way is a person, or a persona, that a team above lets in.
type Way struct {
	Email   string `json:"email,omitempty" example:"alex@example.com"`
	Persona string `json:"persona,omitempty" example:"analyst"`
	Name    string `json:"name,omitempty" example:"Alex Rivera"`
	// People is how many of a persona's people the move changes this for.
	People int `json:"people,omitempty" example:"12"`
	// Project is the project whose team names them.
	Project string `json:"project" example:"Store openings"`
}

// PreviewMove is what putting a project under to, "" for on its own, would do.
// It is refused as the move itself would be, and changes nothing.
func (s *Service) PreviewMove(ctx context.Context, actor project.Actor, id, to string) (*Move, error) {
	if err := s.Projects.CheckMove(ctx, actor, id, to); err != nil {
		return nil, err
	}
	o, err := s.open(ctx, actor, id, project.RoleLead, "moving a project")
	if err != nil {
		return nil, err
	}
	now := branch{chain: o.Chain, members: o.Members, names: o.names}
	then := branch{chain: []string{id}, members: map[string][]project.Member{id: o.Members[id]}, names: map[string]string{id: o.Project.Name}}
	if to != "" {
		up, err := s.open(ctx, actor, to, project.RoleMember, "a project under "+to)
		if err != nil {
			return nil, err
		}
		then.chain = append(then.chain, up.Chain...)
		maps.Copy(then.members, up.Members)
		maps.Copy(then.names, up.names)
	}
	out := &Move{Effect: *o.effect(actor, then.chain, then.members, then.names)}
	out.In = o.ways(then, then, func(now, then string) bool { return now == "" && then != "" })
	out.Out = o.ways(now, then, func(now, then string) bool { return now != "" && then == "" })
	if out.OutHidden = now.hidesFrom(then); out.OutHidden {
		out.hide()
	}
	return out, nil
}

// branch is a project and the ones above it, with their teams, and the names
// of the ones the reader can open.
type branch struct {
	chain   []string
	members map[string][]project.Member
	names   map[string]string
}

// hidesFrom reports whether a project above that the reader cannot open is not
// above in then.
func (b branch) hidesFrom(then branch) bool {
	return slices.ContainsFunc(b.chain[1:], func(up string) bool {
		_, open := b.names[up]
		_, stays := then.members[up]
		return !open && !stays
	})
}

// hide leaves out who loses access through a project the reader cannot open.
func (m *Move) hide() {
	m.Shifts = slices.DeleteFunc(m.Shifts, func(s Shift) bool { return s.Now.HiddenAbove })
	m.Total, m.Drops = 0, 0
	for _, s := range m.Shifts {
		m.Total++
		if s.Then.Role == "" {
			m.Drops++
		}
	}
	m.People = 0
}

// ways are the lines of the projects above in b that change who gets in once
// the project stands in then, by what changed: the role now and then of each
// person behind them.
func (o *opened) ways(b, then branch, changed func(now, then string) bool) []Way {
	out := []Way{}
	for _, id := range b.chain[1:] {
		name, open := b.names[id]
		if !open {
			continue
		}
		for _, m := range b.members[id] {
			n := o.changedBy(m, then, changed)
			if n == 0 {
				continue
			}
			w := Way{Email: m.Email, Persona: m.Persona, Project: name}
			if m.Email != "" {
				w.Name = o.people.Person(m.Email).Name
			} else {
				w.People = n
			}
			out = append(out, w)
		}
	}
	return out
}

// changedBy is how many people behind a line are changed so.
func (o *opened) changedBy(m project.Member, then branch, changed func(now, then string) bool) int {
	n := 0
	for _, p := range o.people.On([]project.Member{m}) {
		has, _ := o.counted(p)
		gets, _ := countedIn(p, then.chain, then.members, then.names)
		if changed(has.Role, gets.Role) {
			n++
		}
	}
	return n
}
