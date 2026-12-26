package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connprobe"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// The last administrator stays, and the page says why.
func TestDeleteUser_KeepsAnAdministrator(t *testing.T) {
	store := newFakeUserStore()
	require.NoError(t, store.Insert(t.Context(), user.User{Email: "last@example.com"}))
	require.NoError(t, store.Insert(t.Context(), user.User{Email: "other@example.com"}))
	h := NewHandler(Deps{
		UserStore: store, PersonaRegistry: &mockPersonaRegistry{}, ConfigStore: &mockConfigStore{mode: "database"},
		KeepAnAdmin: func(ctx context.Context, c people.Change, write func(context.Context) error) error {
			if c.Gone == "last@example.com" {
				return &people.RefusalError{Code: "last_admin", Message: "Nobody else can administer the platform."}
			}
			return write(ctx)
		},
	}, nil)
	w := doUserReq(t, h, http.MethodDelete, "/api/v1/admin/users/last@example.com", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "Nobody else can administer the platform.", detailOf(t, w))
	_, err := store.Get(t.Context(), "last@example.com")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, doUserReq(t, h, http.MethodDelete, "/api/v1/admin/users/other@example.com", "").Code)
	_, err = store.Get(t.Context(), "other@example.com")
	assert.ErrorIs(t, err, user.ErrNotFound)
}

func TestWritePersonaError_ARefusal(t *testing.T) {
	w := httptest.NewRecorder()
	writePersonaError(w, "admin", "failed to save persona", &people.RefusalError{Message: "Nobody else can administer the platform."})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "Nobody else can administer the platform.", detailOf(t, w))
}

func TestWritePromptWriteError(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		says   string
	}{
		{prompt.ErrNameTaken, http.StatusConflict, prompt.ErrNameTaken.Error()},
		{prompt.ErrLimit, http.StatusBadRequest, prompt.ErrLimit.Error()},
		{errors.New("password=hush"), http.StatusInternalServerError, "failed to update prompt"},
	} {
		w := httptest.NewRecorder()
		writePromptWriteError(w, c.err, "failed to update prompt")
		assert.Equal(t, c.status, w.Code)
		assert.Equal(t, c.says, detailOf(t, w))
	}
}

func TestANameAKeyCannotHave(t *testing.T) {
	w := httptest.NewRecorder()
	writeAuthKeyIssueError(w, "a b", "", apikeyissue.ErrName)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, apikeyissue.NameRule+".", detailOf(t, w))
}

func TestKeyAddress(t *testing.T) {
	h := NewHandler(Deps{APIKeyManager: &mockAPIKeyManager{keys: []auth.APIKeySummary{
		{Name: "etl", Email: "data@example.com"}, {Name: "bare"},
	}}, PersonaRegistry: &mockPersonaRegistry{}}, nil)
	assert.Equal(t, "data@example.com", h.keyAddress("etl", "etl@keys.local"))
	assert.Equal(t, "bare@keys.local", h.keyAddress("bare", "bare@keys.local"), "a key with no contact is reached at the address it acts under")
}

// The outcome of a test is kept for the list, whichever it is.
func TestTestConnectionInstance_KeepsTheOutcome(t *testing.T) {
	type kept struct {
		kind, name string
		ok         bool
	}
	var got []kept
	for _, ok := range []bool{true, false} {
		tk := &mockProbeToolkit{kind: "trino", name: "trino", result: connprobe.Result{OK: ok, Error: "no route"}}
		h := probeTestHandler(tk)
		h.deps.ConnectionTests = func(_ context.Context, kind, name string, out connhealth.Test) {
			got = append(got, kept{kind, name, out.OK})
		}
		postTest(t, h, "trino")
	}
	assert.Equal(t, []kept{{"trino", "warehouse", true}, {"trino", "warehouse", false}}, got)
}

