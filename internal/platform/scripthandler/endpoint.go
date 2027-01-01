package scripthandler

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// errNoEndpoints is a deployment that cannot bind a script to an endpoint.
var errNoEndpoints = fmt.Errorf("this deployment cannot bind scripts to endpoints: %w", ErrInvalid)

func endpointRequest(sc *script.Script, c Caller) epcmd.Request {
	return epcmd.Request{Script: sc, Admin: c.Admin, Actor: c.Email, Run: c.Run, MaxBindings: MaxPerKind}
}

func (s *Service) setEndpoint(ctx context.Context, req SetRequest) (map[string]any, error) {
	if s.Endpoints == nil {
		return nil, errNoEndpoints
	}
	r := endpointRequest(req.Script, req.Caller)
	r.Input, r.TimeoutSeconds, r.Binding, r.Version = req.Endpoint, req.TimeoutSeconds, req.Handler, req.Version
	r.Unapproved, r.Enabled = req.Unapproved, req.Enabled
	var err error
	if r.Serves, err = s.ServedVersion(ctx, req.Script); err != nil {
		return nil, err
	}
	out, err := s.Endpoints.Set(ctx, r)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PublicApproval is the version of sc's form approved for people who are not
// signed in, 0 for none. asks is false for a script that is no form, and where no
// approval is asked for one.
func (s *Service) PublicApproval(ctx context.Context, sc *script.Script) (version int, asks bool) {
	if s.Endpoints == nil || s.Endpoints.Approvals == nil || !isForm(sc.Source) {
		return 0, false
	}
	return s.Endpoints.Approvals.Approved(ctx, sc.ID, approval.PurposeFormPublic), true
}

// binding is the endpoint handler h, read from its own table.
func (s *Service) binding(ctx context.Context, h Handler) (*epbinding.Binding, error) {
	if s.Endpoints == nil {
		return nil, errNoEndpoints
	}
	b, err := s.Endpoints.Store.GetByID(ctx, h.ID)
	if err != nil {
		return nil, storeOr(err)
	}
	return b, nil
}

func (s *Service) enableEndpoint(ctx context.Context, h Handler, sc *script.Script, enabled bool, c Caller) error {
	b, err := s.binding(ctx, h)
	if err != nil {
		return err
	}
	_, err = s.Endpoints.Enable(ctx, endpointRequest(sc, c), b, enabled)
	return err
}

func (s *Service) deleteEndpoint(ctx context.Context, h Handler, sc *script.Script, c Caller) error {
	b, err := s.binding(ctx, h)
	if errors.Is(err, epbinding.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Endpoints.Delete(ctx, endpointRequest(sc, c), b)
}

func (s *Service) describeEndpoint(ctx context.Context, h Handler, sc *script.Script) (map[string]any, error) {
	b, err := s.binding(ctx, h)
	if err != nil {
		return nil, err
	}
	out, err := s.Endpoints.Describe(ctx, sc, b)
	if err != nil {
		return nil, err
	}
	return out, nil
}
