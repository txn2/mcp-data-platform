package tilepage

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/inproc"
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
	// an environment with no address. The page is loaded at its host (#3126).
	Origin string
	// Writes, when set, runs the page's writes to its environment's own
	// application endpoints as the person capturing and lists them (#3113);
	// nil refuses every write.
	Writes *Writes
}

// Writes runs the writes a captured page makes to its environment's own
// application endpoints (#3113) and lists each: its method, the endpoint's
// path and the status it answered, never a body.
type Writes struct {
	// Ctx is what a write runs under: the capture's, without its refusal of
	// writes, ending when the capture does.
	Ctx context.Context //nolint:containedctx // a write is bounded by the capture that makes it

	mu   sync.Mutex
	made []Write
}

// Write is one write a captured page made.
type Write struct {
	Method   string `json:"method" example:"POST"`
	Endpoint string `json:"endpoint" example:"/endpoints/save-preferences"`
	Status   int    `json:"status" example:"200"`
}

// Made is every write so far, in the order they were made.
func (w *Writes) Made() []Write {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]Write{}, w.made...)
}

func (w *Writes) note(m Write) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.made = append(w.made, m)
}

// maxWriteAnswer bounds the answer of a write a captured page makes.
const maxWriteAnswer = 1 << 20

// write answers a write the page made on its own origin: an endpoint of the
// environment's own application, run as the viewer through the gateway's
// CaptureWrite. Any other path is declined, which refuses it as every write
// is refused.
func (t tile) write(method string, u *url.URL, header http.Header, body []byte) (headless.File, bool) {
	clean := path.Clean(u.Path)
	if strings.HasSuffix(u.Path, "/") {
		clean += "/" // an endpoint bound at its root is asked with the slash
	}
	if t.writes == nil || t.owner == nil || !strings.HasPrefix(clean, endpointsPrefix) || strings.HasPrefix(clean+"/", endpointsPreview) {
		return headless.File{}, false
	}
	ctx, cancel := context.WithCancel(t.writes.Ctx)
	defer cancel()
	stop := context.AfterFunc(t.ctx, cancel)
	defer stop()
	target := &url.URL{Scheme: "http", Host: "tile.invalid", Path: clean, RawQuery: u.RawQuery}
	req := httptest.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	header = AsPage(header, t.origin)
	for _, h := range []string{"Content-Type", "Accept", "Accept-Language", "Origin", "X-Bot-Check"} {
		if v := header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	rec := inproc.NewRecorder(maxWriteAnswer)
	t.server.CaptureWrite(rec, req, t.route, t.owner)
	status := rec.Code()
	if rec.Over() {
		status = http.StatusRequestEntityTooLarge
	}
	t.writes.note(Write{Method: method, Endpoint: clean, Status: status})
	if rec.Over() {
		return headless.File{Status: status}, true
	}
	return headless.RouteFile(status, rec.Header(), rec.Body.Bytes()), true
}

// pageHost is the host a capture loads the page at (#3126): its
// environment's own, unless the environment has no address or the address is
// the platform's own, whose routes the capture answers apart.
func pageHost(origin, platformHost string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || strings.EqualFold(u.Hostname(), platformHost) {
		return ""
	}
	return u.Host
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
	t := tile{ctx: ctx, server: r.Server, route: route, owner: viewer, platformHost: r.PlatformHost, platform: routes.Public, capture: &routes, origin: v.Origin, writes: v.Writes}
	p := headless.Page{
		Address: v.Address, Width: v.Width, Height: v.Height, Phone: v.Phone, FullHeight: v.FullHeight, PartHeight: v.PartHeight,
		Host: pageHost(v.Origin, r.PlatformHost),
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
	if v.Writes != nil {
		p.Write = t.write
	}
	return p
}
