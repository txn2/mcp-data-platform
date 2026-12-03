// Package vendorlinks is how the API gateway lists a catalog's vendor pages
// (#2880) without knowing where they are stored: the link api_discover and
// list_connections show, the process-wide source the vendor knowledge feature
// installs, and the trust each connection reading a catalog has.
package vendorlinks

import (
	"context"
	"sync/atomic"
)

// Link is one vendor page listed for a trusted connection's catalog.
type Link struct {
	Reference string `json:"reference"`
	Title     string `json:"title"`
	Summary   string `json:"summary,omitempty"`
	Entry     bool   `json:"entry,omitempty"`
	// ID and Slug name the page for list_connections, which lists a page by
	// both; api_discover shows the reference alone.
	ID   string `json:"-"`
	Slug string `json:"-"`
}

// Source lists a catalog's vendor pages the caller may read, entry page
// first.
type Source func(ctx context.Context, catalog string) []Link

//nolint:gochecknoglobals // one process-wide source, installed at startup
var source atomic.Pointer[Source]

// Set installs where vendor pages are read from; nil removes it.
func Set(fn Source) {
	if fn == nil {
		source.Store(nil)
		return
	}
	source.Store(&fn)
}

// For is the catalog's vendor pages the caller may read, none when no source
// is installed.
func For(ctx context.Context, catalog string) []Link {
	fn := source.Load()
	if fn == nil {
		return nil
	}
	return (*fn)(ctx, catalog)
}

// TrustRef is one connection reading a catalog, and whether it is trusted.
type TrustRef struct {
	Name    string `json:"name"`
	Trusted bool   `json:"trusted"`
}
