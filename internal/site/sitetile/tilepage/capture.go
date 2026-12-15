package tilepage

import (
	"context"
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// View is how a page is captured (#2949).
type View struct {
	// Address is the path and query of the page.
	Address       string
	Width, Height int
	Phone         bool
	// FullHeight, when set, captures the page down to that many CSS pixels,
	// and PartHeight is the most of them one picture holds (#3066).
	FullHeight, PartHeight int
	// Origin is the origin the environment is reached at, which the page's
	// requests to the platform's own address carry as theirs (#3074); "" for
	// an environment with no address.
	Origin string
}

// wholePage has a page about to be captured to its foot load the images a
// browser leaves until they are scrolled to, and waits for them.
const wholePage = `Promise.all(Array.prototype.map.call(document.images, function(i){
  if (i.loading === "lazy") { i.loading = "eager"; }
  return i.decode().catch(function(){});
})).then(function(){ return ""; })`

// WholePage is ready with the images below the fold loaded and waited on too,
// for a page captured to its foot. A reason ready resolves to is kept.
func WholePage(ready string) string {
	return "(" + ready + ").then(function(why){ return why ? why : " + wholePage + "; })"
}

// Capture is a page of what route serves, drawn as viewer, nil being a visitor
// who is not signed in. The page is answered as a tile's is, except that a
// form's page and an endpoint read at the platform's own address are answered
// too (#3074), as from a browser at v.Origin; what does not load is left for
// the renderer to report.
func (r Release) Capture(ctx context.Context, route *site.Route, viewer *epform.Viewer, v View, routes CaptureRoutes) headless.Page {
	t := tile{ctx: ctx, server: r.Server, route: route, owner: viewer, platformHost: r.PlatformHost, platform: routes.Public, capture: &routes, origin: v.Origin}
	p := headless.Page{
		Address: v.Address, Width: v.Width, Height: v.Height, Phone: v.Phone, FullHeight: v.FullHeight, PartHeight: v.PartHeight,
		Files: func(target string, h http.Header) (headless.File, bool) {
			u, err := url.ParseRequestURI(target)
			if err != nil {
				return headless.File{}, false
			}
			return t.serve(u, h), true
		},
		Substitute: t.substitute, Ready: ready, Quiet: quiet, QuietMax: quietMax,
	}
	if v.FullHeight > 0 {
		p.Ready = WholePage(ready)
	}
	return p
}
