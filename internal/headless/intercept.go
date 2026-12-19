package headless

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// forwardedRequestHeaders are the headers of a paused request passed on to a
// public server. A public module CDN chooses what to serve by the browser's
// Accept and User-Agent, and a CORS server reflects Origin; nothing a browser
// would hold for a user -- cookies, credentials -- exists in a fresh context,
// and none is forwarded.
var forwardedRequestHeaders = []string{"Accept", "Accept-Language", "User-Agent", "Origin", "Range"}

// forwardedResponseHeaders are the headers of a public response the page is
// given. Content-Type and Location make the response what it is; the CORS and
// resource-policy headers decide whether a cross-origin module script or font
// may be used at all. Content-Encoding is not among them: the client
// decompresses what it asked to be compressed.
var forwardedResponseHeaders = []string{
	"Content-Type", "Location",
	"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Allow-Headers",
	"Access-Control-Allow-Methods", "Access-Control-Expose-Headers",
	"Cross-Origin-Resource-Policy", "Timing-Allow-Origin",
}

// pausedRequest is the part of a Fetch.requestPaused event a decision needs.
type pausedRequest struct {
	RequestID string `json:"requestId"`
	FrameID   string `json:"frameId"`
	// ResourceType is what the browser is loading the URL as: Document,
	// Stylesheet, Script, Font, Image and so on.
	ResourceType string `json:"resourceType"`
	Request      struct {
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
		// The body of a write (#3113): its entries when the browser gives
		// them, base64, else postData as text. hasPostData with neither is a
		// body the browser did not hand over.
		PostData        string `json:"postData"`
		HasPostData     bool   `json:"hasPostData"`
		PostDataEntries []struct {
			Bytes string `json:"bytes"`
		} `json:"postDataEntries"`
	} `json:"request"`
}

// MaxWriteBody bounds the body of a write a page makes that Write is asked to
// answer (#3113).
const MaxWriteBody = 1 << 20

// body is the paused request's body, false when it is larger than
// MaxWriteBody or was not handed over.
func (p pausedRequest) body() ([]byte, bool) {
	r := p.Request
	if len(r.PostDataEntries) == 0 {
		if r.HasPostData && r.PostData == "" {
			return nil, false
		}
		return []byte(r.PostData), len(r.PostData) <= MaxWriteBody
	}
	var out []byte
	for _, e := range r.PostDataEntries {
		b, err := base64.StdEncoding.DecodeString(e.Bytes)
		if err != nil || len(out)+len(b) > MaxWriteBody {
			return nil, false
		}
		out = append(out, b...)
	}
	return out, true
}

// answer resolves one paused request: a file of the page's own origin, a
// public resource fetched through the guard, or a refusal. Nothing is ever
// continued to the browser's own network.
func (rs *render) answer(m message) {
	var p pausedRequest
	if json.Unmarshal(m.Params, &p) != nil || p.RequestID == "" {
		return
	}
	done := rs.track()
	defer done()
	rs.drawn.asked(m.SessionID, p, rs.host)
	ctx, cancel := context.WithTimeout(context.Background(), publicFetchTimeout+disposeTimeout)
	defer cancel()

	u, err := url.Parse(p.Request.URL)
	if err != nil {
		rs.refuse(ctx, m.SessionID, p.RequestID)
		return
	}
	if !reads(p.Request.Method) {
		rs.answerWrite(ctx, pausedAt{m.SessionID, p.RequestID}, p, u)
		return
	}
	// A file is read and sent within the process's answer budget (#2721):
	// the wait for room is part of the request's time.
	b, err := rs.r.take(ctx)
	if err != nil {
		rs.fail(ctx, m.SessionID, p.RequestID)
		return
	}
	defer b.release()
	clampRange(p.Request.Headers)
	switch {
	case rs.substitute(ctx, b, pausedAt{m.SessionID, p.RequestID}, u, requestHeader(p.Request.Headers)):
	case strings.EqualFold(u.Host, rs.host):
		rs.serveOwn(ctx, b, pausedAt{m.SessionID, p.RequestID}, rs.page.target(u), requestHeader(p.Request.Headers))
	case rs.r.public != nil && fetchable(u, p.Request.Method):
		rs.servePublic(ctx, b, m.SessionID, p)
	default:
		rs.refuse(ctx, m.SessionID, p.RequestID)
	}
}

