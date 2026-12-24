package resourcewrite

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/platform/foldermove"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// MoveFolder renames a folder of one library for the platform itself, moving
// every resource beneath it in one transaction and aliasing each one's old
// address, as the folder route does (#2836: the attachment repair moves a
// message's folder to its new address).
func (w *Writer) MoveFolder(ctx context.Context, move resource.FolderRename, claims resource.Claims) error {
	_, err := w.MoveFolderTo(ctx, foldermove.Request{
		From:   foldermove.Place{Library: move.Library, Path: move.From},
		To:     foldermove.Place{Library: move.Target(), Path: move.To},
		Upkeep: true,
	}, nil, claims)
	if err != nil {
		return fmt.Errorf("moving folder %s: %w", move.From, err)
	}
	return nil
}

// MoveFolderTo moves a folder, or plans the move, for manage_resource (#3570).
func (w *Writer) MoveFolderTo(
	ctx context.Context, req foldermove.Request, sites foldermove.SiteNames, claims resource.Claims,
) (*foldermove.Answer, error) {
	deps := w.deps
	deps.OnCreate, deps.OnDelete = w.registered, w.unregistered
	return foldermove.Mover{Deps: deps, Sites: sites}.Move(ctx, &claims, req)
}

// DeleteFolder removes an empty stored folder and the empty folders beneath
// it. A folder still holding a file is refused (#2836: a source's deleted
// attachments leave their folders behind otherwise).
func (w *Writer) DeleteFolder(ctx context.Context, f resource.NewFolder, claims resource.Claims) error {
	if err := resource.DeleteFolder(ctx, w.deps, &claims, f); err != nil {
		return fmt.Errorf("deleting folder %s: %w", f.Path, err)
	}
	return nil
}
