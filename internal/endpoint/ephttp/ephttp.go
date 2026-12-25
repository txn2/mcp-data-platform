// Package ephttp is the HTTP surface of endpoints (#2174): every request to
// /endpoints/{name}/... and the bot check a bot_check one is answered behind
// (/botcheck/challenge, /environments/{env}/botcheck/challenge and
// /botcheck/solver.js).
//
// An authenticated endpoint answers a platform API key or a browser session
// its callers list names, and the identity the platform found is what the
// handler reads as req.caller; it never comes from the request body. A public
// endpoint answers anyone. A bot_check endpoint answers a request carrying an
// answer to the bot check it names in the X-Bot-Check header, or one with
// none to a method it does not check (#2259).
//
// These routes answer their own cross-origin requests from each binding's
// allowed origins; the platform's CORS layer leaves them alone. A binding's
// ip_rate_limit counts each client address (#2556), read through the
// trusted-proxy resolver, so a forged X-Forwarded-For escapes nothing; the
// other limits count the endpoint and an authenticated caller.
package ephttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/reqlog"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprefusal"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// The routes.
const (
	// PathPrefix is every endpoint's prefix; a request's path is
	// /endpoints/{name} and what follows it.
	PathPrefix = "/endpoints/"
	// EnvironmentPrefix is where an application endpoint answers in an
	// environment other than its last (#2696):
	// /environments/{env}/endpoints/{name}/...
	// epbinding.EnvironmentPrefix is the same, for the URLs epaddr writes;
	// a literal here so the route table can be read from the source.
	EnvironmentPrefix = "/environments/"
	// BotCheckPrefix is the bot check's routes.
	BotCheckPrefix = "/botcheck/"

	challengePath = BotCheckPrefix + "challenge"
	solverPath    = BotCheckPrefix + "solver.js"
)

// challengeKey is the bucket an endpoint's challenges are counted in.
const challengeKey = "challenge"

// HeaderBotCheck carries a public request's bot check answer.
const HeaderBotCheck = "X-Bot-Check"

// allowedRequestHeaders are the headers a cross-origin request may send.
const allowedRequestHeaders = "Content-Type, Authorization, X-API-Key, " + HeaderBotCheck + ", " + epform.ViewerHeader + ", " + epform.SendHeader

// originOpaque is the Origin a sandboxed frame's requests carry. A form
// embedded in an asset is framed with the asset's sandbox, so its page's
// requests to the form carry it (#2177); a form answers it, never with
// credentials.
const originOpaque = "null"

const (
	headerCacheControl = "Cache-Control"
	logKeyError        = "error"
)

// contentPolicy is what every endpoint answer is held to: whatever the
// handler returns renders as an opaque document that runs no script against
// the platform's origin.
const contentPolicy = "default-src 'none'; sandbox"

// Runner is what serves a resolved endpoint.
type Runner interface {
	Resolve(ctx context.Context, name string) (*eprun.Target, error)
	Serve(ctx context.Context, t *eprun.Target, req eprun.Request) eprun.Response
}

// Checker issues and verifies the named bot checks.
type Checker interface {
	Issue(ctx context.Context, check, endpoint string) (botcheck.Challenge, error)
	Verify(ctx context.Context, check, endpoint, answer string) error
}

// ErrForbidden is what Authenticate returns for a credential that was
// presented and refused for a reason other than its absence (a browser
// session without its CSRF token), which is answered 403 rather than 401.
var ErrForbidden = errors.New("the request's credential was refused")

// ErrUnavailable is what Authenticate returns for a credential that could not
// be checked, answered 503 so that the caller tries again with it.
var ErrUnavailable = errors.New("the request's credential could not be checked just now; try again in a moment")

// PersonRefusedError is ErrForbidden for a person who is signed in, so that a page
// can say as whom.
type PersonRefusedError struct{ Email, Why string }

func (e PersonRefusedError) Error() string { return e.Why + ": " + ErrForbidden.Error() }

// Unwrap is ErrForbidden.
func (PersonRefusedError) Unwrap() error { return ErrForbidden }