// substitute answers a request the page's Substitute claims, and reports
// whether it did. The document at the page's own root is never substituted.
func (rs *render) substitute(ctx context.Context, b *budget, at pausedAt, u *url.URL, header http.Header) bool {
	own := strings.EqualFold(u.Host, rs.host)
	if rs.page.Substitute == nil || (own && rs.page.Address == "" && (u.Path == "/" || u.Path == "")) {
		return false
	}
	f, ok := rs.page.Substitute(u, own, header)
	if !ok {
		return false
	}
	rs.fulfill(ctx, b, at.session, at.requestID, ownReply(f))
	return true
}

// fetchable reports whether a request is one the platform may make on the
// page's behalf: a read of an http or https URL.
func fetchable(u *url.URL, method string) bool {
	web := u.Scheme == "http" || u.Scheme == schemeHTTPS
	return web && reads(method)
}

// reads reports whether method only reads.
func reads(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

// refuseWrite answers a request that would change something. A page being
// drawn reads and changes nothing (#2747): its own origin answers 405, which
// is what the page's script sees, and no Files or Substitute answer is asked
// for, so a write never reaches what serves the page (a site's endpoints run
// for a tile). Any other origin is refused as the public fetch refuses it.
// Either is listed as failed saying which request it was (#3074).
func (rs *render) refuseWrite(ctx context.Context, at pausedAt, method string, u *url.URL) {
	reason := WriteRefused(method)
	if !strings.EqualFold(u.Host, rs.host) {
		rs.drawn.answered(at.session, at.requestID, 0, reason)
		_ = rs.c.call(ctx, at.session, "Fetch.failRequest", map[string]any{keyRequestID: at.requestID, keyErrorReason: "BlockedByClient"}, nil) //nolint:errcheck // see fulfill
		return
	}
	rs.fulfill(ctx, nil, at.session, at.requestID, reply{
		status:  http.StatusMethodNotAllowed,
		headers: map[string]string{"Content-Type": "text/plain; charset=utf-8", "Allow": "GET, HEAD"},
		body:    []byte("a page being drawn reads and changes nothing"),
		reason:  reason,
	})
}

// preflight reports whether the request is what a browser asks another origin
// before a request: no script can set the header that says so.
func (p pausedRequest) preflight() bool {
	return p.Request.Method == http.MethodOptions && headerValue(p.Request.Headers, "Access-Control-Request-Method") != ""
}

// answerWrite answers a write through Page.Write when it takes it (#3113),
// and a preflight through Page.Preflight (#3186); refused otherwise, as every
// write was before.
func (rs *render) answerWrite(ctx context.Context, at pausedAt, p pausedRequest, u *url.URL) {
	if !rs.writeThrough(ctx, at, p, u) {
		rs.refuseWrite(ctx, at, p.Request.Method, u)
	}
}

// askPage is the page's answer to a write or a preflight, false for one it
// declines: a page with no Write, a body that was not handed over or is too
// large, and a write Write declines.
func (rs *render) askPage(p pausedRequest, u *url.URL) (File, bool) {
	own, header := strings.EqualFold(u.Host, rs.host), requestHeader(p.Request.Headers)
	if p.preflight() {
		if own || rs.page.Preflight == nil {
			return File{}, false
		}
		return rs.page.Preflight(u, header)
	}
	if rs.page.Write == nil {
		return File{}, false
	}
	body, ok := p.body()
	if !ok {
		return File{}, false
	}
	return rs.page.Write(p.Request.Method, u, own, header, body)
}

// writeThrough answers a write or a preflight as the page does, and reports
// whether it did.
func (rs *render) writeThrough(ctx context.Context, at pausedAt, p pausedRequest, u *url.URL) bool {
	f, ok := rs.askPage(p, u)
	if !ok {
		return false
	}
	b, err := rs.r.take(ctx)
	if err != nil {
		rs.fail(ctx, at.session, at.requestID)
		return true
	}
	defer b.release()
	rs.fulfill(ctx, b, at.session, at.requestID, ownReply(f))
	return true
}

// WriteRefused is why a request that would change something was not sent: a
// page being drawn reads and changes nothing.
func WriteRefused(method string) string {
	m := strings.ToUpper(method)
	if len(m) > maxMethodText || strings.ContainsFunc(m, func(r rune) bool { return r < 'A' || r > 'Z' }) {
		m = "write"
	}
	return "not sent: a page being captured makes no " + m + " request"
}

// maxMethodText bounds a method named in a failed list.
const maxMethodText = 10

// serveOwn answers a request on the page's own origin: the document at the
// root, a file the page declared, or a 404.
func (rs *render) serveOwn(ctx context.Context, b *budget, at pausedAt, path string, header http.Header) {
	session, requestID := at.session, at.requestID
	if rs.page.Address == "" && (path == "/" || path == "") {
		rs.fulfill(ctx, b, session, requestID, reply{status: http.StatusOK, headers: map[string]string{"Content-Type": "text/html; charset=utf-8"}, body: rs.page.Document})
		return
	}
	if rs.page.Files != nil {
		if f, ok := rs.page.Files(path, header); ok {
			if f.Status >= http.StatusInternalServerError {
				rs.noteOwnFailure(path, f.Status)
			}
			rs.fulfill(ctx, b, session, requestID, ownReply(f))
			return
		}
	}
	rs.fulfill(ctx, b, session, requestID, reply{status: http.StatusNotFound, headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}, body: []byte("not found")})
}

