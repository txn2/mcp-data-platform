package listhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitelist"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

type nobody struct{}

func (nobody) Names(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func TestList(t *testing.T) {
	w := sitetest.New()
	in := true
	Register(w.Mux, Deps{
		Sites: w.Service, Fail: sitetest.Fail, Who: func(_ http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
			return teamhttp.Caller{Actor: sitetest.Jane, CanCreate: true}, r, in
		},
		PagesDomain: func() string { return "pages.example.net" },
		Lister: &sitelist.Lister{
			Sites: w.Service, Store: w.Store, People: nobody{}, Decorate: func(_ context.Context, d []site.Domain) []site.Domain { return d },
			Traffic: func(context.Context, string, time.Time) (map[string]map[string]sitetraffic.Counts, error) {
				return map[string]map[string]sitetraffic.Counts{}, nil
			},
		},
	})
	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.Mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/sites/list"+query, nil))
		return rec
	}
	body := get("?group=project&sort=-name").Body.String()
	for _, want := range []string{`"can_create":true`, `"pages_domain":"pages.example.net"`, `"groups"`, `"shop"`} {
		assert.Contains(t, body, want)
	}
	assert.Equal(t, http.StatusBadRequest, get("?sort=none").Code)
	w.Store.Err = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, get("").Code)
	in = false
	assert.Empty(t, get("").Body.String(), "who asks has answered already")
}