// Handler answers the routes.
type Handler struct {
	Runner  Runner
	Checker Checker
	// Authenticate is who sent the request: a browser session or an API key,
	// with the persona its roles resolve to and the key's name.
	// Nil caller and nil error is nobody.
	Authenticate func(r *http.Request) (*eprun.Caller, error)
	// Refused counts a request refused before its handler ran, by endpoint
	// and reason (#2208). Nil counts nothing.
	Refused func(endpointID, reason string)
	// Identity is who an application environment's own identity provider
	// signed in (#2878), for an application endpoint; nil answers none.
	Identity AppIdentity
	// ViewerKey opens the viewer token an authenticated form embedded in an
	// asset is sent with (epform.ViewerKey, #2177); nil honors none.
	ViewerKey []byte
	// SiteOrigins are the origins of the sites an application holds (#2518),
	// which its public and bot_check endpoints answer without listing them;
	// nil adds none.
	SiteOrigins func(ctx context.Context, applicationID string) []string
	// Clients reads a request's client address with server.trusted_proxies
	// (#2556); nil trusts no proxy and reads the peer's address.
	Clients *ratelimit.Resolver

	endpointLimits limiters
	callerLimits   limiters
	ipLimits       limiters
}

// peerOnly is the resolver a handler with no Clients reads addresses with:
// it trusts no proxy. An empty list never fails.
var peerOnly, _ = ratelimit.NewResolver(nil)

// clientIP is the request's client address.
func (h *Handler) clientIP(r *http.Request) string {
	if h.Clients == nil {
		return peerOnly.ClientIP(r)
	}
	return h.Clients.ClientIP(r)
}

// Mount registers the routes on mux.
func (h *Handler) Mount(mux *http.ServeMux) {
	mux.Handle(PathPrefix+"{name}", h)
	mux.Handle(PathPrefix+"{name}/{rest...}", h)
	mux.Handle(EnvironmentPrefix+"{env}"+PathPrefix+"{name}", h)
	mux.Handle(EnvironmentPrefix+"{env}"+PathPrefix+"{name}/{rest...}", h)
	mux.HandleFunc("GET "+challengePath, h.challenge)
	mux.HandleFunc("OPTIONS "+challengePath, h.challenge)
	mux.HandleFunc("GET "+EnvironmentPrefix+"{env}"+challengePath, h.challenge)
	mux.HandleFunc("OPTIONS "+EnvironmentPrefix+"{env}"+challengePath, h.challenge)
	mux.HandleFunc("GET "+solverPath, ServeSolver)
}

// Raw serves a request under /endpoints/ whose path has an empty or a dot
// segment from the path as sent, so the endpoint's router answers it as it
// does on a page origin: such a segment matches nothing and is answered 404
// without the handler running. A ServeMux would first redirect it to the
// cleaned path and then run the handler there (#2628). Every other request
// goes to next.
func (h *Handler) Raw(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after, ok := strings.CutPrefix(r.URL.Path, PathPrefix)
		if !ok || !unclean(after) {
			next.ServeHTTP(w, r)
			return
		}
		name, rest, _ := strings.Cut(after, "/")
		if rest != "" || strings.HasSuffix(after, "/") {
			rest = "/" + rest
		}
		h.serve(w, r, name, rest)
	})
}

