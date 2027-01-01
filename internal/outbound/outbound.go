// Package outbound is the one transport chain every HTTP client the platform
// builds is made from (#1895). A request sent through it carries the
// platform's User-Agent, a client span that continues the caller's trace and
// the W3C traceparent that lets the upstream continue it, and is counted and
// timed under http_client_requests_total{kind, connection, status_class}; a
// destination the egress guard refused is counted under
// egress_blocked_total{reason} and logged once with the host sanitized.
//
// A client is built with NewClient, or an existing RoundTripper is wrapped
// with Transport when the client is someone else's to build (the oauth2
// library's token client, a websocket dialer). Nothing else in the tree
// constructs an http.Client or reaches http.DefaultClient; the Semgrep rule
// go-outbound-client refuses the shapes that would.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/siteaddr"
	"github.com/txn2/mcp-data-platform/internal/upstreamwarn"
	"github.com/txn2/mcp-data-platform/internal/useragent"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// Kind is what an outbound call is for: the kind label, a closed set.
type Kind string

// The kinds. A new client names one of these; the metric's cardinality is
// their count.
const (
	KindAPI          Kind = "api"          // an API gateway connection's upstream
	KindGraphQL      Kind = "graphql"      // a GraphQL connection's endpoint
	KindMCP          Kind = "mcp"          // an MCP gateway connection's upstream server
	KindUtil         Kind = "util"         // the util connection's public fetch
	KindSite         Kind = "site"         // a site's domain check, its migration crawl and its ACME server
	KindOAuth        Kind = "oauth"        // a token endpoint: client credentials, code exchange, refresh
	KindOIDC         Kind = "oidc"         // OIDC discovery and JWKS
	KindEmbedding    Kind = "embedding"    // the embedding provider
	KindNotification Kind = "notification" // a notification channel's webhook
	KindSpecFetch    Kind = "spec_fetch"   // an OpenAPI document fetched for a catalog
	KindPromQL       Kind = "promql"       // the PromQL proxy's Prometheus
	KindRenderer     Kind = "renderer"     // the headless renderer's DevTools endpoint
	KindBranding     Kind = "branding"     // the portal's logo fetch
	KindMaps         Kind = "maps"         // a basemap region's extract from its source build
	KindStorage      Kind = "storage"      // the object store asked which server it is (internal/platform/capacity)
	KindImport       Kind = "import"       // the DataHub a catalog import reads (internal/platform/catalogimport)
	KindBotCheck     Kind = "bot_check"    // a bot check provider's token verification (internal/botcheck)
	KindStandalone   Kind = "standalone"   // a file an asset names on another host, fetched for its standalone download (internal/standalone)
)

// The span attribute keys a client span carries beside the HTTP semantic
// conventions otelhttp emits: what the call was for, and the connection.
const (
	spanAttrKind       = "upstream.kind"
	spanAttrConnection = "mcp.connection"
)

// Options is what a client is built with.
type Options struct {
	// Kind is what the calls are for. Required.
	Kind Kind
	// Connection is the operator's connection name, or empty for a kind
	// that has none.
	Connection string
	// Base is the transport the chain is built over: a connection's TLS and
	// dial settings, an egress guard, an in-process handler. Nil is a fresh
	// http.Transport with Go's defaults, never the process-wide one, so a
	// client has its own connection pool.
	Base http.RoundTripper
	// Timeout is the client's whole-request bound; zero leaves the request
	// to its context.
	Timeout time.Duration
	// CheckRedirect is the client's redirect policy; nil refuses redirects,
	// which is what a credential-bearing or SSRF-guarded call wants.
	CheckRedirect func(req *http.Request, via []*http.Request) error
	// Redirects is the rule of a client that carries a credential and still
	// follows redirects, in place of CheckRedirect.
	Redirects Redirects
	// NoPropagation leaves the traceparent and tracestate headers off the
	// request: a connection's trace_propagation key, for an upstream that
	// rejects unknown headers or must not see the deployment's trace ids.
	NoPropagation bool
	// Metrics overrides the recorder the observability layer installed
	// (SetDefaultMetrics). Nil records through the default.
	Metrics *observability.Metrics
}

// defaultMetrics is the recorder every chain records through when its
// options name none: the platform's one Metrics, installed by the
// observability layer before any client is built. A package default rather
// than a handle threaded through fifteen construction sites, some of them
// package-level clients with no deps at all; nil records nothing.
//
// The one process-wide recorder, like the global tracer provider the span uses.
var defaultMetrics atomic.Pointer[observability.Metrics]

