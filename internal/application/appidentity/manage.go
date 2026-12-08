package appidentity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// ErrNotAllowed is an actor who does not edit the application.
var ErrNotAllowed = errors.New("appidentity: only the application's owner or an administrator sets its identity provider")

// Applications finds an application by name or id.
type Applications interface {
	Find(ctx context.Context, ref string) (*application.Application, error)
}

// Approvals is the queue a provider on an environment people use waits on.
type Approvals interface {
	ApplicationIdentityApproved(ctx context.Context, appID, env, stamp string) bool
	SubmitApplicationIdentity(ctx context.Context, actor approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error)
}

// Manager sets, removes and reads application environments' providers and
// their sessions, for someone who edits the application.
type Manager struct {
	Apps      Applications
	Service   *Service
	Approvals Approvals
	// PersonaOf is the persona roles resolve to, which a stored secret's
	// allow_personas is checked against; nil is none.
	PersonaOf func(roles []string) string
}

// SetResult is what a set did: stored, or waiting on Approvals.
type SetResult struct {
	Provider *Provider         `json:"provider"`
	Status   string            `json:"status" example:"saved"`
	Approval *approval.Request `json:"approval,omitempty"`
}

// The statuses a set answers with.
const (
	StatusSaved            = "saved"
	StatusAwaitingApproval = "awaiting_approval"
)

// target is the application and environment an actor acts on.
func (m *Manager) target(ctx context.Context, actor application.Actor, ref, env string) (*application.Application, *application.Environment, error) {
	a, err := m.Apps.Find(ctx, ref)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // read by identity
	}
	if !a.MayEdit(actor) {
		return nil, nil, ErrNotAllowed
	}
	i := slices.IndexFunc(a.Environments, func(e application.Environment) bool { return e.Name == env })
	if i < 0 {
		return nil, nil, refused("application %q has no environment %q", a.Name, env)
	}
	return a, &a.Environments[i], nil
}

// Set names or changes env's provider. It checks that the provider answers
// and that the actor may use the stored secret; a change of who signs people
// in (issuer, client, secret, scopes) on an environment that requires
// approval, or by an agent outside dev, waits on Approvals until a person
// decides it.
func (m *Manager) Set(ctx context.Context, actor application.Actor, ref string, p Provider, reason string) (*SetResult, error) {
	a, env, err := m.target(ctx, actor, ref, p.Environment)
	if err != nil {
		return nil, err
	}
	p.ApplicationID, p.UpdatedBy = a.ID, actor.Email
	p.Normalize()
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if _, err := m.Service.keys.get(ctx, p.Issuer, true); err != nil {
		return nil, refused("issuer: %s", reachRefusal(err))
	}
	persona := ""
	if m.PersonaOf != nil {
		persona = m.PersonaOf(actor.Roles)
	}
	if _, err := m.Service.Secrets.UseValue(ctx, p.ClientSecret, SecretUse, persona, actor.Admin); err != nil {
		return nil, refused("client_secret: %s", err.Error())
	}
	if m.needsApproval(ctx, actor, a, env, &p) {
		req, err := m.Approvals.SubmitApplicationIdentity(ctx, approval.Actor{Email: actor.Email, Admin: actor.Admin, Persona: persona, Agent: actor.Agent},
			approval.SubmitApplicationIdentity{
				ApplicationID: a.ID, Application: a.Name, Environment: env.Name, Stamp: p.Stamp(),
				Rendering: p.Issuer + " as client " + p.ClientID, Reason: reason,
			})
		if err != nil {
			return nil, err //nolint:wrapcheck // the queue's refusal
		}
		return &SetResult{Provider: &p, Status: StatusAwaitingApproval, Approval: req}, nil
	}
	if err := m.Service.Store.PutProvider(ctx, &p); err != nil {
		return nil, err //nolint:wrapcheck // the store names it
	}
	return &SetResult{Provider: &p, Status: StatusSaved}, nil
}

