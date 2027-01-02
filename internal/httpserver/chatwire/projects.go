package chatwire

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// projects says who opens which project, by the rules of projects.
type projects struct {
	svc *project.Service
	// as is the person at an address by each set of roles they hold, as they would
	// be if they signed in now.
	as     func(ctx context.Context, email string) ([]project.Actor, error)
	reg    *persona.Registry
	portal func(roles []string) persona.PortalAccess
	admin  func(roles []string) bool
}

// Opens reports whether the person at an address opens the project now, and the
// portal's area that chats are in. General asks for that area alone.
func (p *projects) Opens(ctx context.Context, email, projectID string) (bool, error) {
	who, err := p.as(ctx, email)
	if err != nil {
		return false, fmt.Errorf("reading the roles of a person: %w", err)
	}
	for _, a := range who {
		if p.talks(a) && (projectID == chat.GeneralID || p.svc.Opens(ctx, a, projectID)) {
			return true, nil
		}
	}
	return false, nil
}

// talks reports whether chats are open to somebody at all: whom the portal shows
// Feedback, and nobody of an external persona.
func (p *projects) talks(a project.Actor) bool {
	opens := p.portal(a.Roles)
	return portalperm.ReadsThreads(opens, a.Admin) && !opens.External
}

// On is the projects whose team, or that of one above, the caller on ctx is on.
func (p *projects) On(ctx context.Context, email string) ([]string, error) {
	var personas []string
	if u := access.GetUser(ctx); u != nil {
		for _, held := range p.reg.HeldForRoles(u.Roles) {
			personas = append(personas, held.Name)
		}
	}
	on, err := p.svc.Reach(ctx, email, personas)
	if err != nil {
		return nil, fmt.Errorf("reading the projects of a person: %w", err)
	}
	return on.Read, nil
}

// Team is the lines of the team of a project and of those above it.
func (p *projects) Team(ctx context.Context, projectID string) ([]project.Member, error) {
	chain, err := p.svc.Repo.Chain(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("reading the projects above one: %w", err)
	}
	teams, err := p.svc.Repo.Members(ctx, chain)
	if err != nil {
		return nil, fmt.Errorf("reading the team of a project: %w", err)
	}
	var out []project.Member
	for _, id := range chain {
		out = append(out, teams[id]...)
	}
	return out, nil
}