// SetDefaultMetrics installs the recorder every chain records through
// unless its Options name another. Nil-safe; a disabled recorder is a nil
// *Metrics and records nothing.
func SetDefaultMetrics(m *observability.Metrics) {
	defaultMetrics.Store(m)
}

// Metrics is the recorder the chain records through by default, for a
// retry loop that counts beside the requests it issues (upstream_retries_total)
// and holds no handle of its own. Nil, and nil-safe, until the observability
// layer installs one.
func Metrics() *observability.Metrics {
	return defaultMetrics.Load()
}

// NewClient builds a client over the chain.
func NewClient(o Options) *http.Client {
	check := o.CheckRedirect
	switch {
	case o.Redirects == SameOrigin:
		check = sameOrigin
	case o.Redirects == CredentialSameOrigin:
		check = credentialSameOrigin
	case check == nil:
		check = refuseRedirects
	}
	return &http.Client{
		Transport:     Transport(o.Base, o),
		Timeout:       o.Timeout,
		CheckRedirect: check,
	}
}

func refuseRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// maxRedirects is how many redirects FollowRedirects follows, net/http's own
// default.
const maxRedirects = 10

// The fresh transport a client with no base is built over: Go's defaults for
// the handshake and the idle pool, a pool of its own rather than the
// process-wide one.
const (
	tlsHandshakeTimeout   = 10 * time.Second
	idleConnectionTimeout = 90 * time.Second
	maxIdleConnections    = 10
)

// FollowRedirects is the redirect policy of a client that follows them, as a
// client with no policy would: for a logo, a renderer, a public file. A client
// that carries a credential or a guarded destination keeps the default and
// refuses, or has one of the Redirects.
func FollowRedirects(_ *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	return nil
}

// ErrOtherOrigin is a redirect that was not followed, because the request
// carries a credential and the redirect leads to another address.
var ErrOtherOrigin = errors.New("the server answered with a redirect to another address, and a credential is only sent to the address it is set for")

// otherOriginError is ErrOtherOrigin with the address the redirect leads to.
type otherOriginError struct{ to string }

func (e *otherOriginError) Error() string { return ErrOtherOrigin.Error() + " (" + e.to + ")" }

func (*otherOriginError) Unwrap() error { return ErrOtherOrigin }

// Redirects is a rule for the redirects of a client that carries a credential.
type Redirects int

const (
	// SameOrigin is for a client whose every request carries a credential: it
	// follows a redirect to the scheme, host and port the request was made to,
	// and refuses any other. A redirect from http to https is another address
	// as well: set the https one.
	SameOrigin Redirects = iota + 1
	// CredentialSameOrigin is for a client that both reads public documents,
	// whose address may have moved, and sends credentials: a request with a
	// body, an Authorization header or a cookie is held to SameOrigin, and any
	// other goes where it is sent.
	CredentialSameOrigin
)

func sameOrigin(req *http.Request, via []*http.Request) error {
	if to := siteaddr.Of(req.URL); len(via) > 0 && to != siteaddr.Of(via[0].URL) {
		return &otherOriginError{to: logsan.SanitizeForLog(to.String())}
	}
	return FollowRedirects(req, via)
}

func credentialSameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) > 0 && carriesCredential(via[0]) {
		return sameOrigin(req, via)
	}
	return FollowRedirects(req, via)
}

func carriesCredential(req *http.Request) bool {
	return (req.Method != http.MethodGet && req.Method != http.MethodHead && req.Method != "") ||
		req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != ""
}

// Transport is the chain over base: the recorder outermost, the User-Agent,
// and the otelhttp transport that opens the client span and injects the
// trace context, over base. o.Base is ignored; base is what is given.
func Transport(base http.RoundTripper, o Options) http.RoundTripper {
	if base == nil {
		base = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   tlsHandshakeTimeout,
			ExpectContinueTimeout: time.Second,
			IdleConnTimeout:       idleConnectionTimeout,
			MaxIdleConns:          maxIdleConnections,
		}
	}
	otelOpts := []otelhttp.Option{
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return string(o.Kind) + " " + observability.HTTPMethodLabel(r.Method)
		}),
		otelhttp.WithSpanOptions(trace.WithAttributes(
			attribute.String(spanAttrKind, string(o.Kind)),
			attribute.String(spanAttrConnection, o.Connection),
		)),
	}
	if o.NoPropagation {
		otelOpts = append(otelOpts, otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator()))
	}
	return &transport{
		next:       useragent.Transport(otelhttp.NewTransport(spanURL{base: base, kind: o.Kind}, otelOpts...)),
		base:       base,
		kind:       o.Kind,
		connection: o.Connection,
		metrics:    o.Metrics,
	}
}