// pausedAt names one paused request: the session it was paused in and its id.
type pausedAt struct{ session, requestID string }

// requestHeader is a paused request's headers as an http.Header.
func requestHeader(h map[string]string) http.Header {
	out := make(http.Header, len(h))
	for k, v := range h {
		out.Set(k, v)
	}
	return out
}

// routeResponseHeaders are the headers of a platform route's answer a page is
// given beside its type: where a redirect sends it, what a ranged read is
// checked by, and what a read from a sandboxed frame, whose origin is opaque,
// needs to be allowed at all.
var routeResponseHeaders = []string{
	"Location", "Content-Range", "Accept-Ranges", "ETag", "Cache-Control",
	"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Expose-Headers",
	"Access-Control-Allow-Headers", "Access-Control-Allow-Methods",
}

// RouteFile is a platform route's in-process answer as a file of the page's
// own origin: its status, body and type, and the headers a page reads it by.
func RouteFile(status int, header http.Header, body []byte) File {
	f := File{Body: body, ContentType: header.Get("Content-Type"), Status: status, Header: map[string]string{}}
	for _, h := range routeResponseHeaders {
		if v := header.Get(h); v != "" {
			f.Header[h] = v
		}
	}
	return f
}

// ownReply is the response to a file of the page's own origin.
func ownReply(f File) reply {
	status := f.Status
	if status == 0 {
		status = http.StatusOK
	}
	headers := make(map[string]string, len(f.Header))
	maps.Copy(headers, f.Header)
	headers["Content-Type"] = f.ContentType
	return reply{status: status, headers: headers, body: f.Body, reason: f.Reason}
}

// servePublic fetches a public resource through the guarded client and hands
// the page its response. Redirects are handed to the page rather than
// followed, so each hop is a new request that is paused and vetted in turn and
// a module resolves its relative imports against the address it was served
// from.
func (rs *render) servePublic(ctx context.Context, b *budget, session string, p pausedRequest) {
	if r, ok := rs.r.cache.get(p); ok {
		rs.fulfill(ctx, b, session, p.RequestID, r)
		return
	}
	fctx, cancel := context.WithTimeout(ctx, publicFetchTimeout)
	defer cancel()
	req, err := publicRequest(fctx, p)
	if err != nil {
		rs.refuse(ctx, session, p.RequestID)
		return
	}
	res, err := rs.r.public.Do(req) // #nosec G107 G704 -- every dial passes the egress guard the caller built this client with
	if err != nil {
		var blocked *egressguard.BlockedError
		if errors.As(err, &blocked) {
			rs.refuse(ctx, session, p.RequestID)
			return
		}
		rs.noteMissing(p, "it could not be fetched")
		rs.fail(ctx, session, p.RequestID)
		return
	}
	defer res.Body.Close() //nolint:errcheck // read-only response
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxFileBytes+1))
	if err != nil || len(body) > MaxFileBytes {
		rs.noteMissing(p, "it could not be read")
		rs.fail(ctx, session, p.RequestID)
		return
	}
	if transient(res.StatusCode) {
		rs.noteMissing(p, "its server answered "+strconv.Itoa(res.StatusCode))
	}
	r := reply{status: res.StatusCode, headers: publicHeaders(res.Header), body: body}
	rs.r.cache.put(p, r, res.Header.Get("Cache-Control"))
	rs.fulfill(ctx, b, session, p.RequestID, r)
}

// publicRequest is the request the platform makes for a paused public one,
// with the request headers a public server chooses its answer by.
func publicRequest(ctx context.Context, p pausedRequest) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, p.Request.Method, p.Request.URL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("headless: building the public request: %w", err)
	}
	for _, h := range forwardedRequestHeaders {
		if v := headerValue(p.Request.Headers, h); v != "" {
			req.Header.Set(h, v)
		}
	}
	return req, nil
}

// publicHeaders are the headers of a public response the page is given.
func publicHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for _, name := range forwardedResponseHeaders {
		if v := h.Get(name); v != "" {
			out[name] = v
		}
	}
	return out
}

