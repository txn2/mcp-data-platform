package tilepage

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// DeclinedReason is what a capture's failed list says of a request at the
// platform's own address that the capture does not load (#3074), so it is
// never read as the route's own answer.
const DeclinedReason = "not loaded by a capture: only form pages and endpoint reads at the platform's address are"

// The platform routes a page being captured reaches beyond Platform's: a
// form's page and its script (epformpage.PathPrefix), the bot check's script
// a form's page loads, and an endpoint read, in its last environment or
// another (ephttp.PathPrefix and EnvironmentPrefix). A form's preview opens
// for one signed-in person and is never reached.
const (
	botCheckScript     = "/botcheck/solver.js"
	botCheckChallenge  = "/botcheck/challenge"
	formsPrefix        = "/forms/"
	formsPreview       = "/forms/_preview/"
	endpointsPrefix    = "/endpoints/"
	endpointsPreview   = "/endpoints/_preview/"
	environmentsPrefix = "/environments/"
)

// routeTimeout bounds one form page or endpoint read a captured page makes;
// the capture's own deadline bounds it too.
const routeTimeout = 30 * time.Second

// pageHeaders are the request headers a form page or an endpoint is called
// with: what the page's own request carried that changes the answer. No
// cookie, credential or viewer token is passed: a capture never calls a route
// as the person capturing (#3074).
var pageHeaders = []string{headerAccept, headerLanguage, "Range", headerOrigin, headerBotCheck}

// viewerParams are the query parameters an asset's content route hands a
// form's page and an endpoint the reader's viewer token in: the asset a
// capture draws was served to the person capturing, so each is removed.
var viewerParams = []string{epform.ViewerParam, epform.EndpointViewerParam}

// CaptureRoutes is what a page drawn on demand (a capture, never a tile or a
// PDF) reaches at the platform's own address (#3074): Public's routes, a
// form's page and an endpoint read, each answered in process with every write
// refused, and an endpoint a page may write to when its writes run (Submit,
// #3186). Anything else there is answered 404 with DeclinedReason.
type CaptureRoutes struct {
	// Routes is the platform's assembled routes.
	Routes http.Handler
	// Public answers the platform's public routes, as a tile's page reaches
	// them.
	Public Platform
	// Host is the platform's own hostname.
	Host string
}

// Owns reports whether u is at the platform's own address.
func (c CaptureRoutes) Owns(u *url.URL) bool {
	return c.Host != "" && strings.EqualFold(u.Hostname(), c.Host)
}

// Reaches reports whether p, a path, is a form's page or an endpoint: what a
// capture reaches beyond Public's routes.
func (c CaptureRoutes) Reaches(p string) bool {
	return c.Routes != nil && formOrEndpoint(path.Clean(p))
}

// formOrEndpoint reports whether p is a form's page or an endpoint.
func formOrEndpoint(p string) bool {
	switch {
	case strings.HasPrefix(p, formsPreview), strings.HasPrefix(p, endpointsPreview):
		return false
	case strings.HasPrefix(p, formsPrefix), strings.HasPrefix(p, endpointsPrefix), p == botCheckScript:
		return true
	}
	rest, ok := strings.CutPrefix(p, environmentsPrefix)
	if !ok {
		return false
	}
	_, after, ok := strings.Cut(rest, "/")
	return ok && strings.HasPrefix("/"+after, endpointsPrefix) && !strings.HasPrefix("/"+after, endpointsPreview)
}

// Serve answers target, a path and query at the platform's address, for a
// page being captured under ctx.
func (c CaptureRoutes) Serve(ctx context.Context, target string, header http.Header) headless.File {
	u, err := url.ParseRequestURI(target)
	if err != nil {
		return declined()
	}
	clean := path.Clean(u.Path)
	if c.Public != nil {
		if f, ok := c.Public(clean, header); ok {
			return f
		}
	}
	if c.Routes == nil || !formOrEndpoint(clean) {
		return declined()
	}
	// The route is called at the path that was checked, never at one that
	// cleans to another, and as nobody.
	u.Path, u.RawPath = clean, ""
	return c.read(ctx, asNobody(u), header)
}

