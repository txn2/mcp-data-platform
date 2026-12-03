package portal

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The manage_asset actions over the portal's saved views (#2505).
const (
	actionListViews = "list_views"
	actionRunView   = "run_view"
)

// Views lists and runs saved views for a caller (internal/portal/views
// Service implements it), with the store and runner the portal's view routes
// use.
type Views interface {
	List(ctx context.Context, c views.Caller) ([]views.View, error)
	Run(ctx context.Context, c views.Caller, id string, limit, offset int) (*views.View, *views.Result, error)
	Reach(c views.Caller) *portaldomain.Reach
}

// SetViews gives manage_asset its view actions. Without it they are unknown.
func (t *Toolkit) SetViews(v Views) {
	if v == nil {
		return
	}
	t.views = v
	t.actions[actionListViews] = t.handleListViews
	t.actions[actionRunView] = t.handleRunView
}

// viewCaller is the person a view action is for, or the refusal when the call
// carries nobody: a view is run for a person, and a managed-script run is none.
func viewCaller(ctx context.Context) (views.Caller, *mcp.CallToolResult) {
	pc := middleware.GetPlatformContext(ctx)
	reach := callerReach(ctx, string(portaldomain.ScopeAll), portaldomain.ScopeAll)
	if pc == nil || reach == nil {
		return views.Caller{}, middleware.UnauthorizedResult(
			"a user identity is required to open a view",
			"Authenticate as a person: a view lists what the person opening it can open.")
	}
	return views.Caller{Reach: reach, Roles: pc.Roles, Admin: pc.IsAdmin}, nil
}

func (t *Toolkit) handleListViews(ctx context.Context, _ manageAssetInput) (*mcp.CallToolResult, any, error) {
	caller, denial := viewCaller(ctx)
	if denial != nil {
		return denial, nil, nil
	}
	list, err := t.views.List(ctx, caller)
	if err != nil {
		return toolkit.ErrorResult("failed to list views: " + err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{"views": list, fieldTotal: len(list)})
}

// showPublished lists each row the caller reads but does not edit at the
// version readers are served (#2510).
func (t *Toolkit) showPublished(ctx context.Context, assets []portaldomain.Asset) {
	portaldomain.ShowPublished(ctx, t.versionStore, assets, func(a *portaldomain.Asset) bool {
		_, _, editor := t.versionReach(ctx, a)
		return editor
	})
}

// handleRunView runs a view (view_id) for the caller: the assets its filters
// match that the caller can open, with limit and offset, and the counts per
// status and per tag over the same set. It is the portal's run for the same
// person.
func (t *Toolkit) handleRunView(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.ViewID == "" {
		return toolkit.ErrorResult("view_id is required for run_view action; list_views lists the views you can open"), nil, nil
	}
	caller, denial := viewCaller(ctx)
	if denial != nil {
		return denial, nil, nil
	}
	v, res, err := t.views.Run(ctx, caller, input.ViewID, input.Limit, input.Offset)
	if errors.Is(err, views.ErrNotFound) {
		return middleware.NotFoundResult("view not found: "+input.ViewID, "list_views lists the views you can open."), nil, nil
	}
	if err != nil {
		return toolkit.ErrorResult("failed to run the view: " + err.Error()), nil, nil
	}
	t.showPublished(ctx, res.Assets)
	return toolkit.JSONResultTyped(map[string]any{
		"view": v, "data": res.Assets, fieldTotal: res.Total, fieldLimit: res.Limit, fieldOffset: res.Offset, "groups": res.Groups,
	})
}
