package portal

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/cmdargs"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcetext"
	"github.com/txn2/mcp-data-platform/internal/portal/toolschema"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ResourceTexts reads a managed resource's text for the content
// actions on it (#3088, internal/portal/resourcetext).
type ResourceTexts = resourcetext.Texts

// SetResourceTexts binds what a resource's text is read through; nil is a
// deployment with no resource library.
func (t *Toolkit) SetResourceTexts(r ResourceTexts) { t.resourceTexts = r }

// handleResourceContent answers manage_resource's actions on the text of a
// file (#3088, #3692). raw is the call's arguments as they were sent.
func (t *Toolkit) handleResourceContent(ctx context.Context, input manageResourceInput, raw json.RawMessage) (*mcp.CallToolResult, any, error) {
	if why := cmdargs.Only(input.Action, resourcetext.Reads(input.Action), toolschema.Names(toolschema.ManageResource), raw); why != "" {
		return toolkit.ErrorResult(why), nil, nil
	}
	if strings.TrimSpace(input.Reference) == "" {
		return toolkit.ErrorResult("reference is required for " + input.Action + ": the file's mcp:resource:<id> reference or its mcp:// address"), nil, nil
	}
	if t.resourceTexts == nil {
		return middleware.UnavailableResult("managed resources are not available on this deployment",
			"Ask an administrator whether this deployment keeps a resource library."), nil, nil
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
		Action: input.Action, Reference: input.Reference, Edits: input.Edits, BaseVersion: input.BaseVersion,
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
