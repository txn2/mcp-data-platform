package portal

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcetext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ResourceTexts reads a managed resource's text for manage_asset's content
// actions on it (#3088, internal/portal/resourcetext).
type ResourceTexts = resourcetext.Texts

// SetResourceTexts binds what a resource's text is read through; nil is a
// deployment with no resource library.
func (t *Toolkit) SetResourceTexts(r ResourceTexts) { t.resourceTexts = r }

// handleResourceTarget answers a manage_asset call naming a managed resource
// by the resource layer's rules, as a site reference is by the sites layer's.
func (t *Toolkit) handleResourceTarget(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if t.resourceWriter == nil || t.resourceTexts == nil {
		return middleware.UnavailableResult("managed resources are not available on this deployment",
			"manage_resource reports whether this deployment keeps a resource library."), nil, nil
	}
	if len(input.References) > 0 || len(input.Sources) > 0 || len(input.Files) > 0 || input.PathPattern != "" {
		return toolkit.ErrorResult("references, sources, files and path_pattern apply to assets and sites, not to a managed resource"), nil, nil
	}
	limit := int64(t.maxContentSize)
	if limit <= 0 {
		limit = unlimitedContentRef
	}
	svc := resourcetext.Service{
		Lookup: resourcebatch.Lookup{Finder: t.resourceWriter, ParseRef: parseResourceReference},
		Texts:  t.resourceTexts, Limit: limit, Options: t.patchOptions, Revise: t.reviseText,
	}
	return svc.Handle(ctx, t.fileClaims(ctx), resourcetext.Request{
		Action: input.Action, AssetID: input.AssetID, Edits: input.Edits, BaseVersion: input.BaseVersion,
		DryRun: input.DryRun, Verbose: input.Verbose, ChangeSummary: patchChangeSummary(input.ChangeSummary, len(input.Edits)),
		Find: input.Find, Pattern: input.Pattern, Section: input.Section, Selector: input.Selector, Occurrence: input.Occurrence,
		LineStart: input.LineStart, LineEnd: input.LineEnd, ContextBytes: input.ContextBytes, ContextLines: input.ContextLines,
		Limit: input.Limit, FromVersion: input.FromVersion, ToVersion: input.ToVersion,
	}), nil, nil
}

// reviseText records a patched text as the file's next version through the
// write replace_content makes, and says whether a site serves its folder.
func (t *Toolkit) reviseText(ctx context.Context, res *resource.Resource, body, summary string) (resourcetext.Revision, *mcp.CallToolResult) {
	out, errResult := t.reviseResource(ctx, manageResourceInput{Content: body, ContentType: res.MIMEType, ChangeSummary: summary}, res)
	if errResult != nil {
		return resourcetext.Revision{}, errResult
	}
	note := t.saysServed(ctx, resourceOutput{ResourceID: out.ResourceID}).Message
	return resourcetext.Revision{Version: out.Version, TableChanges: out.TableChanges, Note: note}, nil
}
