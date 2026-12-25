package oauthclientapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/oauthclient"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const shown = "s3cret-shown-once"

type fake struct {
	err error
	by  string
}

func (*fake) client(id string) *oauthclient.Client {
	return &oauthclient.Client{ClientID: id, Name: "Gemini", RedirectURIs: []string{}, Source: oauthclient.SourcePortal}
}

func (f *fake) List(context.Context) ([]oauthclient.Client, error) {
	return []oauthclient.Client{*f.client("mcp_1")}, f.err
}

func (f *fake) Register(_ context.Context, _ oauthclient.Input, by string) (*oauthclient.Secret, error) {
	f.by = by
	if f.err != nil {
		return nil, f.err
	}
	return &oauthclient.Secret{Client: *f.client("mcp_1"), ClientSecret: shown}, nil
}

func (f *fake) Update(_ context.Context, id string, _ oauthclient.Input) (before, after *oauthclient.Client, err error) {
	return f.client(id), f.client(id), f.err
}

func (f *fake) Uses(context.Context) (map[string]oauthclient.Use, error) { return nil, f.err }

func (f *fake) NewSecret(_ context.Context, id string) (*oauthclient.Secret, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &oauthclient.Secret{Client: *f.client(id), ClientSecret: shown}, nil
}

func (f *fake) Revoke(_ context.Context, id, by string) (*oauthclient.Client, error) {
	f.by = by
	return f.client(id), f.err
}

type rows struct {
	events []middleware.AuditEvent
	err    error
}

func (a *rows) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return a.err
}

func serve(cfg Config) http.Handler {
	mux := http.NewServeMux()
	cfg.Trail.Steps = undo.New(nil)
	Register(mux, func(h http.Handler) http.Handler { return h }, cfg)
	return mux
}

func call(ctx context.Context, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	return rec
}

const body = `{"name":"Gemini","redirect_uris":["https://app.example.com/cb"]}`

// changes is every route that changes a client.
var changes = []struct{ method, path, body, tool string }{
	{http.MethodPost, route, body, toolRegister},
	{http.MethodPut, route + "/mcp_1", body, toolUpdate},
	{http.MethodPost, route + "/mcp_1/secret", "", toolSecret},
	{http.MethodDelete, route + "/mcp_1", "", toolRevoke},
}

func TestChanges_AreAuditedWithoutTheSecret(t *testing.T) {
	ctx := context.Background()
	log := &rows{err: errors.New("audit down")}
	f := &fake{}
	h := serve(Config{Clients: f, Enabled: true, Trail: adminchange.Trail{Audit: log}, Author: func(*http.Request) string { return "jane@example.com" }})
	for i, c := range changes {
		rec := call(ctx, h, c.method, c.path, c.body)
		require.Less(t, rec.Code, 300, rec.Body.String())
		secret := c.tool == toolRegister || c.tool == toolSecret
		assert.Equal(t, secret, strings.Contains(rec.Body.String(), shown), c.tool)
		if secret {
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		}
		require.Len(t, log.events, i+1)
		ev := log.events[i]
		assert.Equal(t, c.tool, ev.ToolName)
		assert.Equal(t, "mcp_1", ev.Parameters["client_id"])
		assert.Equal(t, "jane@example.com", ev.UserEmail)
		assert.True(t, ev.Success)
	}
	all, err := json.Marshal(log.events)
	require.NoError(t, err)
	assert.NotContains(t, string(all), shown)
	assert.Equal(t, "jane@example.com", f.by)

	rec := call(ctx, h, http.MethodGet, route, "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"enabled":true`)
	assert.NotContains(t, rec.Body.String(), "secret")
}

func TestChanges_Refused(t *testing.T) {
	ctx := context.Background()
	for want, err := range map[int]error{
		http.StatusNotFound:            oauthclient.ErrNotFound,
		http.StatusConflict:            oauthclient.ErrReadOnly,
		http.StatusBadRequest:          &oauthclient.InvalidError{},
		http.StatusInternalServerError: errors.New("pq: secret detail"),
	} {
		log := &rows{}
		h := serve(Config{Clients: &fake{err: err}, Enabled: true, Trail: adminchange.Trail{Audit: log}})
		for _, c := range changes {
			rec := call(ctx, h, c.method, c.path, c.body)
			assert.Equal(t, want, rec.Code, c.tool)
			assert.NotContains(t, rec.Body.String(), "pq:")
			assert.False(t, log.events[len(log.events)-1].Success)
		}
	}
	h := serve(Config{Clients: &fake{err: errors.New("down")}, Enabled: true})
	assert.Equal(t, http.StatusInternalServerError, call(ctx, h, http.MethodGet, route, "").Code)
	assert.Equal(t, http.StatusBadRequest, call(ctx, h, http.MethodPost, route, `{"client_secret":"mine"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(ctx, h, http.MethodPut, route+"/a", `{`).Code)
}

// What a tool answers is kept, so a tool is never answered with a secret.
func TestChanges_AnAgentIsNotShownASecret(t *testing.T) {
	h := serve(Config{Clients: &fake{}, Enabled: true})
	agent := selfcall.MarkTool(context.Background())
	for _, c := range changes {
		rec := call(agent, h, c.method, c.path, c.body)
		assert.NotContains(t, rec.Body.String(), shown)
		assert.Equal(t, c.tool == toolRegister || c.tool == toolSecret, rec.Code == http.StatusForbidden, c.tool)
	}
}

func TestChanges_NeedTheOAuthServer(t *testing.T) {
	ctx := context.Background()
	h := serve(Config{Clients: &fake{}})
	for _, c := range changes {
		assert.Equal(t, http.StatusConflict, call(ctx, h, c.method, c.path, c.body).Code)
	}
	assert.Contains(t, call(ctx, h, http.MethodGet, route, "").Body.String(), `"enabled":false`)
}
