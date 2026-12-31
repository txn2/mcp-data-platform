// Package pagemaps waits for the maps a page draws (#3729).
package pagemaps

import (
	"context"
	_ "embed" // the map tracker
	"time"
)

// Tracker keeps every map a document makes with the map runtime the platform
// serves (#2068), so that whoever takes a picture of it can wait until each is
// drawn: MapLibre draws its tiles after the document has loaded. The renderer
// runs it in every document before the document's own scripts, so a page
// printed to PDF (window.__mapCount and window.__mapsDrawn, in
// internal/httpserver/pdfhttp), a thumbnail's frame (window.__mapsDrawn, in
// ui/src/lib/thumbnail.ts, #2087) and a capture (Await) wait by the same rule,
// and none of them carries it in the document.
//
// It takes the runtime's assignment to window.maplibregl through a property
// setter and has Map note each map it makes, in place of any other change to
// the runtime. A map the page removes is no longer waited for.
//
//go:embed maptracker.js
var Tracker string

const (
	// WaitDrawn resolves to how many maps a document has once each is drawn.
	// A frame the tracker is not in has none.
	WaitDrawn = `window.__pageMapsDrawn?window.__pageMapsDrawn():0`
	// CountLeft is how many of a document's maps are not drawn.
	CountLeft = `window.__pageMapsLeft?window.__pageMapsLeft():0`

	// Quiet is how long a page with a map must go with no request outstanding,
	// once its maps are drawn, before they are looked at again: a page adds its
	// points to a map when it has fetched them, which can be after the map drew.
	Quiet = 500 * time.Millisecond
	// QuietMax is the longest that is waited for that.
	QuietMax = 8 * time.Second
)

// Page is what Await asks of the page it waits for.
type Page struct {
	// Count evaluates an expression in every document of the page and adds up
	// what they answer.
	Count func(ctx context.Context, expr string) (int, error)
	// Rest returns once no request has been outstanding for quiet, or after
	// most.
	Rest func(ctx context.Context, quiet, most time.Duration)
}

// Await waits until every map on the page is drawn. It returns at once for a
// page with no map.
func Await(ctx context.Context, p Page) error {
	for {
		n, err := p.Count(ctx, WaitDrawn)
		if err != nil || n == 0 {
			return err
		}
		p.Rest(ctx, Quiet, QuietMax)
		if n, err = p.Count(ctx, CountLeft); err != nil || n == 0 {
			return err
		}
	}
}
