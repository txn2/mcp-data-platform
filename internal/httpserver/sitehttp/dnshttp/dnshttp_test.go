package dnshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const text = "A `{{name}}` in {{zone}} to {{address4}}"

type store struct{ site.Store }

func (*store) Get(context.Context, string) (*site.Site, error) {
	return &site.Site{ID: "site_1", Name: "acme-shop", OwnerEmail: "jane@example.com"}, nil
}

func (s *store) GetByName(ctx context.Context, name string) (*site.Site, error) {
	return s.Get(ctx, name)
}

func (*store) Grants(context.Context, string) ([]site.Grant, error) { return nil, nil }

func (*store) HeldLevel(context.Context, string, string) (string, error) { return "", nil }

func deps() Deps {
	live := siteconfig.NewLive(siteconfig.Config{DNSInstructions: text, DomainAddresses: []string{"198.51.100.20"}})
	return Deps{Service: &sitesvc.Service{Store: &store{}, Live: live}, Live: live}
}

// as is deps() with every request made by email.
func as(email string) Deps {
	d := deps()
	d.Who = func(_ http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
		return teamhttp.Caller{Actor: sitesvc.Actor{Email: email}}, r, true
	}
	return d
}

func do(t *testing.T, d Deps, method, path, body string) (int, sitedns.Guide) {
	t.Helper()
	d.Fail = func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusForbidden) }
	mux := http.NewServeMux()
	Register(mux, d)
	RegisterAdmin(mux, func(h http.Handler) http.Handler { return h }, d)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	var g sitedns.Guide
	if w.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &g))
	}
	return w.Code, g
}

// #3136: the site's manager is answered the text filled in for what they
// type; someone who may not edit the site is refused.
func TestForSite(t *testing.T) {
	code, g := do(t, as("jane@example.com"), http.MethodGet, "/api/v1/portal/sites/acme-shop/dns-instructions?hostname=shop.example.org", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "A `shop` in example.org to 198.51.100.20", g.Instructions)
	assert.Contains(t, g.Prompt, "example.org")

	_, g = do(t, as("jane@example.com"), http.MethodGet, "/api/v1/portal/sites/acme-shop/dns-instructions?hostname=shop", "")
	assert.Equal(t, "A `the name` in your domain to 198.51.100.20", g.Instructions)
	assert.Empty(t, g.Prompt)

	code, _ = do(t, as("joe@example.com"), http.MethodGet, "/api/v1/portal/sites/acme-shop/dns-instructions?hostname=shop.example.org", "")
	assert.Equal(t, http.StatusForbidden, code)
}

// The administrators' preview fills the saved text, or the text and
// addresses sent; it refuses text over the limit and a body that is not JSON.
func TestPreview(t *testing.T) {
	const route = "/api/v1/admin/sites/dns-instructions"
	code, g := do(t, as(""), http.MethodPost, route, `{"hostname":"example.org"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "A `@` in example.org to 198.51.100.20", g.Instructions)

	_, g = do(t, as(""), http.MethodPost, route, `{"hostname":"shop.example.org","text":"{{address6}}","domain_addresses":["2001:db8::20"]}`)
	assert.Equal(t, "2001:db8::20", g.Instructions)

	code, _ = do(t, as(""), http.MethodPost, route, `{"hostname":"x.example.org","text":"`+strings.Repeat("é", siteconfig.MaxDNSInstructions+1)+`"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	code, _ = do(t, as(""), http.MethodPost, route, `not json`)
	assert.Equal(t, http.StatusBadRequest, code)
}