// transient reports whether a public server's status says it may answer if
// asked again: it was overloaded or failing, not telling the document the file
// does not exist.
func transient(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

// neededTypes are the loads a document cannot be drawn as written without: a
// page whose stylesheet, script or module did not arrive draws unstyled or
// not at all (#2122). A font is not among them, since a page in its fallback
// face is still the page (#2062), nor an image, which the document's own
// failure handling draws around.
var neededTypes = map[string]bool{"Stylesheet": true, "Script": true}

// noteMissing records a public file the document needed and did not get,
// for a page that asked to fail on one.
func (rs *render) noteMissing(p pausedRequest, why string) {
	if !rs.page.RequireSubresources || !neededTypes[p.ResourceType] {
		return
	}
	rs.mu.Lock()
	rs.missing = append(rs.missing, strings.ToLower(p.ResourceType)+" "+ListedURL(p.Request.URL, rs.host)+" ("+why+")")
	rs.mu.Unlock()
}

// noteOwnFailure records a file the page declared that the platform could not
// serve, for a page that asked to fail on one: a font, an image or a script
// the document references drawn without because storage was slow is not the
// document as it stands, whatever its type (#2218).
func (rs *render) noteOwnFailure(path string, status int) {
	if !rs.page.RequireSubresources {
		return
	}
	rs.mu.Lock()
	rs.missing = append(rs.missing, fmt.Sprintf("%s (the platform answered %d)", ListedURL(path, rs.host), status))
	rs.mu.Unlock()
}

// missingFiles is the error a render whose page needed a public file it did
// not get ends with, wrapping ErrIncomplete, or nil.
func (rs *render) missingFiles() error {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.missing) == 0 {
		return nil
	}
	return fmt.Errorf("headless: %d file(s) the document needs could not be fetched: %s: %w",
		len(rs.missing), strings.Join(rs.missing, "; "), ErrIncomplete)
}

// headerValue reads a header from the case-preserving map the browser sends.
func headerValue(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// reply is the response a paused request is fulfilled with.
type reply struct {
	status  int
	headers map[string]string
	body    []byte
	// reason is why the file failed, for the Shot's own list of them.
	reason string
}

// fulfill sends r as the answer to a paused request, within b: what b holds
// past the body's size is given back first. The body is written as base64
// once, straight into the message the connection sends (#2721): a string of
// it and two encodings around it held a file four times over.
func (rs *render) fulfill(ctx context.Context, b *budget, session, requestID string, r reply) {
	b.fit(len(r.body))
	rs.drawn.answered(session, requestID, r.status, r.reason)
	entries := make([]header, 0, len(r.headers))
	for k, v := range r.headers {
		entries = append(entries, header{Name: k, Value: v})
	}
	head, err := json.Marshal(fulfillParams{RequestID: requestID, ResponseCode: r.status, ResponseHeaders: entries})
	if err != nil {
		return
	}
	// The body is at most MaxFileBytes, or a document the tile worker's
	// source bounds held, so the size cannot overflow; it is a capacity hint.
	params := paramsWriter{size: frameOverhead + len(head) + base64.StdEncoding.EncodedLen(len(r.body)), write: func(dst []byte) []byte {
		dst = append(dst, head[:len(head)-1]...)
		dst = append(dst, `,"body":"`...)
		dst = base64.StdEncoding.AppendEncode(dst, r.body)
		return append(dst, `"}`...)
	}}
	_ = rs.c.callWith(ctx, session, "Fetch.fulfillRequest", params, nil) //nolint:errcheck // a request whose page is gone has nobody to answer
}

// header is one response header of Fetch.fulfillRequest.
type header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// fulfillParams is Fetch.fulfillRequest without its body, which fulfill
// writes after it.
type fulfillParams struct {
	RequestID       string   `json:"requestId"`
	ResponseCode    int      `json:"responseCode"`
	ResponseHeaders []header `json:"responseHeaders"`
}

// refuse fails a request the page is not allowed to make.
func (rs *render) refuse(ctx context.Context, session, requestID string) {
	rs.drawn.answered(session, requestID, 0, "refused")
	_ = rs.c.call(ctx, session, "Fetch.failRequest", map[string]any{keyRequestID: requestID, keyErrorReason: "BlockedByClient"}, nil) //nolint:errcheck // see fulfill
}

// fail fails a request the platform tried and could not complete.
func (rs *render) fail(ctx context.Context, session, requestID string) {
	rs.drawn.answered(session, requestID, 0, "could not be fetched")
	_ = rs.c.call(ctx, session, "Fetch.failRequest", map[string]any{keyRequestID: requestID, keyErrorReason: "Failed"}, nil) //nolint:errcheck // see fulfill
}
