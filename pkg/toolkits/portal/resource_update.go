package portal

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
)

// resourceUpdateEmpty is what an update naming nothing to change is told.
const resourceUpdateEmpty = "update changes display_name, description, tags, index, content_type, visible_from, visible_until or attributes; pass at least one. " +
	"Nothing was changed."

// handleUpdateResource changes a file's display name, description, tags or
// how search indexes it (#2111), leaving its content and its address alone.
// Only the fields the call names change. The attributes (#3157) are checked
// before the rest is written and written after it.
func (t *Toolkit) handleUpdateResource(
	ctx context.Context, input manageResourceInput,
) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(input.Reference) == "" && strings.TrimSpace(input.Path) != "" {
		return t.updateFolder(ctx, input)
	}
	id, err := parseResourceReference(input.Reference)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if err := validateIndex(input.Index); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	u := updateOf(input)
	if input.SetsAttributes() {
		return t.updateWithAttributes(ctx, input, id, u)
	}
	if !u.Fields() {
		return toolkit.ErrorResult(resourceUpdateEmpty), nil, nil
	}
	res, err := t.resourceWriter.Update(ctx, id, u, t.fileClaims(ctx))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(resourceReport(res, 0, updateMessage(res)))
}

// updateWithAttributes is an update setting a file's attributes, alone or
// beside its other fields.
func (t *Toolkit) updateWithAttributes(
	ctx context.Context, input manageResourceInput, id string, u resource.Update,
) (*mcp.CallToolResult, any, error) {
	claims := t.fileClaims(ctx)
	res, err := t.resourceWriter.Get(ctx, id, claims)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	write, err := input.PlanAttributes(ctx, linkfilter.KindResource, res.ID)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if u.Fields() {
		if res, err = t.resourceWriter.Update(ctx, res.ID, u, claims); err != nil {
			return toolkit.ErrorResult(err.Error()), nil, nil
		}
	}
	if err := write(ctx); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	out := resourceReport(res, 0, updateMessage(res))
	out.Attributes = linkfilter.HeldBy(ctx, linkfilter.KindResource, res.ID)
	return toolkit.JSONResultTyped(out)
}

// updateOf is the edit a call names: a field left empty is not changed.
func updateOf(input manageResourceInput) resource.Update {
	u := resource.Update{Origin: indexpolicy.OriginAgent, VisibleFrom: input.VisibleFrom, VisibleUntil: input.VisibleUntil}
	if v := strings.TrimSpace(input.DisplayName); v != "" {
		u.DisplayName = &v
	}
	if v := strings.TrimSpace(input.Description); v != "" {
		u.Description = &v
	}
	if input.Tags != nil {
		u.Tags = normalizeTags(input.Tags)
	}
	if v := strings.TrimSpace(input.Index); v != "" {
		u.Index = &v
	}
	// A type named on an update changes the file's type in place, checked
	// against its stored bytes and name; no new version is written (#3025).
	if v := strings.TrimSpace(input.ContentType); v != "" {
		u.MIMEType = &v
	}
	return u
}

// updateMessage says what the update left the file as, and for a file taken
// out of search, how it is still found.
func updateMessage(res *resource.Resource) string {
	switch res.IndexPolicy {
	case "none":
		return "Updated. This file is not in search one by one: list its folder to find it, " +
			"and search finds the folder."
	case "metadata":
		return "Updated. Search finds this file by its name, description, folder, filename and tags."
	default:
		return "Updated. Search finds this file by its details and its contents."
	}
}

// folderUpdated is what an update of a folder reports.
type folderUpdated struct {
	Scope       string `json:"scope"`
	ScopeID     string `json:"scope_id,omitempty"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
	Attributes  any    `json:"attributes,omitempty"`
	Message     string `json:"message"`
}

// updateFolder sets what a folder holds and its attributes (#3157): an update
// naming a path and no reference is about the folder, not a file in it.
func (t *Toolkit) updateFolder(ctx context.Context, input manageResourceInput) (*mcp.CallToolResult, any, error) {
	if input.namesTimes() {
		return toolkit.ErrorResult("visible_from and visible_until are a file's: name the file by its reference. Nothing was changed."), nil, nil
	}
	desc := strings.TrimSpace(input.Description)
	if desc == "" && !input.SetsAttributes() {
		return toolkit.ErrorResult("updating a folder takes its path and a description or attributes. Nothing was changed."), nil, nil
	}
	claims := t.fileClaims(ctx)
	lib := libraryOf(input, claims)
	write, err := input.PlanAttributes(ctx, linkfilter.KindResourceFolder, lib.FolderItemID(input.Path))
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	// With no description this only checks the folder is there and the
	// caller's to change.
	addr := toolkit.ResourceAddress{Scope: input.Scope, ScopeID: input.ScopeID, Path: input.Path}
	if err := t.resourceWriter.DescribeFolder(ctx, addr, desc, claims); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if err := write(ctx); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	out := folderUpdated{Scope: libraryOrUser(input.Scope), ScopeID: input.ScopeID, Path: input.Path, Description: desc, Message: "Updated the folder."}
	if desc != "" {
		out.Message = "Described. When the folder holds files that are not in search one by one, " +
			"search finds the folder by this description, its path, and what it holds."
	}
	if input.SetsAttributes() {
		out.Attributes = resourcebatch.FolderAttributes(ctx, lib, input.Path)
	}
	return toolkit.JSONResultTyped(out)
}

// libraryOf is the library a call names, the caller's own when it names none.
func libraryOf(input manageResourceInput, claims resource.Claims) resource.ScopeFilter {
	scope, scopeID := resolveResourceScope(input, claims)
	return resource.ScopeFilter{Scope: scope, ScopeID: scopeID}
}

// libraryOrUser is the library an update names: the caller's own when it
// names none, as every manage_resource action defaults.
func libraryOrUser(scope string) string {
	if strings.TrimSpace(scope) == "" {
		return string(resource.ScopeUser)
	}
	return scope
}