// transport is the chain's outermost layer: it records what the layers below
// it did.
type transport struct {
	next       http.RoundTripper
	base       http.RoundTripper
	kind       Kind
	connection string
	metrics    *observability.Metrics
}

func (t *transport) recorder() *observability.Metrics {
	if t.metrics != nil {
		return t.metrics
	}
	return defaultMetrics.Load()
}

// noStateKey marks a request whose answer is not recorded as its
// connection's state.
type noStateKey struct{}

// WithoutConnectionState marks the requests made under ctx as ones whose
// answer is not their connection's state: a probe of a route the credential
// may not be meant to reach, whose caller records what the answer does say
// (#2443). Without it, a 200 from an unauthenticated root would overwrite the
// auth_failed a real call recorded.
func WithoutConnectionState(ctx context.Context) context.Context {
	return context.WithValue(ctx, noStateKey{}, true)
}

// connectionKinds are the kinds whose connection is a toolkit connection, so
// what its upstream answered is that connection's state (#1898).
//
// A read-only lookup set.
var connectionKinds = map[Kind]bool{KindAPI: true, KindGraphQL: true, KindMCP: true}

// RoundTrip sends the request through the chain and records it. The error
// is returned as the layer below produced it, so a caller's errors.As on a
// *url.Error, a *BlockedError or a timeout keeps working; the URL a
// *url.Error names is scrubbed first, so no caller that shows the error
// shows a credential the request carried in its URL (#2358).
func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	d := time.Since(start)
	_ = ScrubError(req.Context(), err)

	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	ctx := req.Context()
	m := t.recorder()
	m.RecordHTTPClientRequest(ctx, string(t.kind), t.connection, observability.HTTPStatusClass(status), d)
	if connectionKinds[t.kind] && ctx.Value(noStateKey{}) == nil {
		connstate.ObserveHTTP(string(t.kind), t.connection, status, err)
	}
	if t.kind == KindAPI && resp != nil {
		upstreamwarn.Observe(ctx, t.connection, status, resp.Header)
	}
	var blocked *egressguard.BlockedError
	if errors.As(err, &blocked) {
		m.RecordEgressBlocked(ctx, blocked.Class)
		slog.WarnContext(ctx, "egress blocked",
			"kind", string(t.kind),
			"host", logsan.SanitizeForLog(blocked.Host),
			"reason", blocked.Class)
	}
	return resp, err //nolint:wrapcheck // the layer below's error, as it is
}

// CloseIdleConnections forwards to the base transport, so a connection whose
// client is on the chain still releases its idle sockets when it is removed.
func (t *transport) CloseIdleConnections() {
	if closer, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// Unwrap is the transport the chain was built over, for a test that asserts
// on it (a dial timeout, a TLS config, an egress guard).
func (t *transport) Unwrap() http.RoundTripper { return t.base }

// Chain is what Wraps reports of a client's transport: the transport the
// chain was built over and the kind and connection it records under.
type Chain struct {
	Base       http.RoundTripper
	Kind       Kind
	Connection string
}

// Wraps reports whether rt is this package's chain, and what it carries, for
// a test that asserts on the client a package built.
func Wraps(rt http.RoundTripper) (Chain, bool) {
	t, isChain := rt.(*transport)
	if !isChain {
		return Chain{}, false
	}
	return Chain{Base: t.base, Kind: t.kind, Connection: t.connection}, true
}

// RecordBlocked counts and logs an egress refusal a caller found before any
// request was sent: a URL whose host a preflight check refused. The chain
// records the ones its dial refuses itself.
func RecordBlocked(ctx context.Context, kind Kind, host, class string) {
	defaultMetrics.Load().RecordEgressBlocked(ctx, class)
	slog.WarnContext(ctx, "egress blocked",
		"kind", string(kind),
		"host", logsan.SanitizeForLog(host),
		"reason", class)
}

// NotSent marks err as a request that was held back before it was sent, because
// nobody is signed in to its connection or it could not be signed: it says nothing about the upstream, so the chain
// records no state for it. Its text is err's.
func NotSent(err error) error { return &connstate.NotSentError{Err: err} }