// unclean reports a path with an empty, "." or ".." segment, a trailing
// slash aside: what a ServeMux redirects.
func unclean(p string) bool {
	for seg := range strings.SplitSeq(strings.TrimSuffix(p, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// PageRoute is a request to an application's endpoint on its page origin
// (#2517): the endpoint, the application it must belong to, and the identity
// that origin carries in place of the portal's.
type PageRoute struct {
	Application string
	// Environment is the application environment the endpoint runs in, ""
	// for the last: a site environment's host names the one of its own name
	// (#2709), the application's own page origin none.
	Environment string
	Name        string
	Rest        string
	// Nonce is this response's inline-script nonce.
	Nonce string
	// Caller is who the page origin's viewer cookie names; nil and nil is
	// nobody. Neither a portal session nor an API key is read there.
	Caller func(r *http.Request) (*eprun.Caller, error)
	// SignIn sends a browser with no viewer to sign in, for a page.
	SignIn func(w http.ResponseWriter, r *http.Request)
	// Refuse answers a refusal of the platform's with a page (#3537) and
	// reports whether it did; nil, or false, answers the JSON every endpoint
	// answers.
	Refuse func(w http.ResponseWriter, r *http.Request, status int, why error) bool
	// CookiePrefix is what the application's cookies are written under on
	// this origin (#2555): eprun.CookiePrefixSecure over https,
	// eprun.CookiePrefixPlain over http, "" where a handler reads and sets
	// none. Secure says the origin is https.
	CookiePrefix string
	Secure       bool
	// CookiesWithheld is true for a request that changes something and does
	// not prove it came from this origin: it reaches the handler with no
	// cookies, so a forged request from another site carries no session.
	CookiesWithheld bool
}

type pageKey struct{}

func pageOf(r *http.Request) *PageRoute {
	p, _ := r.Context().Value(pageKey{}).(*PageRoute)
	return p
}

// refuse answers a refusal of the platform's: why is what a program is told,
// or, joined to it, what the refusal was.
func refuse(w http.ResponseWriter, r *http.Request, status int, says string, why ...error) {
	if page := pageOf(r); page != nil && page.Refuse != nil && page.Refuse(w, r, status, errors.Join(append(why, errors.New(says))...)) {
		return
	}
	httpjson.WriteError(w, status, says)
}

// ServePage answers one request on an application's page origin. An endpoint
// of another application answers as if it did not exist.
func (h *Handler) ServePage(w http.ResponseWriter, r *http.Request, route PageRoute) {
	h.serveIn(w, r.WithContext(context.WithValue(r.Context(), pageKey{}, &route)), route.Environment, route.Name, route.Rest)
}

// ServeHTTP answers one request to an endpoint.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest := ""
	if v := r.PathValue("rest"); v != "" {
		rest = "/" + v
	}
	h.serveIn(w, r, r.PathValue("env"), r.PathValue("name"), rest)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, name, rest string) {
	h.serveIn(w, r, "", name, rest)
}

// envResolver resolves an endpoint in an application environment
// (eprun.Runner).
type envResolver interface {
	ResolveIn(ctx context.Context, name, env string) (*eprun.Target, error)
}

func (h *Handler) serveIn(w http.ResponseWriter, r *http.Request, env, name, rest string) {
	t, ok := h.resolve(w, r, name, env)
	if !ok {
		return
	}
	page := pageOf(r)
	if page != nil && t.ApplicationID() != page.Application {
		refuse(w, r, http.StatusNotFound, "no endpoint answers at this path")
		return
	}
	b := t.Binding
	params, ok := h.routed(w, r, t, rest)
	if !ok {
		return
	}
	caller, ok := h.admitted(w, r, t)
	if !ok {
		return
	}
	body, status := readBody(w, r, b.MaxBodyBytes)
	if status == http.StatusRequestEntityTooLarge {
		h.refused(b, eprefusal.ReasonBodyLimit)
	}
	if status != 0 {
		return
	}
	// A reference a response handed to a browser comes back under the
	// deployment's scheme and reaches the script canonical (#2788).
	body = refscheme.CanonJSONBody(r.Header.Get("Content-Type"), body)
	req := eprun.Request{
		Method: r.Method, Path: r.URL.Path, Params: params, Query: handlerQuery(r),
		Header: r.Header.Clone(), Body: body, Caller: caller, ClientIP: h.clientIP(r), Cookies: requestCookies(r, page),
		Asset: h.embedded(r, t),
	}
	policy := contentPolicy
	if page != nil && b.ResponseMode == epbinding.ResponsePage {
		req.CSPNonce, policy = page.Nonce, b.PagePolicy(page.Nonce)
	}
	resp := h.Runner.Serve(r.Context(), t, req)
	setCookies(&resp, page)
	write(w, r, resp, policy)
}

// routed runs what comes before the caller is looked at: CORS, the preflight
// answer, the method, the path and the endpoint's own rate limit. It writes
// the answer and reports false when the request stops here.
func (h *Handler) routed(w http.ResponseWriter, r *http.Request, t *eprun.Target, rest string) (map[string]string, bool) {
	b := t.Binding
	if !cors(w, r, b, t.Form || h.embedded(r, t) != "", h.siteOrigin(r, t)) {
		h.refused(b, eprefusal.ReasonOrigin)
		return nil, false
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Allow", allow(b))
		w.WriteHeader(http.StatusNoContent)
		return nil, false
	}
	if !b.Answers(r.Method) {
		w.Header().Set("Allow", allow(b))
		refuse(w, r, http.StatusMethodNotAllowed, "this endpoint does not answer "+r.Method)
		return nil, false
	}
	params, ok := b.Match(rest)
	if !ok {
		refuse(w, r, http.StatusNotFound, "no endpoint answers at this path")
		return nil, false
	}
	// One client's limit is taken before the endpoint's, so a client past its
	// own spends none of everyone else's.
	if b.IPRateLimit > 0 && !h.ipLimits.allow(b.Name, b.IPRateLimit, h.client(r)) {
		h.refused(b, eprefusal.ReasonIPRateLimit)
		tooMany(w, r, b.IPRateLimit)
		return nil, false
	}
	if !h.endpointLimits.allow(b.Name, b.RateLimit, "") {
		h.refused(b, eprefusal.ReasonRateLimit)
		tooMany(w, r, b.RateLimit)
		return nil, false
	}
	return params, true
}

// resolve is the enabled endpoint name serves, writing the error response
// when there is none.
func (h *Handler) resolve(w http.ResponseWriter, r *http.Request, name, env string) (*eprun.Target, bool) {
	var t *eprun.Target
	var err error
	if env == "" {
		t, err = h.Runner.Resolve(r.Context(), name)
	} else if er, ok := h.Runner.(envResolver); ok {
		t, err = er.ResolveIn(r.Context(), name, env)
	} else {
		err = eprun.ErrNoEnvironment
	}
	switch {
	case errors.Is(err, epbinding.ErrNotFound) || errors.Is(err, eprun.ErrNoEnvironment) || (err == nil && !t.Binding.Enabled):
		refuse(w, r, http.StatusNotFound, "no endpoint answers at this path")
		return nil, false
	case err != nil:
		reqlog.Failed(r, "endpoint: resolving the endpoint failed", err)
		refuse(w, r, http.StatusInternalServerError, "the endpoint could not be read")
		return nil, false
	}
	return t, true
}

// admit decides whether the request may run: the authenticated caller among
// the endpoint's callers and within their own limit, anyone on a public
// endpoint, or the bot check a bot_check endpoint names.
func (h *Handler) admit(w http.ResponseWriter, r *http.Request, t *eprun.Target) (*eprun.Caller, bool) {
	b := t.Binding
	switch b.AuthMode {
	case epbinding.AuthAuthenticated:
		return h.authenticated(w, r, t)
	case epbinding.AuthPublic:
		return h.optional(r, t), true
	case epbinding.AuthBotCheck:
		if !h.checked(w, r, t) {
			return nil, false
		}
		return h.optional(r, t), true
	case epbinding.AuthApplication:
		return h.application(w, r, t)
	}
	refuse(w, r, http.StatusServiceUnavailable, "the endpoint's access mode is not one this platform answers")
	return nil, false
}

// checked reports whether a bot_check endpoint's request passed its check,
// writing the refusal when it did not.
func (h *Handler) checked(w http.ResponseWriter, r *http.Request, t *eprun.Target) bool {
	b := t.Binding
	if !b.Checks(r.Method) {
		return true
	}
	err := h.Checker.Verify(r.Context(), b.BotCheck, checkScope(t), r.Header.Get(HeaderBotCheck))
	switch {
	case botcheck.Refusal(err):
		h.refused(b, eprefusal.ReasonBotCheck)
		refuse(w, r, http.StatusForbidden, err.Error())
		return false
	case err != nil:
		slog.WarnContext(r.Context(), "endpoint: the bot check could not be made", logKeyError, logsan.SanitizeForLog(err.Error()))
		refuse(w, r, http.StatusServiceUnavailable, "the bot check could not be made")
		return false
	}
	return true
}

func (h *Handler) authenticated(w http.ResponseWriter, r *http.Request, t *eprun.Target) (*eprun.Caller, bool) {
	b := t.Binding
	caller, err := h.caller(r, t)
	switch {
	case errors.Is(err, ErrUnavailable):
		refuse(w, r, http.StatusServiceUnavailable, ErrUnavailable.Error())
		return nil, false
	case errors.Is(err, ErrForbidden):
		h.refused(b, eprefusal.ReasonCredential)
		refuse(w, r, http.StatusForbidden, "the request's credential was refused")
		return nil, false
	case err != nil || caller == nil:
		h.refused(b, eprefusal.ReasonCredential)
		if page := pageOf(r); page != nil && page.SignIn != nil && b.ResponseMode == epbinding.ResponsePage && r.Method == http.MethodGet {
			page.SignIn(w, r)
			return nil, false
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="endpoints"`)
		refuse(w, r, http.StatusUnauthorized, "this endpoint answers an authenticated caller: a platform API key or a browser session")
		return nil, false
	}
	if !b.Admits(epbinding.Caller{Admin: caller.Admin, Persona: caller.Persona, APIKey: caller.KeyName, APIKeyID: caller.APIKeyID}) {
		h.refused(b, eprefusal.ReasonCaller)
		refuse(w, r, http.StatusForbidden, "this endpoint does not admit this caller")
		return nil, false
	}
	if !h.callerLimits.allow(b.Name, b.CallerRateLimit, callerKey(caller)) {
		h.refused(b, eprefusal.ReasonCallerRateLimit)
		tooMany(w, r, b.CallerRateLimit)
		return nil, false
	}
	return caller, true
}

// optional is who sent a request to a public or bot_check form when they say
// (#2494): a signed-in person is served the version the script runs, a caller
// with no session the version approved for them. A credential that does not
// open is no caller, as on any public endpoint, and an endpoint that is not a
// form never asks.
func (h *Handler) optional(r *http.Request, t *eprun.Target) *eprun.Caller {
	if !t.ServesPublicly() || h.Authenticate == nil {
		return nil
	}
	caller, err := h.caller(r, t)
	if err != nil {
		return nil
	}
	return caller
}

// caller is who sent the request: the browser session or API key it carries,
// or on a form with neither, the viewer token it carries (#2177).
func (h *Handler) caller(r *http.Request, t *eprun.Target) (*eprun.Caller, error) {
	if page := pageOf(r); page != nil {
		return page.Caller(r)
	}
	if call := callOf(r); call != nil {
		return call.Caller, nil
	}
	caller, err := h.Authenticate(withoutCookies(r, t))
	if err == nil && caller == nil && t.Form && r.Header.Get(epform.ViewerHeader) != "" {
		return h.viewer(r.Header.Get(epform.ViewerHeader), t.Binding.Name)
	}
	if err == nil && caller == nil && h.embedded(r, t) != "" && r.URL.Query().Get(epform.EndpointViewerParam) != "" {
		return h.viewer(r.URL.Query().Get(epform.EndpointViewerParam), t.Binding.Name)
	}
	return caller, err
}

// withoutCookies is r for the authenticator: a form's own page says who sends
// it with a viewer token, never with the browser's session, but it sends with
// XMLHttpRequest, which cannot leave the cookies out (#3534).
func withoutCookies(r *http.Request, t *eprun.Target) *http.Request {
	if !t.Form || r.Header.Get(epform.SendHeader) == "" || r.Header.Get("Cookie") == "" {
		return r
	}
	out := r.Clone(r.Context())
	out.Header.Del("Cookie")
	return out
}

// viewer is the caller a viewer token names (#2177, #2457): who a signed-in
// person was when the platform served them the asset the form is embedded in
// or the endpoint is called from. A token that does not open is no caller.
func (h *Handler) viewer(token, endpoint string) (*eprun.Caller, error) {
	v, err := epform.OpenViewer(h.ViewerKey, endpoint, token, time.Now())
	if err != nil {
		return nil, err
	}
	return &eprun.Caller{UserID: v.UserID, Email: v.Email, AuthType: v.AuthType, Admin: v.Admin, Persona: v.Persona}, nil
}

// refused counts a refusal of a request to b.
func (h *Handler) refused(b *epbinding.Binding, reason string) {
	if h.Refused != nil {
		h.Refused(b.ID, reason)
	}
}

// readBody reads the request body up to limit, answering 413 past it. The
// status is the error it answered, zero when it read the body.
func readBody(w http.ResponseWriter, r *http.Request, limit int) (body []byte, status int) {
	if r.ContentLength > int64(limit) {
		refuse(w, r, http.StatusRequestEntityTooLarge, fmt.Sprintf("the request body is larger than the %d bytes this endpoint takes", limit))
		return nil, http.StatusRequestEntityTooLarge
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(limit)))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		refuse(w, r, http.StatusRequestEntityTooLarge, fmt.Sprintf("the request body is larger than the %d bytes this endpoint takes", limit))
		return nil, http.StatusRequestEntityTooLarge
	case err != nil:
		refuse(w, r, http.StatusBadRequest, "the request body could not be read")
		return nil, http.StatusBadRequest
	}
	return body, 0
}

// siteOrigin reports whether the request comes from a site its application
// holds. Only a public or bot_check endpoint answers one unlisted, and never
// with credentials.
func (h *Handler) siteOrigin(r *http.Request, t *eprun.Target) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || h.SiteOrigins == nil || t.Binding.AuthMode == epbinding.AuthAuthenticated {
		return false
	}
	return slices.Contains(h.SiteOrigins(r.Context(), t.ApplicationID()), origin)
}

// write sends the endpoint's response under the policy every endpoint answer
// carries. The headers are the ones the handler returned, which the runner
// has already refused the platform's own from (eprun.headersFrom: framing,
// cookies, content policy, CORS), and whatever the body is, the sandbox
// policy below serves it as an opaque document, as pkg/blobserve serves
// stored content.
func write(w http.ResponseWriter, r *http.Request, resp eprun.Response, policy string) {
	for name, values := range resp.Header {
		for _, v := range values {
			// nosemgrep: relayed-response-headers -- the handler's own response, filtered by eprun.headersFrom; see above
			w.Header().Add(name, v)
		}
	}
	w.Header().Set("Content-Security-Policy", policy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get(headerCacheControl) == "" {
		w.Header().Set(headerCacheControl, "no-store")
	}
	// Sent compressed when the caller accepts it, unless it may hold one of
	// the platform's tokens (#2655).
	body := contentenc.Respond(r, w.Header(), resp.Status, resp.Body, resp.Secret)
	w.WriteHeader(resp.Status)
	if r.Method == http.MethodHead || resp.Status == http.StatusNoContent || resp.Status == http.StatusNotModified {
		return
	}
	// #nosec G705 -- the handler's own answer, as before compression, under its content policy with nosniff; the request only chooses the encoding
	_, _ = w.Write(body)
}

// cors answers the request's cross-origin part from the binding's allowed
// origins, and reports whether to go on: a preflight from an origin the
// binding does not list is refused, and an allowed one is answered here.
// Credentials are never allowed across origins, so a browser session is
// never sent from another site; a cross-origin caller signs in with an API
// key.
func cors(w http.ResponseWriter, r *http.Request, b *epbinding.Binding, form, site bool) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	w.Header().Add("Vary", "Origin")
	listed := slices.Contains(b.AllowedOrigins, origin) || (form && origin == originOpaque) || site
	preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
	if !listed {
		if preflight {
			refuse(w, r, http.StatusForbidden, "this endpoint does not answer requests from "+logsan.SanitizeForLog(origin))
			return false
		}
		return true
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	if preflight {
		w.Header().Set("Access-Control-Allow-Methods", allow(b))
		w.Header().Set("Access-Control-Allow-Headers", allowedRequestHeaders)
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

// allow lists the methods the binding answers.
func allow(b *epbinding.Binding) string {
	methods := append([]string{}, b.Methods...)
	if slices.Contains(methods, http.MethodGet) && !slices.Contains(methods, http.MethodHead) {
		methods = append(methods, http.MethodHead)
	}
	return strings.Join(append(methods, http.MethodOptions), ", ")
}

func tooMany(w http.ResponseWriter, r *http.Request, rpm int) {
	httpobs.MarkRateLimited(r, httpobs.LimiterEndpoint)
	w.Header().Set("Retry-After", strconv.Itoa(max(1, (60+rpm-1)/rpm)))
	refuse(w, r, http.StatusTooManyRequests, "too many requests to this endpoint; wait and send it again")
}

// limiters is one token-bucket limiter per endpoint, rebuilt when the
// endpoint's limit changes. A key within one limiter is a caller.
type limiters struct {
	mu sync.Mutex
	m  map[string]*limiter
}

type limiter struct {
	l   *ratelimit.Limiter
	rpm int
}

// allow takes one request from key's bucket in name's limiter at rpm a
// minute, which a full minute's worth may arrive at once.
func (ls *limiters) allow(name string, rpm int, key string) bool {
	ls.mu.Lock()
	if ls.m == nil {
		ls.m = map[string]*limiter{}
	}
	l := ls.m[name]
	if l == nil || l.rpm != rpm {
		if l != nil {
			l.l.Close()
		}
		l = &limiter{l: ratelimit.New(ratelimit.Config{RequestsPerMinute: rpm, BurstSize: rpm}), rpm: rpm}
		ls.m[name] = l
	}
	ls.mu.Unlock()
	return l.l.Allow(key)
}

// ErrNoApplicationIdentity is an application endpoint whose script runs in no
// application environment naming an identity provider (#2878).
var ErrNoApplicationIdentity = errors.New("ephttp: no application identity provider")

const noApplicationIdentity = "this endpoint answers people an application's identity provider signs in, and its script is not part of an application environment that names one"

// AppIdentity is who an application environment's own identity provider
// signed in (#2878): its session on the application's address, or a bearer
// access token it issued for one of audiences. Nil caller and nil error is
// nobody; an error is a credential refused, saying why.
type AppIdentity interface {
	Caller(r *http.Request, appID, env string, audiences []string) (*eprun.Caller, error)
	// SignInURL is where a browser with no session is sent, coming back to
	// path.
	SignInURL(path string) string
}

// application admits a person the endpoint's application environment's
// provider signed in, and nobody else: no platform session, API key or
// persona is read (#2878).
func (h *Handler) application(w http.ResponseWriter, r *http.Request, t *eprun.Target) (*eprun.Caller, bool) {
	b := t.Binding
	if call := callOf(r); call != nil {
		call.refused = ErrApplicationCallers
		return nil, false
	}
	if h.Identity == nil {
		refuse(w, r, http.StatusServiceUnavailable, noApplicationIdentity, ErrNoApplicationIdentity)
		return nil, false
	}
	caller, err := h.Identity.Caller(r, t.ApplicationID(), t.Environment, b.TokenAudiences)
	switch {
	case errors.Is(err, ErrNoApplicationIdentity):
		refuse(w, r, http.StatusServiceUnavailable, noApplicationIdentity, ErrNoApplicationIdentity)
		return nil, false
	case errors.Is(err, ErrForbidden):
		h.refused(b, eprefusal.ReasonCredential)
		refuse(w, r, http.StatusForbidden, "the request's credential was refused")
		return nil, false
	case err != nil:
		h.refused(b, eprefusal.ReasonCredential)
		w.Header().Set("WWW-Authenticate", `Bearer realm="endpoints", error="invalid_token"`)
		refuse(w, r, http.StatusUnauthorized, "the bearer token was refused: "+err.Error())
		return nil, false
	case caller == nil:
		h.refused(b, eprefusal.ReasonCredential)
		if page := pageOf(r); page != nil && b.ResponseMode == epbinding.ResponsePage && r.Method == http.MethodGet {
			// The target is always the application's own sign-in path; only the
			// escaped return_to comes from the request.
			// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
			http.Redirect(w, r, h.Identity.SignInURL(r.URL.RequestURI()), http.StatusFound) // #nosec G710 -- the fixed sign-in path; the request URI is only its URL-encoded return_to
			return nil, false
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="endpoints"`)
		refuse(w, r, http.StatusUnauthorized, "this endpoint answers a person signed in through its application's identity provider")
		return nil, false
	}
	key := caller.Issuer + "|" + caller.Subject
	if !h.callerLimits.allow(b.Name, b.CallerRateLimit, key) {
		h.refused(b, eprefusal.ReasonCallerRateLimit)
		tooMany(w, r, b.CallerRateLimit)
		return nil, false
	}
	return caller, true
}
