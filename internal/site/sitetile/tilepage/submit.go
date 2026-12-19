package tilepage

import (
	"bytes"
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
	headerContentType = "Content-Type"
	headerBotCheck    = "X-Bot-Check"
	headerOrigin      = "Origin"
	headerAllowOrigin = "Access-Control-Allow-Origin"
	headerAskMethod   = "Access-Control-Request-Method"
	headerAskHeaders  = "Access-Control-Request-Headers"
)

// submitHeaders are the request headers a write to an endpoint at the
// platform's address is sent with, and preflightHeaders a preflight. As with
// pageHeaders, no cookie, credential or viewer token is among them.
var (
	submitHeaders    = []string{headerContentType, headerAccept, headerLanguage, headerOrigin, headerBotCheck}
	preflightHeaders = []string{headerOrigin, headerAskMethod, headerAskHeaders}
)

// request is one in-process call of a platform route for a captured page.
type request struct {
	method string
	url    *url.URL
	header http.Header
	// pass are the headers of header the route is sent; every other is left
	// out.
	pass  []string
	body  []byte
	limit int64
}

// call makes in under rctx, which holds nothing of the person capturing,
// ended when ctx, the capture, does. A redirect is the page's to follow.
func (c CaptureRoutes) call(ctx, rctx context.Context, in request) headless.File {
	rctx, cancel := context.WithTimeout(rctx, routeTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	req := httptest.NewRequestWithContext(rctx, in.method, in.url.RequestURI(), bytes.NewReader(in.body))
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

// endpointAt is u as an endpoint a captured page may write to, with the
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
	f, _ := c.asks(ctx, at, asked, origin)
	return BackToPage(f, origin, header.Get(headerOrigin)), true
}

// asks is the endpoint's answer to a preflight from origin, and whether it
// answers requests from there.
func (c CaptureRoutes) asks(ctx context.Context, at *url.URL, header http.Header, origin string) (headless.File, bool) {
	f := c.call(ctx, scriptsession.WithNoWrites(context.Background()), request{
		method: http.MethodOptions, url: at, header: header, pass: preflightHeaders, limit: maxWriteAnswer,
	})
	if f.Header[headerAllowOrigin] == origin {
		return f, true
	}
	if f.Status != http.StatusNotFound {
		f.Reason = "this endpoint does not answer requests from " + origin
	}
	return f, false
}

// Submission is a write a captured page makes.
type Submission struct {
	Method string
	URL    *url.URL
	Header http.Header
	Body   []byte
}

// Submit sends a write a page captured as origin makes to an endpoint at the
// platform's address (#3186), as a visitor's browser there sends it: as
// nobody, with origin as its Origin, the endpoint's bot check, rate limits and
// body limit applying. The endpoint's allowed_origins decide whatever the page
// sends, so a write a browser sends without asking first reaches no endpoint
// that does not list origin. made is the write as it is listed, nil when none
// was made; ok is false for any other path, page or method.
func (c CaptureRoutes) Submit(ctx context.Context, in Submission, origin string) (f headless.File, made *Write, ok bool) {
	at, ok := c.endpointAt(in.URL)
	if !ok || in.Method == http.MethodOptions {
		return headless.File{}, nil, false
	}
	sent, ok := asOwn(in.Header, origin)
	if !ok {
		return headless.File{}, nil, false
	}
	if f, listed := c.asks(ctx, at, http.Header{headerOrigin: {origin}, headerAskMethod: {in.Method}}, origin); !listed {
		return f, nil, true
	}
	f = c.call(ctx, context.Background(), request{method: in.Method, url: at, header: sent, pass: submitHeaders, body: in.Body, limit: maxWriteAnswer})
	return BackToPage(f, origin, in.Header.Get(headerOrigin)), &Write{Method: in.Method, Endpoint: at.Path, Status: f.Status}, true
}

// challenge answers a bot check's challenge for a page whose writes run, so
// its form can answer the check as a visitor's does.
func (t tile) challenge(u *url.URL, header http.Header) (headless.File, bool) {
	if t.writes == nil || t.capture.Routes == nil || u.EscapedPath() != botCheckChallenge {
		return headless.File{}, false
	}
	f := t.capture.read(t.ctx, asNobody(u), AsPage(header, t.origin))
	return BackToPage(f, t.origin, header.Get(headerOrigin)), true
}
