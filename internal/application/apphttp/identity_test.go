package apphttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
)

// fakeIdentity answers the identity routes; err is the next call's refusal.
type fakeIdentity struct {
	waits bool
	err   error
	set   []appidentity.Provider
	ended []string
}

func (f *fakeIdentity) Set(_ context.Context, _ application.Actor, _ string, p appidentity.Provider, _ string) (*appidentity.SetResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.set = append(f.set, p)
	if f.waits {
		return &appidentity.SetResult{Provider: &p, Status: appidentity.StatusAwaitingApproval, Approval: &approval.Request{ID: "apr_9"}}, nil
	}
	return &appidentity.SetResult{Provider: &p, Status: appidentity.StatusSaved}, nil
}

func (f *fakeIdentity) Remove(context.Context, application.Actor, string, string) error { return f.err }

func (f *fakeIdentity) Providers(context.Context, application.Actor, string) ([]appidentity.Provider, error) {
	return []appidentity.Provider{{Environment: "dev", Issuer: "https://idp.example", ClientSecret: "partner-oidc"}}, f.err
}

func (f *fakeIdentity) Sessions(context.Context, application.Actor, string, string) ([]appidentity.Session, error) {
	return []appidentity.Session{{ID: "as_1"}}, f.err
}

func (f *fakeIdentity) EndSession(_ context.Context, _ application.Actor, _, _, id string) (int, error) {
	f.ended = append(f.ended, id)
	return 1, f.err
}

func (*fakeIdentity) SessionCounts(context.Context, application.Actor, string) (map[string]int, error) {
	return map[string]int{"dev": 1}, nil
}

func identityServer(id appsvc.IdentityManager) *server {
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	svc := &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}, Scripts: scripts{}}
	if id != nil {
		svc.Identity = id
	}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
	})
	sv.who = &application.Actor{Email: "owner@example.com"}
	return sv
}

// #2878: the portal's identity provider and session routes.
func TestIdentityRoutes(t *testing.T) {
	id := &fakeIdentity{}
	sv := identityServer(id)
	w := sv.do(t, "GET", Prefix+"/partner/identity", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"sessions":{"dev":1}`)

	w = sv.do(t, "PUT", Prefix+"/partner/environments/dev/identity", `{"issuer":"https://idp.example","client_id":"c","client_secret":"{{secret:partner-oidc}}","require_verified_email":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, id.set, 1)
	assert.Equal(t, "dev", id.set[0].Environment)
	assert.False(t, id.set[0].RequireVerifiedEmail)
	ev := sv.audit.events[len(sv.audit.events)-1]
	assert.Equal(t, "partner-oidc", ev.Parameters["client_secret_ref"], "the audit row names the stored secret, never a value")
	assert.NotContains(t, ev.Parameters, "client_secret")

	id.waits = true
	w = sv.do(t, "PUT", Prefix+"/partner/environments/prod/identity", `{"issuer":"https://idp.example","client_id":"c","client_secret":"s"}`)
	assert.Equal(t, http.StatusAccepted, w.Code, "a change that waits on Approvals")
	assert.Contains(t, w.Body.String(), "apr_9")

	assert.Equal(t, http.StatusOK, sv.do(t, "GET", Prefix+"/partner/environments/dev/sessions", "").Code)
	assert.Equal(t, http.StatusOK, sv.do(t, "DELETE", Prefix+"/partner/environments/dev/sessions/as_1", "").Code)
	assert.Equal(t, http.StatusOK, sv.do(t, "DELETE", Prefix+"/partner/environments/dev/sessions", "").Code)
	assert.Equal(t, []string{"as_1", ""}, id.ended)
	assert.Equal(t, http.StatusOK, sv.do(t, "DELETE", Prefix+"/partner/environments/dev/identity", "").Code)

	for err, want := range map[error]int{
		appidentity.ErrNotAllowed:                       http.StatusForbidden,
		appidentity.ErrNotFound:                         http.StatusNotFound,
		&appidentity.RefusedError{Msg: "issuer: no"}:    http.StatusUnprocessableEntity,
		&approval.RefusedError{Msg: "reason: too long"}: http.StatusUnprocessableEntity,
		errors.New("down"):                              http.StatusInternalServerError,
	} {
		id.err = err
		assert.Equal(t, want, sv.do(t, "PUT", Prefix+"/partner/environments/dev/identity", `{"issuer":"x","client_id":"c","client_secret":"s"}`).Code, err.Error())
	}
	sv.who = nil
	assert.Equal(t, http.StatusUnauthorized, sv.do(t, "GET", Prefix+"/partner/identity", "").Code)
}

func TestIdentityRoutes_NoService(t *testing.T) {
	sv := identityServer(nil)
	for _, r := range [][2]string{{"GET", "/partner/identity"}, {"GET", "/partner/environments/dev/sessions"}, {"DELETE", "/partner/environments/dev/identity"}} {
		req := httptest.NewRequestWithContext(context.Background(), r[0], Prefix+r[1], strings.NewReader(""))
		w := httptest.NewRecorder()
		sv.mux.ServeHTTP(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code, r[1])
	}
}
