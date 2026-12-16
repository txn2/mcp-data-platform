package sitetool

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// LinkMinter mints the download link an export answers
// (resourcedownload.Service).
type LinkMinter interface {
	Mint(res *resource.Resource, expires string) (resourcedownload.Link, error)
}

// ServedCounter counts the sites serving the folder a resource is in (the
// resource store's CountMounting).
type ServedCounter interface {
	CountMounting(ctx context.Context, resourceID string, limit int) (int, error)
}

// Bind gives an export the download links it answers and the check of
// whether a site serves the folder it filed the zip in; either may be nil.
// The serving layer binds them once it has assembled them.
func (e *Exports) Bind(links LinkMinter, served ServedCounter) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.links, e.served = links, served
}

func (e *Exports) bound() (LinkMinter, ServedCounter) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.links, e.served
}