// asNobody is u as a path and query with no viewer token among its
// parameters.
func asNobody(u *url.URL) *url.URL {
	out := &url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}
	if q := u.Query(); slices.ContainsFunc(viewerParams, q.Has) {
		for _, p := range viewerParams {
			q.Del(p)
		}
		out.RawQuery = q.Encode()
	}
	return out
}

// declined is the answer to a path a capture does not load.
func declined() headless.File {
	return headless.File{Status: http.StatusNotFound, ContentType: "text/plain; charset=utf-8", Body: []byte("not found"), Reason: DeclinedReason}
}

// read calls the route for u as a browser opening the page would, on a
// context of its own: it carries the capture's end, every write refused and
// the place a refused call is noted, and nothing else of the capture's, so no
// identity of the person capturing reaches the route.
func (c CaptureRoutes) read(ctx context.Context, u *url.URL, header http.Header) headless.File {
	rctx, refusal := scriptsession.WithRefusal(scriptsession.WithNoWrites(context.Background()))
	f := c.call(ctx, rctx, request{method: http.MethodGet, url: u, header: header, pass: pageHeaders, limit: headless.MaxFileBytes})
	// A refused write is named even when the form's script went on without
	// it: the page drawn is not the one a visitor would see.
	f.Reason = refusal.Reason()
	return f
}

// ServeAs is Serve for a page captured as if it were at origin: the page's
// own Origin is sent as origin's, and an answer allowing origin allows the
// page (AsPage, BackToPage). An endpoint's answer the browser will keep from
// the page, its allowed_origins not listing origin, says so, as a write's
// does.
func (c CaptureRoutes) ServeAs(ctx context.Context, target string, header http.Header, origin string) headless.File {
	asked := AsPage(header, origin)
	f := c.Serve(ctx, target, asked)
	at, _, _ := strings.Cut(target, "?")
	own := origin != "" && asked.Get(headerOrigin) == origin
	if own && f.Reason == "" && f.Status != http.StatusNotFound && strings.Contains(at, endpointsPrefix) && !allows(f, origin) {
		f.Reason = unlisted(origin)
	}
	return BackToPage(f, origin, header.Get(headerOrigin))
}

// allows reports whether a browser gives f to a page at origin that asked
// across origins.
func allows(f headless.File, origin string) bool {
	by := f.Header[headerAllowOrigin]
	return by == origin || by == "*"
}

// unlisted is why a page at origin is not answered by an endpoint.
func unlisted(origin string) string { return "this endpoint does not answer requests from " + origin }

// AsPage is header with the Origin of the page's own requests replaced by
// origin, the address the page is captured as (#3074): what a browser opening
// the page there sends. A page is loaded at its environment's own host
// (#3126), always over https, so an environment reached over http has its
// scheme put back; one with no address is loaded at a host of the renderer's
// own, which no endpoint lists. A request from another origin, a frame of
// another host, keeps its own.
//
// An asset is read in a sandboxed frame, whose origin is "null".
func AsPage(header http.Header, origin string) http.Header {
	out := header.Clone()
	if out == nil {
		out = http.Header{}
	}
	if sent := out.Get("Origin"); origin != "" && (headless.IsPageOrigin(sent) || sameHost(sent, origin)) {
		out.Set("Origin", origin)
	}
	return out
}

// sameHost reports whether two origins name one host and port.
func sameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// BackToPage is f as the page reads it: an answer that allows origin, the
// address the page was captured as, allows the page's own origin sent, since
// that is the origin the browser checks it against.
func BackToPage(f headless.File, origin, sent string) headless.File {
	if origin == "" || sent == "" || f.Header[headerAllowOrigin] != origin {
		return f
	}
	h := make(map[string]string, len(f.Header))
	maps.Copy(h, f.Header)
	h[headerAllowOrigin] = sent
	f.Header = h
	return f
}
