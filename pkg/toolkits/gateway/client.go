package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/trace"

	"github.com/txn2/mcp-data-platform/internal/apigwtls"
	"github.com/txn2/mcp-data-platform/internal/jsonnum"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

const (
	clientName    = "mcp-data-platform-gateway"
	clientVersion = "0.1.0"
)

// upstreamClient wraps an outbound MCP client session against a single
// remote MCP server. It is safe for concurrent CallTool invocations because
// the SDK's ClientSession handles that internally.
type upstreamClient struct {
	session *mcp.ClientSession
	cfg     Config
	// filled holds every stored secret the session's requests filled into
	// the connection's credential or client_credentials client, so a tool
	// result or error that repeats one is redacted (#2357).
	filled *secretref.Redactor
}

// dialDeps bundles the wire-time dependencies dial needs to build an
// upstreamClient. Grouped as a struct so dial's signature stays under
// revive's argument-limit ceiling and adding a new dependency
// (logger, transport, etc.) is a struct-field edit rather than a
// cascade through every caller.
type dialDeps struct {
	// TokenProvider is non-nil for OAuth connections (either grant
	// type). When nil and AuthMode is OAuth, dial returns an explicit
	// error so the caller can surface a clear misconfiguration message
	// rather than a vague upstream connection failure.
	TokenProvider tokenProvider
}

// dial opens a client connection to the configured endpoint and returns
// a usable upstreamClient. The caller is responsible for calling Close.
func dial(ctx context.Context, cfg Config, deps dialDeps) (*upstreamClient, error) {
	if cfg.AuthMode == AuthModeOAuth && deps.TokenProvider == nil {
		return nil, errors.New("gateway: oauth connection requires a token provider; none wired")
	}
	filled := &secretref.Redactor{}
	httpClient := buildHTTPClient(cfg, deps.TokenProvider, filled)

	client := mcp.NewClient(&mcp.Implementation{
		Name:    clientName,
		Version: clientVersion,
	}, nil)

	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   cfg.Endpoint,
		HTTPClient: httpClient,
		// DisableStandaloneSSE: do NOT open a long-poll GET against the
		// upstream's Streamable HTTP endpoint after initialize.
		//
		// Per MCP spec §2.2.3, after a successful initialize the client MAY
		// open a `GET /` with `Accept: text/event-stream` so the server can
		// push asynchronous notifications (tools/list_changed, progress,
		// etc.). The go-sdk does this SYNCHRONOUSLY inside Client.Connect's
		// sessionUpdated() callback BEFORE sending notifications/initialized.
		//
		// When the upstream is fronted by Cloudflare (or any proxy with
		// response buffering), the proxy buffers the SSE response waiting
		// for the upstream to produce data. If the upstream has nothing to
		// push (the steady state for most servers), the proxy holds the
		// connection open until ITS timeout — Cloudflare returns HTTP 524
		// after ~100s. The synchronous Connect() then takes the full 100s+
		// to return, and our 10s dial context has long since expired by
		// the time it gets to send notifications/initialized — which then
		// surfaces as the misleading "round trip: context deadline exceeded
		// on notifications/initialized" error.
		//
		// We don't currently consume server-pushed notifications in the
		// gateway forwarder — every tool call is a synchronous request /
		// response. Disabling the standalone SSE eliminates the proxy hang
		// without losing functionality. If we add streaming-tool support
		// later, revisit this and either negotiate with the operator's
		// proxy config (disable buffering for /api/mcp) or open the SSE
		// stream lazily on demand.
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", cfg.Endpoint, err)
	}

	return &upstreamClient{session: session, cfg: cfg, filled: filled}, nil
}

