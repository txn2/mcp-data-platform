package portal

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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
	}, refClaims(ctx))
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
	res, err := t.resourceWriter.Move(ctx, id, addressOf(input), refClaims(ctx))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(t.saysServed(ctx, resourceReport(res, 0, fmt.Sprintf(
		"The file is at %s. Its id and history are unchanged, and whatever referenced it still finds it.", res.URI))))
}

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
