package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/assetpublish"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The manage_asset actions over an asset's published version (#2510).
const (
	actionPublishVersion = "publish_version"
	actionUnpublish      = "unpublish"
)

// Refusals the publish actions answer with.
const (
	errPublishPermission = "only the owner, an administrator or an editor can publish this asset"
	publishHint          = "Ask the owner for editor access, or save your own copy with save_asset."
)

// Publisher publishes an asset's versions to its readers
// (assetpublish.Service implements it).
type Publisher interface {
	Publish(ctx context.Context, asset *portaldomain.Asset, version int, actor string) (int, error)
	Unpublish(ctx context.Context, asset *portaldomain.Asset, actor string) (bool, error)
}

// SetPublisher gives manage_asset its publish_version and unpublish actions.
func (t *Toolkit) SetPublisher(p Publisher) {
	if p == nil {
		return
	}
	t.publisher = p
	t.actions[actionPublishVersion] = t.handlePublishVersion
	t.actions[actionUnpublish] = t.handleUnpublish
}

// handlePublishVersion makes one version (the newest when version is not
// given) the one the asset's readers are served.
func (t *Toolkit) handlePublishVersion(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	asset, refused := t.publishableAsset(ctx, input.AssetID, actionPublishVersion)
	if refused != nil {
		return refused, nil, nil
	}
	if input.Version < 0 {
		return toolkit.ErrorResult("version must be 1 or more; omit it to publish the newest version"), nil, nil
	}
	if _, err := t.publisher.Publish(ctx, asset, input.Version, callerActor(ctx)); err != nil {
		return publishRefusal(err), nil, nil
	}
	return t.publishedAsset(ctx, asset.ID)
}

// handleUnpublish stops pinning the asset: every reader is served the newest.
func (t *Toolkit) handleUnpublish(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	asset, refused := t.publishableAsset(ctx, input.AssetID, actionUnpublish)
	if refused != nil {
		return refused, nil, nil
	}
	if _, err := t.publisher.Unpublish(ctx, asset, callerActor(ctx)); err != nil {
		return publishRefusal(err), nil, nil
	}
	return t.publishedAsset(ctx, asset.ID)
}

// publishableAsset loads an asset the caller may read and edit: its owner, an
// administrator, or an editor by a direct share or a collection's.
func (t *Toolkit) publishableAsset(ctx context.Context, assetID, action string) (*portaldomain.Asset, *mcp.CallToolResult) {
	if assetID == "" {
		return nil, toolkit.ErrorResult(strings.Replace(errAssetIDRequired, "%s", action, 1))
	}
	asset, refused := t.loadReadableAsset(ctx, assetID)
	if refused != nil {
		return nil, refused
	}
	if _, _, editor := t.versionReach(ctx, asset); !editor {
		return nil, middleware.UnauthorizedResult(errPublishPermission, publishHint)
	}
	return asset, nil
}

// publishRefusal is what a refused publish tells the caller.
func publishRefusal(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, assetpublish.ErrInvalid):
		return middleware.BuildErrorResult(middleware.ClientInputError(middleware.CodeMissingParameter, err.Error(),
			"Call manage_asset action=list_versions to see the versions you can publish."))
	case errors.Is(err, assetpublish.ErrReleased):
		return toolkit.ErrorResult("this asset belongs to a released application, which decides the version it serves; " +
			"publish a new release of the application instead")
	case errors.Is(err, assetpublish.ErrNotFound):
		return middleware.NotFoundResult("asset not found", assetNotFoundHint)
	default:
		return toolkit.ErrorResult("failed to publish the asset: " + err.Error())
	}
}

// publishedAsset reports the asset's published and newest versions after a
// change.
func (t *Toolkit) publishedAsset(ctx context.Context, assetID string) (*mcp.CallToolResult, any, error) {
	asset, err := t.assetStore.Get(ctx, assetID)
	if err != nil {
		return toolkit.ErrorResult(fmt.Sprintf("the change was saved but the asset could not be read back: %v", err)), nil, nil
	}
	out := map[string]any{
		fieldAssetID:           asset.ID,
		"published_version":    asset.PublishedVersion,
		"current_version":      asset.CurrentVersion,
		"newer_than_published": asset.NewerThanPublished(),
	}
	if asset.Status != nil {
		out["status"] = asset.Status.Value
	}
	return toolkit.JSONResultTyped(out)
}
