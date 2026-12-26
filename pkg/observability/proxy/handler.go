package proxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

const (
	pathQuery      = "/api/v1/query"
	pathQueryRange = "/api/v1/query_range"
)

// Decision is the result of authorizing an inbound proxy request. The
// platform supplies an Authorizer that authenticates the request
// token, checks the observability:read capability, and resolves the
// persona; the proxy package stays free of auth/persona imports.
type Decision struct {
	Authenticated bool // a valid token was presented
	Allowed       bool // the caller's persona grants observability:read
	UserID        string
	Email         string
	Persona       string
	// Unavailable is a token that could not be checked, because the database
	// or the identity provider did not answer: neither valid nor refused.
	Unavailable bool
}

// Authorizer authorizes a proxy request from its context (the request
// token is on the context, placed there by the auth middleware).
type Authorizer interface {
	Authorize(ctx context.Context) Decision
}

// Handler serves the authenticated PromQL proxy endpoints.
type Handler struct {
	base    *url.URL // nil when unconfigured -> 503
	client  *http.Client
	user    string
	pass    string
	authz   Authorizer
	limiter *rateLimiter
}

// New builds a proxy handler. A bad Prometheus URL is a fatal config
// error; an empty URL is valid and puts the handler in 503 mode.
func New(cfg Config, authz Authorizer) (*Handler, error) {
	var base *url.URL
	if cfg.URL != "" {
		parsed, err := cfg.parseBase()
		if err != nil {
			return nil, err
		}
		base = parsed
	}
	return &Handler{
		base:    base,
		client:  outbound.NewClient(outbound.Options{Kind: outbound.KindPromQL, Timeout: cfg.timeout()}),
		user:    cfg.BasicAuthUser,
		pass:    cfg.BasicAuthPass,
		authz:   authz,
		limiter: newRateLimiter(cfg.ratePerSecond()),
	}, nil
}

// Register mounts the proxy endpoints on mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/observability/query", h.serveQuery)
	mux.HandleFunc("GET /api/v1/observability/query_range", h.serveQueryRange)
}

func (h *Handler) serveQuery(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, pathQuery, []string{"query", "time", "timeout"})
}

func (h *Handler) serveQueryRange(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, pathQueryRange, []string{"query", "start", "end", "step", "timeout"})
}

// serve runs the authz -> rate-limit -> forward pipeline for one
// read-only Prometheus endpoint. passParams are the inbound query
// parameters copied (encoded) to the upstream request; nothing else
// from the inbound request reaches the upstream.
func (h *Handler) serve(w http.ResponseWriter, r *http.Request, upstreamPath string, passParams []string) {
	dec := h.authz.Authorize(r.Context())
	if dec.Unavailable {
		writeError(w, http.StatusServiceUnavailable, "your sign-in could not be checked just now; try again in a moment")
		return
	}
	if !dec.Authenticated {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !dec.Allowed {
		writeError(w, http.StatusForbidden, "forbidden: observability:read permission required")
		return
	}

	key := dec.Persona
	if key == "" {
		key = dec.UserID
	}
	if !h.limiter.allow(key) {
		httpobs.MarkRateLimited(r, httpobs.LimiterObservabilityProxy)
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	if h.base == nil {
		writeError(w, http.StatusServiceUnavailable, "observability backend not configured")
		return
	}

	h.forward(w, r, upstreamPath, passParams)
}

// forward issues the upstream request and copies its status and body
// through unchanged. When Prometheus cannot be reached or does not answer
// in time it writes a 503 itself, so callers do not inspect a return value.
// A 503 rather than a 502 or 504 because a CDN in front of the deployment
// replaces the body of those two, and the portal would lose which of the
// two it was (#1704).
func (h *Handler) forward(w http.ResponseWriter, r *http.Request, upstreamPath string, passParams []string) {
	vals := url.Values{}
	for _, p := range passParams {
		if v := r.URL.Query().Get(p); v != "" {
			vals.Set(p, v)
		}
	}

	// Build the upstream URL from the pre-parsed, validated base. The
	// host, scheme, and path are fixed operator config; only the
	// encoded query-string values are request-controlled.
	reqURL := *h.base
	reqURL.Path = strings.TrimRight(h.base.Path, "/") + upstreamPath
	reqURL.RawQuery = vals.Encode()

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, reqURL.String(), http.NoBody)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to build upstream request")
		return
	}
	if h.user != "" || h.pass != "" {
		req.SetBasicAuth(h.user, h.pass)
	}

	resp, err := h.client.Do(req) // #nosec G107 -- URL host/scheme/path are fixed from validated operator config; only encoded query-string values are request-controlled
	if err != nil {
		if isTimeout(err) {
			writeError(w, http.StatusServiceUnavailable, "prometheus query timed out")
		} else {
			writeError(w, http.StatusServiceUnavailable, "prometheus unreachable")
		}
		return
	}
	defer func() { _ = resp.Body.Close() }()

	// Deliberately forward only Content-Type. Prometheus JSON responses
	// are uncompressed (the proxy sends no Accept-Encoding), so no
	// Content-Encoding or other hop-by-hop headers need passing through.
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var te interface{ Timeout() bool }
	return errors.As(err, &te) && te.Timeout()
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body, _ := wirejson.Marshal(map[string]string{"status": "error", "error": msg})
	_, _ = w.Write(body)
}