// needsApproval reports whether p waits on a person: who signs people in
// changes, and only people release into the environment and the actor is not an
// administrator acting themselves, or an agent acts outside dev; and no
// approval for exactly this provider exists.
func (m *Manager) needsApproval(ctx context.Context, actor application.Actor, a *application.Application, env *application.Environment, p *Provider) bool {
	if cur, err := m.Service.Store.Provider(ctx, a.ID, env.Name); err == nil && cur.Stamp() == p.Stamp() {
		return false
	}
	held := (env.WhoMayRelease == releasepolicy.People && (!actor.Admin || actor.Agent)) || (actor.Agent && env.Name != "dev")
	if !held {
		return false
	}
	return m.Approvals == nil || !m.Approvals.ApplicationIdentityApproved(ctx, a.ID, env.Name, p.Stamp())
}

// reachRefusal says why a provider could not be read, naming where an
// operator allows a provider on the internal network when the egress guard
// refused its address.
func reachRefusal(err error) string {
	msg := err.Error()
	for _, w := range []string{"private", "loopback", "link-local", "blocked", "internal"} {
		if strings.Contains(msg, w) {
			return msg + "; an administrator allows a provider on the internal network under Admin > Settings > Sites, in Private provider addresses"
		}
	}
	return msg
}

// Remove removes env's provider and ends its sessions. Removing reduces who
// gets in, so it waits on no one.
func (m *Manager) Remove(ctx context.Context, actor application.Actor, ref, env string) error {
	a, e, err := m.target(ctx, actor, ref, env)
	if err != nil {
		return err
	}
	return m.Service.Store.DeleteProvider(ctx, a.ID, e.Name) //nolint:wrapcheck // the store names it
}

// Providers lists an application's providers.
func (m *Manager) Providers(ctx context.Context, actor application.Actor, ref string) ([]Provider, error) {
	a, err := m.Apps.Find(ctx, ref)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if !a.MayEdit(actor) {
		return nil, ErrNotAllowed
	}
	return m.Service.Store.Providers(ctx, a.ID) //nolint:wrapcheck // the store names it
}

// Sessions lists env's live sessions.
func (m *Manager) Sessions(ctx context.Context, actor application.Actor, ref, env string) ([]Session, error) {
	a, e, err := m.target(ctx, actor, ref, env)
	if err != nil {
		return nil, err
	}
	return m.Service.Store.Sessions(ctx, a.ID, e.Name, m.Service.now()) //nolint:wrapcheck // the store names it
}

// EndSession ends one session of env by its id; "" ends every one. It
// reports how many ended; each takes effect on its next request.
func (m *Manager) EndSession(ctx context.Context, actor application.Actor, ref, env, id string) (int, error) {
	a, e, err := m.target(ctx, actor, ref, env)
	if err != nil {
		return 0, err
	}
	now := m.Service.now()
	if id == "" {
		return m.Service.Store.EndSessions(ctx, a.ID, e.Name, now) //nolint:wrapcheck // the store names it
	}
	ended, err := m.Service.Store.EndSession(ctx, a.ID, e.Name, id, now)
	if err != nil {
		return 0, err //nolint:wrapcheck // the store names it
	}
	if !ended {
		return 0, refused("no live session %q in environment %q", id, e.Name)
	}
	return 1, nil
}

// SessionCounts is how many live sessions each environment of an
// application has, for the environments list.
func (m *Manager) SessionCounts(ctx context.Context, actor application.Actor, ref string) (map[string]int, error) {
	a, err := m.Apps.Find(ctx, ref)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if !a.MayEdit(actor) {
		return nil, ErrNotAllowed
	}
	out := map[string]int{}
	for _, e := range a.Environments {
		list, err := m.Service.Store.Sessions(ctx, a.ID, e.Name, m.Service.now())
		if err != nil {
			return nil, fmt.Errorf("counting sessions: %w", err)
		}
		out[e.Name] = len(list)
	}
	return out, nil
}
