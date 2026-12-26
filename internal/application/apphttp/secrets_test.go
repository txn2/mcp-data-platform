package apphttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// panelSecrets answers the Secrets panel from memory.
type panelSecrets struct {
	panel  appsecret.Panel
	err    error
	person string
	conns  []string
}

func (p *panelSecrets) List(context.Context, application.Actor, string) (appsecret.Panel, error) {
	return p.panel, p.err
}

func (p *panelSecrets) Remove(_ context.Context, _ application.Actor, _, _, person string) (appsecret.Panel, error) {
	p.person = person
	return p.panel, p.err
}

func (p *panelSecrets) SetConnections(_ context.Context, _ application.Actor, _ string, conns []string) (appsecret.Panel, error) {
	p.conns = conns
	return p.panel, p.err
}

func secretsServer(p Secrets) *server {
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	cfg := Config{
		Service: &appsvc.Service{Store: &store{apps: map[string]*application.Application{}}, Scripts: scripts{}}, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit, Secrets: p,
	}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, cfg)
	return sv
}

// TestSecretsPanelRoutes pins #3116's panel: listed, deleted and declared
// through the portal routes, each write audited, and each refusal answered
// with its status.
func TestSecretsPanelRoutes(t *testing.T) {
	p := &panelSecrets{panel: appsecret.Panel{Prefix: "app/support/", Connections: []string{"zendesk-api"}, Secrets: []secretstore.AppSecret{}}}
	sv := secretsServer(p)
	assert.Equal(t, http.StatusUnauthorized, sv.do(t, "GET", Prefix+"/support/secrets", "").Code)
	sv.who = &application.Actor{Email: "owner@example.com"}

	w := sv.do(t, "GET", Prefix+"/support/secrets", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"prefix":"app/support/","connections":["zendesk-api"],"secrets":[],"version":""}`, w.Body.String())

	w = sv.do(t, "DELETE", Prefix+"/support/secrets/ticket-key?person=pat@example.com", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "pat@example.com", p.person)
	w = sv.do(t, "PUT", Prefix+"/support/secret-connections", `{"connections":["zendesk-api","github"]}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"zendesk-api", "github"}, p.conns)
	assert.Equal(t, http.StatusBadRequest, sv.do(t, "PUT", Prefix+"/support/secret-connections", `{`).Code)
	require.Len(t, sv.audit.events, 2)
	assert.Equal(t, cmdDeleteSecret, sv.audit.events[0].Parameters["command"])
	assert.Equal(t, cmdSetSecretConnections, sv.audit.events[1].Parameters["command"])

	for err, code := range map[error]int{
		fmt.Errorf("x: %w", appsecret.ErrRefused): http.StatusUnprocessableEntity,
		secretstore.ErrNotFound:                   http.StatusNotFound,
		appsecret.ErrNotAllowed:                   http.StatusForbidden,
		errors.New("down"):                        http.StatusInternalServerError,
	} {
		p.err = err
		assert.Equal(t, code, sv.do(t, "GET", Prefix+"/support/secrets", "").Code, err.Error())
	}
}

func TestSecretsPanelUnmountedWithoutAService(t *testing.T) {
	sv := newServer()
	sv.who = &application.Actor{Email: "owner@example.com"}
	assert.NotEqual(t, http.StatusOK, sv.do(t, "GET", Prefix+"/support/secrets", "").Code)
}
