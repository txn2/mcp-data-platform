package resourcebatch

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/foldermove"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// FolderSites names the sites that serve files, for a folder move to say which
// ones stop (#3570).
type FolderSites = foldermove.SiteNames

// FolderMove is a manage_resource move naming a folder and no file in it
// (#3570): the folder and everything in it goes to To. An empty path keeps the
// folder's own, and an empty scope its library.
type FolderMove struct {
	Folder  string
	To      toolkit.ResourceAddress
	DryRun  bool
	Confirm string
}

// Run moves the folder through writer, or says what the move would carry.
func (m FolderMove) Run(ctx context.Context, writer any, sites FolderSites, claims resource.Claims) (*foldermove.ToolAnswer, error) {
	return foldermove.Run(ctx, writer, foldermove.Call{
		Folder: m.Folder, Scope: m.To.Scope, ScopeID: m.To.ScopeID, Path: m.To.Path, DryRun: m.DryRun, Confirm: m.Confirm,
	}, sites, claims)
}
