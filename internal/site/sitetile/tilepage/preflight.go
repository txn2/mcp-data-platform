package tilepage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/inproc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

const (
	headerAccept      = "Accept"
	headerLanguage    = "Accept-Language"
	headerBotCheck    = "X-Bot-Check"
	headerOrigin      = "Origin"
	headerAllowOrigin = "Access-Control-Allow-Origin"
	headerAskMethod   = "Access-Control-Request-Method"
	headerAskHeaders  = "Access-Control-Request-Headers"
)

// preflightHeaders are the request headers a preflight to an endpoint at the
// platform's address is sent with. As with pageHeaders, no cookie, credential
// or viewer token is among them.
var preflightHeaders = []string{headerOrigin, headerAskMethod, headerAskHeaders}

// maxPreflightAnswer bounds the answer of a preflight.
const maxPreflightAnswer = 1 << 20

// request is one in-process call of a platform route for a captured page.
type request struct {
	method string
	url    *url.URL
	header http.Header
	// pass are the headers of header the route is sent; every other is left
	// out.
	pass  []string
	limit int64
}

// call makes in under rctx, which holds nothing of the person capturing,
// ended when ctx, the capture, does. A redirect is the page's to follow.
func (c CaptureRoutes) call(ctx, rctx context.Context, in request) headless.File {
	rctx, cancel := context.WithTimeout(rctx, routeTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	req := httptest.NewRequestWithContext(rctx, in.method, in.url.RequestURI(), http.NoBody)
	req.Header = http.Header{}
	for _, h := range in.pass {
		if v := in.header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	rec := inproc.NewRecorder(in.limit)
	c.Routes.ServeHTTP(rec, req)
	if rec.Over() {
		return headless.File{Status: http.StatusRequestEntityTooLarge}
	}
	return headless.RouteFile(rec.Code(), rec.Header(), rec.Body.Bytes())
}

// endpointAt is u as an endpoint a captured page may ask, with the
// viewer's parameters removed: a path that is /endpoints/<name> or below it
// as sent. One that would clean to another path, holds an encoded slash, or
// names a preview or an environment is none.
func (c CaptureRoutes) endpointAt(u *url.URL) (*url.URL, bool) {
	escaped := strings.ToLower(u.EscapedPath())
	if c.Routes == nil || strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(u.Path, `\`) {
		return nil, false
	}
	name, ok := strings.CutPrefix(u.Path, endpointsPrefix)
	if !ok || name == "" || name[0] == '_' || path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
		return nil, false
	}
	return asNobody(u), true
}

// asOwn is header as the page sends it from origin, the address it is
// captured as, and false for a request that is not the page's own: one of a
// frame of another site, or of a page with no address.
func asOwn(header http.Header, origin string) (http.Header, bool) {
	out := AsPage(header, origin)
	return out, origin != "" && out.Get(headerOrigin) == origin
}

// Preflight answers what a browser asks an endpoint at the platform's address
// before a request a page captured as origin makes (#3186), as the endpoint's
// allowed_origins decide; false for any other path or page. It is called as
// nobody with every write refused.
func (c CaptureRoutes) Preflight(ctx context.Context, u *url.URL, header http.Header, origin string) (headless.File, bool) {
	at, ok := c.endpointAt(u)
	if !ok {
		return headless.File{}, false
	}
	asked, ok := asOwn(header, origin)
	if !ok {
		return headless.File{}, false
	}
	f := c.call(ctx, scriptsession.WithNoWrites(context.Background()), request{
		method: http.MethodOptions, url: at, header: asked, pass: preflightHeaders, limit: maxPreflightAnswer,
	})
	if f.Header[headerAllowOrigin] != origin && f.Status != http.StatusNotFound {
		f.Reason = unlisted(origin)
	}
	return BackToPage(f, origin, header.Get(headerOrigin)), true
}
