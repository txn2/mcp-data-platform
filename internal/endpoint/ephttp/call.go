package ephttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// CallRoute is a request to an endpoint that a signed-in person's tool call
// makes (#3171): the endpoint, the environment it runs in, and the person,
// whom the platform found when it authenticated the tool call. The request is
// answered as one the same person sends is, every check included.
type CallRoute struct {
	// Environment is the application environment the endpoint runs in, "" for
	// the last, or for an endpoint outside an application.
	Environment string
	Name        string
	Rest        string
	// Caller is who the tool call is from.
	Caller *eprun.Caller
	// Permit refuses the call, once the endpoint's own checks admitted it,
	// where the person may not act in the environment it resolved to.
	Permit func(ctx context.Context, t *eprun.Target) error

	// refused is why the call was not sent, for ServeCall to return.
	refused error
}

// ErrApplicationCallers refuses a tool call to an endpoint whose callers are
// the application's own users, whom a platform person is never one of.
var ErrApplicationCallers = errors.New("this endpoint has auth_mode application, so its callers are the application's own users, " +
	"whom the application's identity provider signs in. A tool call is made as you, a platform user, and cannot act as one of them")

type callKey struct{}

func callOf(r *http.Request) *CallRoute {
	c, _ := r.Context().Value(callKey{}).(*CallRoute)
	return c
}

// ServeCall answers one request a tool call makes. An error is a call that
// was refused as a tool call, with nothing run and nothing written to w; what
// the endpoint itself refuses is the answer it writes.
func (h *Handler) ServeCall(w http.ResponseWriter, r *http.Request, route CallRoute) error {
	h.serveIn(w, r.WithContext(context.WithValue(r.Context(), callKey{}, &route)), route.Environment, route.Name, route.Rest)
	return route.refused
}

// admitted is admit, and for a tool call whether the person may act in the
// environment the endpoint resolved to.
func (h *Handler) admitted(w http.ResponseWriter, r *http.Request, t *eprun.Target) (*eprun.Caller, bool) {
	caller, ok := h.admit(w, r, t)
	call := callOf(r)
	if !ok || call == nil || call.Permit == nil {
		return caller, ok
	}
	call.refused = call.Permit(r.Context(), t)
	return caller, call.refused == nil
}

// client is the bucket an endpoint's ip_rate_limit counts r in: its client
// address, or for a tool call, which carries none, the person it is from.
func (h *Handler) client(r *http.Request) string {
	if call := callOf(r); call != nil {
		return "person:" + callerKey(call.Caller)
	}
	return ratelimit.Bucket(h.clientIP(r))
}

// callerKey is the bucket a caller's own limit is counted in.
func callerKey(c *eprun.Caller) string {
	if c.UserID != "" {
		return c.UserID
	}
	return c.Email
}
