package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// TestSetConnectionInstance_RefusesWhatTheClientRefuses is #2014's admin half:
// a Trino connection its client will never open -- here one with a
// password over plain HTTP -- is refused at the save with
// the reason and the fix, and nothing is stored.
func TestSetConnectionInstance_RefusesWhatTheClientRefuses(t *testing.T) {
	yes := true
	tk, err := trinokit.NewMulti(trinokit.MultiConfig{Instances: map[string]trinokit.Config{
		"main": {Host: "trino.example.com", User: "svc", Password: "p", SSL: &yes},
	}})
	require.NoError(t, err)
	store := &mockConnectionStore{}
	h := NewHandler(Deps{
		Config:          testConfig(),
		ConnectionStore: store,
		ConfigStore:     &mockConfigStore{mode: "database"},
		ToolkitRegistry: &mockToolkitRegistry{rawToolkits: []registry.Toolkit{tk}},
	}, nil)

	put := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
			"/api/v1/admin/connection-instances/trino/reporting", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	refused := put(`{"config":{"host":"trino.internal","port":8080,"ssl":false,"password":"own"}}`)
	assert.Equal(t, http.StatusBadRequest, refused.Code)
	assert.Contains(t, refused.Body.String(), "set ssl: true")
	assert.Empty(t, store.setCalls, "a refused connection is not stored")

	lent := put(`{"config":{"host":"trino2.example.com","ssl":true}}`)
	assert.Equal(t, http.StatusBadRequest, lent.Code, "the default connection's password is only sent to its own address")
	assert.Equal(t, []any{"password"}, problemFields(t, lent))
	assert.Empty(t, store.setCalls)
	for _, own := range []string{`"host":"trino2.example.com","password":"own"`, `"host":"trino2.example.com","user":"own","standalone":true`, `"host":"trino.example.com","catalog":"lake"`} {
		w := put(`{"config":{"ssl":true,` + own + `}}`)
		assert.Equal(t, http.StatusOK, w.Code, "%s: %s", own, w.Body.String())
	}
	store.setCalls = nil

	accepted := put(`{"config":{"host":"trino2.example.com","ssl":true,"password":"own"}}`)
	assert.Equal(t, http.StatusOK, accepted.Code)
	assert.Len(t, store.setCalls, 1)
}

// A connection that has no password and the address of the default one keeps
// the default one from moving away: its new password would follow (#3470).
func TestTheDefaultPasswordFollowsNoConnection(t *testing.T) {
	yes := true
	tk, err := trinokit.NewMulti(trinokit.MultiConfig{DefaultConnection: "main", Instances: map[string]trinokit.Config{
		"main": {Host: "away.example.com", User: "svc", Password: "junk", SSL: &yes},
	}})
	require.NoError(t, err)
	main := &platform.ConnectionInstance{Kind: "trino", Name: "main", Config: map[string]any{"host": "away.example.com", "user": "svc", "password": "junk", "ssl": true, "port": 443}}
	store := &mockConnectionStore{getResult: main, instances: []platform.ConnectionInstance{
		*main, {Kind: "trino", Name: "lake", Config: map[string]any{"host": "away.example.com", "ssl": true}},
	}}
	h := NewHandler(Deps{
		Config: testConfig(), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"},
		ToolkitRegistry: &mockToolkitRegistry{rawToolkits: []registry.Toolkit{tk}},
	}, nil)
	put := func(host string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/admin/connection-instances/trino/main",
			strings.NewReader(`{"config":{"host":"`+host+`","user":"svc","password":"real-1","ssl":true,"port":443}}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	refused := put("trino.example.com")
	assert.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
	assert.Contains(t, refused.Body.String(), "would send the password of this connection to a different address: lake.")
	assert.NotContains(t, refused.Body.String(), "real-1")
	assert.Empty(t, store.setCalls)
	assert.Equal(t, http.StatusOK, put("away.example.com").Code, "at its own address the password may change")
	store.instances[1].Config["password"] = "own"
	assert.Equal(t, http.StatusOK, put("trino.example.com").Code)
}