// listTools fetches the current tool catalog from the upstream,
// following tools/list pagination cursors until exhaustion. A single
// ListTools call returns at most one page (the SDK server default is
// 1000 tools per page), so a large upstream would otherwise be
// silently truncated to its first page.
func (u *upstreamClient) listTools(ctx context.Context) ([]*mcp.Tool, error) {
	var tools []*mcp.Tool
	for tool, err := range u.session.Tools(upstreamContext(ctx), nil) {
		if err != nil {
			return nil, fmt.Errorf("list tools: %w", err)
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

// callTool forwards a call to the upstream and returns its result with every
// stored secret the connection filled replaced, in the result and in an error
// (#2357).
func (u *upstreamClient) callTool(ctx context.Context, name string, args any) (*mcp.CallToolResult, error) {
	res, err := u.session.CallTool(upstreamContext(ctx), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		return nil, redactedError{msg: u.filled.String(fmt.Sprintf("call tool %s: %v", name, err)), err: err}
	}
	redactResult(u.filled, res)
	jsonnum.Plain(res.StructuredContent)
	return res, nil
}

// redactedError is an upstream error whose message has the connection's
// filled secrets replaced; Unwrap keeps the error it came from.
type redactedError struct {
	msg string
	err error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.err }

// redactResult replaces every value r recorded in a tool result's text, its
// embedded resources' text and its structured content.
func redactResult(r *secretref.Redactor, res *mcp.CallToolResult) {
	if res == nil || r.Empty() {
		return
	}
	for _, c := range res.Content {
		switch v := c.(type) {
		case *mcp.TextContent:
			v.Text = r.String(v.Text)
		case *mcp.EmbeddedResource:
			if v.Resource != nil {
				v.Resource.Text = r.String(v.Resource.Text)
			}
		}
	}
	if res.StructuredContent == nil {
		return
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		res.StructuredContent = nil
		return
	}
	dec := json.NewDecoder(bytes.NewReader(r.Bytes(b)))
	dec.UseNumber()
	var out any
	if dec.Decode(&out) != nil {
		res.StructuredContent = nil
		return
	}
	res.StructuredContent = out
}

// upstreamContext returns the context an outbound request to the upstream runs
// on: the caller's cancellation and deadline, none of the caller's values.
//
// The revision this platform negotiated WITH the upstream is the only revision
// an outbound request carries (#1387); #1383 stated the same rule for what the
// platform promises its own client. The caller's revision reaches the outbound
// request through the context: a stateless streamable server builds each
// request's session on that request's context, which holds the calling client's
// revision, and go-sdk v1.7.0's streamable client reads the context before its
// own session's negotiated revision when stamping Mcp-Protocol-Version. That
// precedence is an upstream defect (modelcontextprotocol/go-sdk#1162, fixed on
// main and unreleased as of v1.7.0), but the guard belongs here whatever the
// SDK does: a proxy is a trust boundary, and no caller context value crosses
// it.
//
// The SDK's context key is unexported, so the value cannot be removed on its
// own. The whole value chain is detached instead and the OTel span is
// re-attached explicitly so the outbound call stays inside the caller's trace.
func upstreamContext(parent context.Context) context.Context {
	return trace.ContextWithSpan(detachedValues{parent}, trace.SpanFromContext(parent))
}

// detachedValues carries its parent's cancellation, deadline and error while
// resolving every value lookup to nil.
type detachedValues struct{ context.Context }

// Value reports no value for any key.
func (detachedValues) Value(any) any { return nil }

// close terminates the upstream session.
func (u *upstreamClient) close() error {
	if u == nil || u.session == nil {
		return nil
	}
	if err := u.session.Close(); err != nil {
		return fmt.Errorf("close upstream session: %w", err)
	}
	return nil
}

// buildHTTPClient constructs the HTTP client the upstream session runs over:
// the platform's outbound chain (#1895), which counts every request under
// http_client_requests_total{kind="mcp"}, opens a client span and carries the
// caller's trace to the upstream unless the connection sets
// trace_propagation false, around the configured auth scheme. The tp
// tokenProvider is required when AuthMode is "oauth" and ignored otherwise;
// pass nil for the non-OAuth modes. No client timeout: the SDK bounds each
// request by its context, and the standalone stream would outlive any.
func buildHTTPClient(cfg Config, tp tokenProvider, filled *secretref.Redactor) *http.Client {
	base := baseTransport(cfg.CABundlePEM)
	var redirects outbound.Redirects
	if cfg.AuthMode != AuthModeNone {
		// The round-tripper puts the credential on every request, the ones a
		// redirect leads to among them.
		redirects = outbound.SameOrigin
		base = &authRoundTripper{
			mode:          cfg.AuthMode,
			credential:    cfg.Credential,
			connection:    cfg.ConnectionName,
			tokenProvider: tp,
			filled:        filled,
			base:          base,
		}
	}
	return outbound.NewClient(outbound.Options{
		Kind:          outbound.KindMCP,
		Connection:    cfg.ConnectionName,
		Base:          base,
		NoPropagation: !cfg.TracePropagation,
		CheckRedirect: outbound.FollowRedirects,
		Redirects:     redirects,
	})
}

// baseTransport is the default transport, trusting caBundle beside the system's
// roots when there is one. Config.Validate refused a bundle that holds no
// certificate.
func baseTransport(caBundle string) http.RoundTripper {
	std, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil
	}
	t := std.Clone()
	if pool, err := apigwtls.RootPool(caBundle); caBundle != "" && err == nil {
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	}
	return t
}

// authRoundTripper injects an outbound auth header on every request.
type authRoundTripper struct {
	mode       string
	credential string
	// connection is the connection a credential naming a stored secret
	// must be allowed on (#2066).
	connection string
	// tokenProvider supplies the OAuth access token per request — for
	// authorization_code that's a connoauth.Source read against the
	// unified token store; for client_credentials it's an in-memory
	// oauth2.ReuseTokenSource. Either way, the round-tripper itself
	// holds no token state of its own.
	tokenProvider tokenProvider
	// filled records the stored secrets each request fills (#2357).
	filled *secretref.Redactor
	base   http.RoundTripper
}

// RoundTrip adds the configured auth header to req and delegates to the base.
func (a *authRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if err := a.applyAuth(req); err != nil {
		if errors.Is(err, connoauth.ErrNeedsReauth) {
			return nil, outbound.NotSent(err)
		}
		return nil, err
	}
	resp, err := a.base.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	return resp, nil
}

// applyAuth sets the appropriate header on req. For OAuth, this lazily
// fetches/refreshes the token; failures here surface as transport errors
// to the MCP client, which the gateway forwarder then attributes back as
// upstream:<connection>: errors in the audit log.
func (a *authRoundTripper) applyAuth(req *http.Request) error {
	ctx := secretref.Into(req.Context(), a.filled)
	switch a.mode {
	case AuthModeBearer, AuthModeAPIKey:
		// A credential naming a stored secret is read as each request is
		// sent, so a rotated secret is used from the next one on (#2066).
		credential, err := secretref.FillConnection(ctx, a.connection, a.credential, secretref.Raw)
		if err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
		if a.mode == AuthModeBearer {
			req.Header.Set("Authorization", "Bearer "+credential)
		} else {
			req.Header.Set("X-API-Key", credential)
		}
	case AuthModeOAuth:
		if a.tokenProvider == nil {
			return errors.New("oauth: token provider not configured")
		}
		token, err := a.tokenProvider.Token(ctx)
		if err != nil {
			return fmt.Errorf("oauth: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return nil
}
