package apiwire_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// The pages of operations show a person the services their persona reaches; any
// other answers as one that does not exist (#3424, #3425).
func TestThePagesOfOperationsFollowThePersona(t *testing.T) {
	deps := fixture(t)
	deps.Pages = &apibrowse.API{}
	mux := mountAs(t, deps, &portal.User{UserID: "u1", Email: "analyst@example.com", Roles: []string{analystRole}})
	get := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
		return w
	}
	var list apibrowse.ConnectionList
	require.NoError(t, json.Unmarshal(get("GET", "/api/v1/apis/list?q=example").Body.Bytes(), &list))
	assert.Equal(t, []apibrowse.Connection{{Name: "billing", Kind: "api", URL: "https://billing.example.com"}}, list.Items)
	assert.Equal(t, 1, list.All, "what the person does not reach is not counted")

	assert.Equal(t, http.StatusOK, get("GET", "/api/v1/apis/billing/operation-list").Code)
	hidden, missing := get("GET", "/api/v1/apis/internal/operation-list"), get("GET", "/api/v1/apis/nothing/operation-list")
	assert.Equal(t, http.StatusNotFound, hidden.Code)
	assert.Equal(t, missing.Body.String(), hidden.Body.String())
	assert.Equal(t, http.StatusNotFound, get("POST", "/api/v1/apis/internal/operations/x/try").Code)

	nobody := mountAs(t, deps, nil)
	w := httptest.NewRecorder()
	nobody.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/api/v1/apis/list", http.NoBody))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
