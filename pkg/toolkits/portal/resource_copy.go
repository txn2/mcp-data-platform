package portal

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The manage_resource actions that put a stored file somewhere else (#2946).
const (
	resourceActionCopy = "copy"
	resourceActionMove = "move"
)

// handleCopyResource files a copy of a stored file at another address.
func (t *Toolkit) handleCopyResource(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	if batchOf(input).Several() {
		return t.placeBatch(ctx, input)
	}
	id, err := parseResourceReference(input.Reference)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if strings.TrimSpace(input.Path) == "" {
		return toolkit.ErrorResult("path is required for copy: the folder the copy is filed in"), nil, nil
	}
	if err := checkCopyInput(input); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	res, version, err := t.resourceWriter.Copy(ctx, id, toolkit.ResourceCopy{
		ResourceAddress: addressOf(input), Replace: replaceIfExists(input.IfExists),
		DisplayName: input.DisplayName, Description: input.Description, Tags: input.Tags, Index: input.Index,
	}, t.fileClaims(ctx))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	message := fmt.Sprintf("Copied to %s. It is a file of its own, with its own id and history; the original is unchanged.", res.URI)
	if version > 1 {
		message = fmt.Sprintf("Copied onto %s as version %d, restorable from its version history. The original is unchanged.", res.URI, version)
	}
	out := resourceReport(res, version, message)
	if version > 1 {
		out.TableChanges = t.FollowResourceTables(ctx, res.ID, version)
	}
	return toolkit.JSONResultTyped(t.saysServed(ctx, out))
}

// batchOf is how a call names several files (#3089).
func batchOf(input manageResourceInput) resourcebatch.Request {
	return resourcebatch.Request{
		References: input.References, Filenames: input.Filenames, Folder: input.Folder, Scope: input.Scope, ScopeID: input.ScopeID,
		Single: strings.TrimSpace(input.Reference) != "" || strings.TrimSpace(input.Filename) != "",
	}
}

// placeBatch copies or moves every file a call names into one folder, each
// as its own call would (#3089).
func (t *Toolkit) placeBatch(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	claims := t.fileClaims(ctx)
	p := resourcebatch.Placer{Writer: t.resourceWriter, ParseRef: parseResourceReference, Tables: t.FollowResourceTables}
	var (
		out     resourcebatch.Placement
		refusal string
	)
	if input.Action == resourceActionMove {
		out, refusal = p.Move(ctx, claims, batchOf(input), addressOf(input))
	} else if err := checkCopyInput(input); err != nil {
		refusal = err.Error() + ". Nothing was copied"
	} else {
		out, refusal = p.Copy(ctx, claims, batchOf(input), toolkit.ResourceCopy{
			ResourceAddress: addressOf(input), Replace: replaceIfExists(input.IfExists),
			DisplayName: input.DisplayName, Description: input.Description, Tags: input.Tags, Index: input.Index,
		})
	}
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	if len(out.Applied) > 0 {
		out.Message = t.saysServed(ctx, resourceOutput{ResourceID: out.Applied[0].ResourceID, Message: out.Message}).Message
	}
	return toolkit.JSONResultTyped(out)
}

func checkCopyInput(input manageResourceInput) error {
	if err := validateIfExists(input.IfExists); err != nil {
		return err
	}
	if input.Tags != nil {
		if err := resource.ValidateTags(input.Tags); err != nil {
			return fmt.Errorf(validationFmt, err)
		}
	}
	for _, check := range []struct {
		value string
		valid func(string) error
	}{{input.DisplayName, resource.ValidateDisplayName}, {input.Description, resource.ValidateDescription}} {
		if strings.TrimSpace(check.value) == "" {
			continue
		}
		if err := check.valid(check.value); err != nil {
			return fmt.Errorf(validationFmt, err)
		}
	}
	return validateIndex(input.Index)
}

// handleMoveResource refiles a stored file in another folder or library.
func (t *Toolkit) handleMoveResource(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	switch b := batchOf(input); {
	case b.Several():
		return t.placeBatch(ctx, input)
	case b.WholeFolder():
		return t.moveFolder(ctx, input)
	case input.DryRun || input.Confirm != "":
		return toolkit.ErrorResult("dry_run and confirm are for moving a folder: name it with folder, with no reference, references or filenames"), nil, nil
	}
	id, err := parseResourceReference(input.Reference)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	switch {
	case strings.TrimSpace(input.Filename) != "":
		return toolkit.ErrorResult("a move keeps the file's name: leave filename out, or use copy to file it under another"), nil, nil
	case strings.TrimSpace(input.Path) == "" && strings.TrimSpace(input.Scope) == "":
		return toolkit.ErrorResult("name where the file goes: a path, a scope (the library), or both"), nil, nil
	}
	res, err := t.resourceWriter.Move(ctx, id, addressOf(input), t.fileClaims(ctx))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(t.saysServed(ctx, resourceReport(res, 0, fmt.Sprintf(
		"The file is at %s. Its id and history are unchanged, and whatever referenced it still finds it.", res.URI))))
}

// moveFolder moves a folder and everything in it (#3570).
func (t *Toolkit) moveFolder(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	out, err := resourcebatch.FolderMove{
		Folder: input.Folder, To: addressOf(input), DryRun: input.DryRun, Confirm: input.Confirm,
	}.Run(ctx, t.resourceWriter, t.folderSites, t.fileClaims(ctx))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(out)
}

// SetFolderSites binds what names the sites a folder's move affects (#3570).
// Without it they are counted.
func (t *Toolkit) SetFolderSites(names resourcebatch.FolderSites) { t.folderSites = names }

// saysServed adds to a copy's or a move's answer whether a site serves the
// folder the file is now in, so a file is not published without anybody
// knowing it.
func (t *Toolkit) saysServed(ctx context.Context, out resourceOutput) resourceOutput {
	if t.resourceHolds == nil {
		return out
	}
	holds, err := t.resourceHolds.ResourceHolds(ctx, out.ResourceID)
	switch {
	case err != nil:
		out.Message += " Whether a site serves this folder could not be checked."
	case holds.Sites == 1:
		out.Message += " A site serves this folder, so everyone who can open that site can now open this file."
	case holds.Sites > 1:
		out.Message += fmt.Sprintf(" %d sites serve this folder, so everyone who can open one of them can now open this file.", holds.Sites)
	}
	return out
}