func TestCatalogsNameWhatUsesThem(t *testing.T) {
	store := apicatalog.NewMemoryStore()
	require.NoError(t, store.CreateCatalog(t.Context(), apicatalog.Catalog{ID: "shop", Name: "shop"}))
	conns := &mockConnectionStore{instances: []platform.ConnectionInstance{
		{Kind: "api", Name: "storefront", Config: map[string]any{"catalog_id": "shop", "base_url": "https://shop.example.com", "credential": "s3cret"}},
		{Kind: "trino", Name: "warehouse", Config: map[string]any{"catalog_id": "shop"}},
	}}
	h := NewHandler(Deps{APICatalogStore: store, ConnectionStore: conns, ConfigStore: &mockConfigStore{mode: "database"}, DatabaseAvailable: true, Config: fileDeclaredConfig(t)}, nil)
	users, err := h.catalogUsers(t.Context())
	require.NoError(t, err)
	require.Len(t, users["shop"], 1, "a warehouse has no API catalog")
	assert.Equal(t, "storefront", users["shop"][0].Name)
	assert.False(t, users["shop"][0].File)

	w := doJSON(t, h, http.MethodDelete, "/api/v1/admin/api-catalogs/shop", nil)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "s3cret")
	conns.listErr = errors.New("password=hush")
	_, err = h.catalogUsers(t.Context())
	require.Error(t, err)
	w = doJSON(t, h, http.MethodDelete, "/api/v1/admin/api-catalogs/shop", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code, "a catalog whose users are not known is not deleted")
	assert.NotContains(t, w.Body.String(), "hush")
	_, err = store.GetCatalog(t.Context(), "shop")
	assert.NoError(t, err)
}

func TestOldDescription(t *testing.T) {
	conns := &mockConnectionStore{getResult: &platform.ConnectionInstance{Kind: "api", Name: "shop", Config: map[string]any{"openapi_spec": "openapi: 3.0.0"}}}
	h := NewHandler(Deps{ConnectionStore: conns, ConfigStore: &mockConfigStore{mode: "database"}}, nil)
	text, err := h.oldDescription(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, "openapi: 3.0.0", text)
	conns.getErr = platform.ErrConnectionNotFound
	text, err = h.oldDescription(t.Context(), "gone")
	require.NoError(t, err)
	assert.Empty(t, text)
	conns.getErr = errors.New("down")
	_, err = h.oldDescription(t.Context(), "shop")
	assert.Error(t, err)
	w := doJSON(t, h, http.MethodPut, "/api/v1/admin/connection-instances/api/shop/catalog", map[string]any{"catalog_id": "shop-3"})
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Empty(t, conns.setCalls, "settings that could not be read are not written")
}

func TestGatewayTools(t *testing.T) {
	_, live := NewHandler(Deps{}, nil).gatewayTools("crm")
	assert.False(t, live)
	gw := gatewaykit.New("mcp")
	t.Cleanup(func() { _ = gw.Close() })
	h := NewHandler(Deps{ToolkitRegistry: &mockToolkitRegistry{rawToolkits: []registry.Toolkit{gw}}}, nil)
	tools, live := h.gatewayTools("crm")
	assert.False(t, live, "a connection the gateway does not have is not live")
	assert.Empty(t, tools)
}

// A server whose configuration is a file refuses, and says so.
func TestHidingAToolTheFileDecides(t *testing.T) {
	h := NewHandler(Deps{
		ToolkitRegistry: &mockToolkitRegistry{allResult: []mockToolkit{{kind: "trino", name: "trino", tools: []string{"trino_query"}}}},
		ConfigStore:     &mockConfigStore{mode: "file"}, PersonaRegistry: &mockPersonaRegistry{}, Config: testConfig(), MCPServer: newTestMCPServer(),
	}, nil)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(`{"hidden":true}`))
	r.SetPathValue("name", "trino_query")
	w := httptest.NewRecorder()
	h.setToolVisibility(w, r)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, detailOf(t, w), "configuration file")
}
