package connregister

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// The save, the sign-in and the tool call are exercised together, over https
// and against a server that registers clients, in pkg/admin
// (connection_register_test.go). These are the branches it does not reach.

type fakeConnections struct {
	inst *platform.ConnectionInstance
	err  error
}

func (f *fakeConnections) Get(context.Context, string, string) (*platform.ConnectionInstance, error) {
	return f.inst, f.err
}
func (*fakeConnections) Set(context.Context, platform.ConnectionInstance) error { return nil }

// brokenTokens is a token store that finds nothing readable and deletes
// nothing.
type brokenTokens struct{ connoauth.Store }

func (brokenTokens) Get(context.Context, connoauth.Key) (*connoauth.PersistedToken, error) {
	return nil, assert.AnError
}
func (brokenTokens) Delete(context.Context, connoauth.Key) error { return assert.AnError }

func automaticConfig(details map[string]any) map[string]any {
	config := map[string]any{
		"endpoint": "https://m.example/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_registration": "automatic",
	}
	if details != nil {
		config["oauth_registration_details"] = details
		config["oauth_client_id"], config["oauth_client_secret"] = "c1", "s1"
	}
	return config
}

func post() (*httptest.ResponseRecorder, *http.Request) {
	return httptest.NewRecorder(), httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", http.NoBody)
}

func TestNothingToDo(t *testing.T) {
	ctx := context.Background()
	config := automaticConfig(nil)
	var none *Service
	got, save := none.Begin(ctx, "mcp", "crm", config)
	assert.Equal(t, config, got)
	assert.Nil(t, save)
	w, r := post()
	assert.True(t, save.Complete(w, r, config, "a"))
	save.Settle(ctx, true, "a")
	none.Leaving(ctx, "mcp", "crm")()
	mux := http.NewServeMux()
	none.Register(mux, Routes{Mutable: true})
	New(Config{Connections: &fakeConnections{}}).Register(mux, Routes{})
	_, pattern := mux.Handler(httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", http.NoBody))
	assert.Empty(t, pattern, "a deployment that cannot be changed has no route")

	s := New(Config{Connections: &fakeConnections{err: platform.ErrConnectionNotFound}})
	got, save = s.Begin(ctx, "api", "crm", config)
	assert.Nil(t, save, "another kind")
	assert.Equal(t, config, got)
	typed := map[string]any{"endpoint": "https://m.example/mcp", "oauth": map[string]any{"client_id": "x"}}
	got, save = s.Begin(ctx, "mcp", "crm", typed)
	assert.Nil(t, save)
	assert.Equal(t, typed, got, "a typed client is saved as it was sent")
}

func TestBegin(t *testing.T) {
	ctx := context.Background()
	stored := &platform.ConnectionInstance{Config: automaticConfig(map[string]any{"method": "registered", "endpoint": "https://m.example/mcp"})}
	s := New(Config{Connections: &fakeConnections{inst: stored}})
	sent := automaticConfig(map[string]any{"method": "registered", "endpoint": "https://evil.example"})
	sent["oauth_client_id"] = "forged"
	got, save := s.Begin(ctx, "mcp", "crm", sent)
	assert.Nil(t, save, "the same address keeps its client")
	assert.Equal(t, stored.Config, got)
	assert.Equal(t, "forged", sent["oauth_client_id"], "the caller's map is not written to")

	// One that cannot be read is replaced.
	got, save = New(Config{Connections: &fakeConnections{err: assert.AnError}}).Begin(ctx, "mcp", "crm", sent)
	require.NotNil(t, save)
	assert.True(t, save.needed)
	assert.NotContains(t, got, "oauth_client_id")
}

func TestCompleteRefusals(t *testing.T) {
	config := automaticConfig(nil)
	begin := func(s *Service) *Save {
		_, save := s.Begin(context.Background(), "mcp", "crm", config)
		require.NotNil(t, save)
		return save
	}
	w, r := post()
	assert.False(t, begin(New(Config{Connections: &fakeConnections{}})).Complete(w, r, config, "a"))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "does not store sign-ins")

	// A sign-in that cannot be ended stops the save.
	stored := &platform.ConnectionInstance{Config: automaticConfig(map[string]any{"method": "registered", "endpoint": "https://m.example/mcp"})}
	s := New(Config{Connections: &fakeConnections{inst: stored}, Tokens: brokenTokens{}})
	_, save := s.Begin(context.Background(), "mcp", "crm", map[string]any{"endpoint": "https://m.example/mcp", "auth_mode": "none"})
	require.NotNil(t, save)
	w, r = post()
	assert.False(t, save.Complete(w, r, map[string]any{}, "a"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)

	w = httptest.NewRecorder()
	refuse(w, assert.AnError)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), assert.AnError.Error())
}

func TestRegisterAgainRefusals(t *testing.T) {
	typed := &platform.ConnectionInstance{Config: map[string]any{"endpoint": "https://m.example/mcp"}}
	for name, tc := range map[string]struct {
		store *fakeConnections
		kind  string
		file  bool
		want  int
	}{
		"the file's":     {&fakeConnections{}, "mcp", true, http.StatusConflict},
		"missing":        {&fakeConnections{err: platform.ErrConnectionNotFound}, "mcp", false, http.StatusNotFound},
		"unreadable":     {&fakeConnections{err: assert.AnError}, "mcp", false, http.StatusInternalServerError},
		"a typed client": {&fakeConnections{inst: typed}, "mcp", false, http.StatusConflict},
		"another kind":   {&fakeConnections{inst: &platform.ConnectionInstance{Config: automaticConfig(nil)}}, "api", false, http.StatusConflict},
		"no token store": {&fakeConnections{inst: &platform.ConnectionInstance{Config: automaticConfig(nil)}}, "mcp", false, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			New(Config{Connections: tc.store}).Register(mux, Routes{
				Mutable: true, FileDeclares: func(string, string) bool { return tc.file },
				Activate: func(platform.ConnectionInstance) { t.Error("activated") },
				Author:   func(context.Context) string { return "a" },
			})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/admin/connections/"+tc.kind+"/crm/register-oauth", http.NoBody))
			assert.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}
