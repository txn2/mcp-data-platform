package ephttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
)

// callFixture is a Handler whose portal session would name the administrator,
// so a tool call answered as anyone but its own caller shows.
func callFixture() (*fixture, *Handler) {
	f := newFixture()
	f.runner.bindings["shop"] = binding("shop", epbinding.AuthApplication)
	return f, &Handler{
		Runner: f.runner, Checker: f.checker, ViewerKey: []byte("key"),
		Authenticate: func(*http.Request) (*eprun.Caller, error) {
			return &eprun.Caller{UserID: "admin", Email: "admin@example.com", Admin: true}, nil
		},
	}
}

func sendCall(h *Handler, route CallRoute) (*httptest.ResponseRecorder, error) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/endpoints/"+route.Name+route.Rest, http.NoBody)
	rec := httptest.NewRecorder()
	return rec, h.ServeCall(rec, req, route)
}

// #3171: a tool call is answered as the person it is from, whatever the
// request carries, and spends that person's own limit.
func TestServeCall_IsAnsweredAsItsCaller(t *testing.T) {
	f, h := callFixture()
	ann := &eprun.Caller{UserID: "ann", Email: "ann@example.com"}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/endpoints/orders/1?"+epform.EndpointViewerParam+"=x", http.NoBody)
	req.Header.Set("Authorization", "Bearer admin-key")
	rec := httptest.NewRecorder()
	require.NoError(t, h.ServeCall(rec, req, CallRoute{Name: "orders", Rest: "/1", Caller: ann}))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "ann@example.com", fields(t, rec)["caller"])

	rec, err := sendCall(h, CallRoute{Name: "orders", Rest: "/1", Caller: ann})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)
	rec, err = sendCall(h, CallRoute{Name: "orders", Rest: "/1", Caller: ann})
	require.NoError(t, err)
	assert.Equal(t, http.StatusTooManyRequests, rec.Code, "the endpoint's caller limit holds")
	rec, err = sendCall(h, CallRoute{Name: "orders", Rest: "/1", Caller: &eprun.Caller{Email: "bo@example.com"}})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code, "and is each person's own")
	assert.Len(t, f.runner.served, 3)
}

// #3171: an application endpoint's callers are its own users, and a person
// who may not act in the environment runs nothing there. Permit is asked only
// once the endpoint itself admitted the caller.
func TestServeCall_Refused(t *testing.T) {
	f, h := callFixture()
	ann := &eprun.Caller{UserID: "ann", Email: "ann@example.com", Persona: "analyst"}
	rec, err := sendCall(h, CallRoute{Name: "shop", Rest: "/1", Caller: ann})
	require.ErrorIs(t, err, ErrApplicationCallers)
	assert.Empty(t, rec.Body.String())

	no := errors.New("not yours")
	asked := 0
	permit := func(context.Context, *eprun.Target) error { asked++; return no }
	_, err = sendCall(h, CallRoute{Name: "orders", Rest: "/1", Caller: ann, Permit: permit})
	require.ErrorIs(t, err, no)
	assert.Equal(t, 1, asked)

	f.runner.bindings["orders"].Callers = []string{"persona:ops"}
	rec, err = sendCall(h, CallRoute{Name: "orders", Rest: "/1", Caller: ann, Permit: permit})
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Equal(t, 1, asked, "the endpoint's 403 comes first")
	assert.Empty(t, f.runner.served)
}

// TestClient_IsTheAddressOrThePerson: a request is counted by its address, and
// a tool call, which has none, by who makes it, so one person's calls cannot
// spend another's limit.
func TestClient_IsTheAddressOrThePerson(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/endpoints/orders", http.NoBody)
	req.RemoteAddr = "203.0.113.9:4711"
	assert.Equal(t, "203.0.113.9", h.client(req))

	as := func(c *eprun.Caller) string {
		return h.client(req.WithContext(context.WithValue(req.Context(), callKey{}, &CallRoute{Caller: c})))
	}
	assert.Equal(t, "person:ann", as(&eprun.Caller{UserID: "ann", Email: "ann@example.com"}))
	assert.Equal(t, "person:bo@example.com", as(&eprun.Caller{Email: "bo@example.com"}))
}
