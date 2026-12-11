package project

import (
	"context"
	"errors"
	"slices"
)

// Standing is how one person stands on a project's team (#2910): their role
// by the nearest project in its chain naming them, whether that project
// names their address or a persona they hold, and whether it names their
// address as a Lead or Member, which is who a manage team grant on a site
// manages it through.
type Standing struct {
	Role      string
	ByEmail   bool
	ByPersona bool
	Manages   bool
}

// Standing is how a person stands on a project's team, read for a site's
// access check on a request, without a reader's check of its own. A person
// of an external persona is on no team in this layer, and a project that
// does not exist has no team.
func (s *Service) Standing(ctx context.Context, projectID, email string, personas []string, external bool) (Standing, error) {
	if external || (email == "" && len(personas) == 0) {
		return Standing{}, nil
	}
	chain, err := s.Repo.Chain(ctx, projectID)
	if errors.Is(err, ErrNotFound) {
		return Standing{}, nil
	}
	if err != nil {
		return Standing{}, err //nolint:wrapcheck // the store says what failed
	}
	members, err := s.Repo.Members(ctx, chain)
	if err != nil {
		return Standing{}, err //nolint:wrapcheck // the store says what failed
	}
	actor := Actor{Email: email, Personas: personas}
	for _, id := range chain {
		if st := standingIn(actor, members[id]); st.Role != "" {
			return st, nil
		}
	}
	return Standing{}, nil
}

// standingIn is how actor stands by one project's own entries: the zero
// Standing when none names them.
func standingIn(actor Actor, members []Member) Standing {
	var st Standing
	for _, m := range members {
		if !names(actor, m) {
			continue
		}
		if rank(m.Role) > rank(st.Role) {
			st.Role = m.Role
		}
		if m.Email == "" {
			st.ByPersona = true
			continue
		}
		st.ByEmail = true
		st.Manages = st.Manages || AtLeast(m.Role, RoleMember)
	}
	return st
}

// LinkedProject is the name of a project actor sees that links an item, and
// false when they do not see it or it does not link the item.
func (s *Service) LinkedProject(ctx context.Context, actor Actor, projectID, kind, itemID string) (string, bool) {
	a, err := s.open(ctx, actor, projectID)
	if err != nil {
		return "", false
	}
	links, err := s.Repo.Links(ctx, []string{projectID})
	if err != nil {
		return "", false
	}
	if !slices.ContainsFunc(links, func(l Link) bool { return l.Kind == kind && l.ItemID == itemID }) {
		return "", false
	}
	return a.project.Name, true
}

// Reach is who a project's team names, its own and inherited entries: the
// people by address and the personas.
type Reach struct {
	People   []string `json:"people"`
	Personas []string `json:"personas"`
}

// ReachOf is who a project's team names, for a reader who sees the project;
// a reader who does not gets ErrNotFound.
func (s *Service) ReachOf(ctx context.Context, actor Actor, projectID string) (Reach, error) {
	a, err := s.open(ctx, actor, projectID)
	if err != nil {
		return Reach{}, err
	}
	return reachOf(a), nil
}

// CountReach is how many people and personas a project's team names, for a
// reader who may not see the project, which tells them nothing else.
func (s *Service) CountReach(ctx context.Context, projectID string) (people, personas int, err error) {
	a, err := s.open(ctx, Actor{Admin: true}, projectID)
	if err != nil {
		return 0, 0, err
	}
	r := reachOf(a)
	return len(r.People), len(r.Personas), nil
}

func reachOf(a *access) Reach {
	t := team(a)
	r := Reach{People: []string{}, Personas: []string{}}
	add := func(m Member) {
		switch {
		case m.Email != "" && !slices.Contains(r.People, m.Email):
			r.People = append(r.People, m.Email)
		case m.Persona != "" && !slices.Contains(r.Personas, m.Persona):
			r.Personas = append(r.Personas, m.Persona)
		}
	}
	for _, m := range t.Own {
		add(m)
	}
	for _, m := range t.Inherited {
		add(m.Member)
	}
	return r
}

// Note records a change another layer made on account of a project, such as
// a grant to its team on a site, in the project's audit trail.
func (s *Service) Note(ctx context.Context, actor Actor, action, projectID string, detail map[string]any) {
	s.record(ctx, actor, action, projectID, detail)
}
