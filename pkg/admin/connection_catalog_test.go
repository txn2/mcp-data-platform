package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestSetConnectionCatalog (#3457): a connection is given another catalog with
// its other settings as they are, its password too.
func TestSetConnectionCatalog(t *testing.T) {
	store := &mockConnectionStore{
		instances: []platform.ConnectionInstance{{Kind: "api", Name: "shop"}},
		getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Description: "Orders", Config: map[string]any{
			"base_url": "https://shop.example.com", "catalog_id": "shop-2", "credential": "s3cret",
		}},
	}
	h := NewHandler(Deps{Config: fileDeclaredConfig(t), ConnectionStore: store, ConfigStore: &mockConfigStore{mode: "database"}}, nil)
	put := func(kind, name, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPut,
			"/api/v1/admin/connection-instances/"+kind+"/"+name+"/catalog", strings.NewReader(body)))
		return w
	}
	w := put("api", "shop", `{"catalog_id":"shop-3"}`)
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "s3cret")
	if assert.Len(t, store.setCalls, 1) {
		saved := store.setCalls[0]
		assert.Equal(t, "shop-3", saved.Config["catalog_id"])
		assert.Equal(t, "https://shop.example.com", saved.Config["base_url"])
		assert.Equal(t, "s3cret", saved.Config["credential"])
		assert.Equal(t, "Orders", saved.Description)
	}
	assert.Equal(t, http.StatusConflict, put("api", "acme", `{"catalog_id":"shop-3"}`).Code, "one of the configuration file")
	assert.Equal(t, http.StatusBadRequest, put("trino", "warehouse", `{"catalog_id":"shop-3"}`).Code)
	assert.Equal(t, http.StatusBadRequest, put("api", "shop", `{}`).Code)
	assert.Equal(t, http.StatusBadRequest, put("api", "shop", `{"base_url":"https://other.example.com"}`).Code)
	store.getErr = platform.ErrConnectionNotFound
	assert.Equal(t, http.StatusNotFound, put("api", "gone", `{"catalog_id":"shop-3"}`).Code)
	assert.Len(t, store.setCalls, 1)
}
