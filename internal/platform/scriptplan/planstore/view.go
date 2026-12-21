package planstore

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/approval"
)

// Call reads the n-th call a pending request would send. The caller has been
// checked to be one who may read the request.
func (k *Keeper) Call(ctx context.Context, requestID string, n int) (*approval.PlanCall, error) {
	if k == nil {
		return nil, approval.ErrPlanNotKept
	}
	r, err := k.store.ByRequest(ctx, requestID)
	if errors.Is(err, ErrNoPlan) {
		return nil, approval.ErrPlanNotKept
	}
	if err != nil {
		return nil, err
	}
	if r.Sealed == "" {
		return nil, approval.ErrPlanNotKept
	}
	body, err := k.unseal(r)
	if err != nil {
		return nil, err
	}
	if n < 1 || n > len(body.Effects) {
		return nil, approval.ErrNoPlanCall
	}
	e := &body.Effects[n-1]
	out := &approval.PlanCall{
		Number: n, Of: len(body.Effects), Kind: e.Kind, Operation: e.Operation, Route: e.Route, Connection: e.Connection,
		Items: e.Items, Files: e.Files,
	}
	out.Arguments, out.Truncated = e.Shown()
	return out, nil
}
