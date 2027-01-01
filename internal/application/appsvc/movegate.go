package appsvc

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appgate"
)

// Who may move an application, and what waits on a person (appgate). What the
// owner may do to its first environment without being an administrator (#3753)
// application.MayChange decides; what is here keeps their step inside that
// environment: its schema, the sites that call it, and the rules only an
// administrator goes past.

type (
	// Move is a move that waits on a person, as the surfaces read it from the
	// service.
	Move = appgate.Move
	// MoveWaitingError is the answer to a move that waits.
	MoveWaitingError = appgate.WaitingError
	// MoveApprovals is where a move's approval is read and used, and where a
	// request for one is filed.
	MoveApprovals = appgate.Approvals
	// ApprovedMove is a move a person approved that was not made yet.
	ApprovedMove = appgate.Approved
)

// The moves a person decides, what their keys begin with, and how the decision
// is recorded.
const (
	MoveRelease          = appgate.Release
	MovePromote          = appgate.Promote
	MoveRollback         = appgate.Rollback
	MoveKeyPrefix        = appgate.KeyPrefix
	DecidedByElicitation = appgate.DecidedByElicitation
	DecidedByApproval    = appgate.DecidedByApproval
)

// gate is where the service's moves wait on a person.
func (s *Service) gate() appgate.Gate {
	return appgate.Gate{
		Approvals: s.MoveApprovals, Releases: s.Store,
		Digest: func(ctx context.Context, a *application.Application, e *application.Environment, upTo int) (string, error) {
			return s.Schema.Digest(ctx, schemaTarget(a, e), upTo)
		},
	}
}

// RequestMove files the request a person decides a move by.
func (s *Service) RequestMove(ctx context.Context, actor application.Actor, m Move, reason string) (*appgate.Request, error) {
	return s.gate().Ask(ctx, actor, m, reason)
}

// ApprovedPromotion is what the actor, the owner of a, may promote into env
// now because an administrator approved it, nil for nothing (#3753).
func (s *Service) ApprovedPromotion(ctx context.Context, actor application.Actor, a *application.Application, env string) *ApprovedMove {
	return s.gate().Ready(ctx, actor, a, env)
}

// heldFor sets *held to the application ref names and holds it, as held does,
// for a move that may allows. may is asked before the application is held, so
// nobody who may not move it waits for it or keeps others waiting, and again
// of the record nothing moves any more.
func (s *Service) heldFor(ctx context.Context, ref string, held **application.Application, may func(*application.Application) error) (_ context.Context, done func(), err error) {
	a, err := s.Find(ctx, ref)
	if err == nil {
		err = may(a)
	}
	if err != nil {
		return nil, nil, err
	}
	ctx, done, err = s.held(ctx, &a)
	if err != nil {
		return nil, nil, err
	}
	if err := may(a); err != nil {
		done()
		return nil, nil, err
	}
	*held = a
	return ctx, done, nil
}

// mayRelease refuses a release to anyone it is not for, and an owner's while
// it would reach further than the first environment.
func mayRelease(actor application.Actor, o ReleaseOptions) func(*application.Application) error {
	return func(a *application.Application) error {
		if err := application.MayChange(a, actor, 0); err != nil || actor.Admin {
			return err
		}
		if o.Force {
			return fmt.Errorf("releasing over a site part that does not work with the contract is for administrators; "+
				"release without force: %w", application.ErrNotAllowed)
		}
		if a.Schema != "" && !application.Exclusive(a, 0) {
			first := &a.Environments[0]
			return fmt.Errorf("%s of application %q runs in schema %s, which %s runs in too, so a release into it is for administrators. "+
				"Ask one to give %s a schema of its own (manage_application command set_environment with own_schema, or its settings in the portal): %w",
				first.Name, a.Name, application.EnvironmentSchema(a, first), application.Sharers(a, 0)[0], first.Name, application.ErrNotAllowed)
		}
		return nil
	}
}

// MayRollBack refuses a rollback of env, "" for the last, to anyone it is not
// for.
func MayRollBack(actor application.Actor, env string) func(*application.Application) error {
	return func(a *application.Application) error {
		at := len(a.Environments) - 1
		if !application.LastOrOnly(a, env) {
			var err error
			if _, at, err = application.EnvironmentOf(a, env); err != nil {
				return err
			}
		}
		return application.MayChange(a, actor, at)
	}
}

// mayPin refuses an owner's move that would put a site at a release they could
// not put it at themselves. It is asked before anything changes.
func (s *Service) mayPin(ctx context.Context, actor application.Actor, pins []application.Pin) error {
	if actor.Admin || s.Sites == nil {
		return nil
	}
	for _, p := range pins {
		name, env, ok := application.ParseSitePartID(p.PartID)
		if p.Kind != application.KindSite || !ok {
			continue
		}
		if err := s.Sites.MayPin(ctx, actor, name, env, p.Version); err != nil {
			return fmt.Errorf("site part %s would move to release %d: %w", p.PartID, p.Version, err)
		}
	}
	return nil
}
