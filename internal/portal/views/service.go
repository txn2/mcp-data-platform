package views

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// opener reads a view for a person and for an administrator.
type opener interface {
	Get(ctx context.Context, r *portaldomain.Reach, id string) (*View, error)
	GetAny(ctx context.Context, id string) (*View, error)
}

// Open returns the view id names as the reach's person may open it, with
// their permission; an administrator manages every view. ErrNotFound for one
// that does not exist, is deleted, or they may not open.
func Open(ctx context.Context, s opener, r *portaldomain.Reach, id string, admin bool) (*View, error) {
	v, err := s.Get(ctx, r, id)
	if errors.Is(err, ErrNotFound) && admin {
		return s.GetAny(ctx, id) //nolint:wrapcheck // the store's own errors
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's own errors
	}
	if admin {
		v.Permission = PermissionOwner
	}
	return v, nil
}

// Caller is the person an agent lists and runs views for: their reach, the
// roles their persona resolves from, and whether they administer the portal.
type Caller struct {
	Reach *portaldomain.Reach
	Roles []string
	Admin bool
}

// Service lists and runs views for a caller the portal's routes did not
// authenticate (manage_asset's list_views and run_view), with the same store
// and runner the routes use, so an agent's run returns the rows the portal
// shows the same person.
type Service struct {
	Store  *Store
	Runner *Runner
	// External reports roles resolving to an external persona (#2092);
	// nil reports none.
	External func(roles []string) bool
}

// Reach is the caller's reach over everything, marked external when their
// persona is: the reach a view, and a library entry naming one, is checked
// against (#2505).
func (s *Service) Reach(c Caller) *portaldomain.Reach {
	if c.Reach == nil {
		return nil
	}
	r := *c.Reach
	r.Scope = portaldomain.ScopeAll
	r.External = s.External != nil && s.External(c.Roles)
	return &r
}

// List returns the views the caller may open.
func (s *Service) List(ctx context.Context, c Caller) ([]View, error) {
	return s.Store.List(ctx, s.Reach(c))
}

// Run opens the view id names for the caller and runs it under their reach.
func (s *Service) Run(ctx context.Context, c Caller, id string, limit, offset int) (*View, *Result, error) {
	r := s.Reach(c)
	if !r.Identified() {
		return nil, nil, ErrNoReach
	}
	v, err := Open(ctx, s.Store, r, id, c.Admin)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.Runner.Run(ctx, v, r, limit, offset)
	if err != nil {
		return nil, nil, err
	}
	return v, res, nil
}
