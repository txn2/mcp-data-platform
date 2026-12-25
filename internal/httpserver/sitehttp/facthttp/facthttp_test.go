package facthttp

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site/sitefacts"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func TestFacts(t *testing.T) {
	w := sitetest.New()
	Register(w.Mux, Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Facts: &sitefacts.Service{
		Sites: w.Service, Store: w.Store, Internal: func(context.Context) (int, error) { return 0, errors.New("down") },
	}})
	status, body := w.Do(t.Context(), sitetest.Vi, http.MethodGet, "/facts", nil)
	assert.Equal(t, http.StatusOK, status)
	assert.NotContains(t, body, `"dev"`)
	status, _ = w.Do(t.Context(), sitetest.Joe, http.MethodGet, "/facts", nil)
	assert.Equal(t, http.StatusNotFound, status)
	status, _ = w.Do(t.Context(), sitetest.Jane, http.MethodGet, "/facts", nil)
	assert.Equal(t, http.StatusInternalServerError, status)
}
