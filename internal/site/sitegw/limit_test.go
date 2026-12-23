package sitegw

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
)

func TestLimit_ASiteOverItsLimitIsRefusedAndOthersAreNot(t *testing.T) {
	h := newHarness(Deps{Config: siteconfig.Config{MaxConcurrent: 4, MaxConcurrentPerSite: 1}})
	h.mapHost(baseRelease(h))
	require.True(t, h.gateway.limiter.Take(kindSite+pathSep+testSiteID))

	rec := h.get(testSiteHost, "/")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "1", rec.Header().Get("Retry-After"))
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.True(t, h.gateway.limiter.Take(kindSite+pathSep+"another"), "one busy site leaves room for the rest")

	h.gateway.limiter.Done(kindSite + pathSep + testSiteID)
	for range 5 {
		assert.Equal(t, http.StatusOK, h.get(testSiteHost, "/").Code, "a place is given back")
	}
}

// startedWriter runs begun as the answer's first byte is sent.
type startedWriter struct {
	http.ResponseWriter
	begun func()
}

func (s startedWriter) WriteHeader(code int) {
	s.begun()
	s.ResponseWriter.WriteHeader(code)
}

func TestLimit_AReaderHoldsNoPlace(t *testing.T) {
	h := newHarness(Deps{Config: siteconfig.Config{MaxConcurrentPerSite: 1}})
	h.mapHost(baseRelease(h))
	inner := 0
	w := startedWriter{httptest.NewRecorder(), func() { inner = h.get(testSiteHost, "/style.css").Code }}
	h.handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+testSiteHost+"/", nil))
	assert.Equal(t, http.StatusOK, inner)
}

func TestSharedCache_IsForPublicFilesAlone(t *testing.T) {
	h := newHarness(Deps{})
	rel := baseRelease(h)
	h.mapHost(rel)
	assert.NotContains(t, h.get(testSiteHost, "/").Header().Get("Cache-Control"), "s-maxage", "off unless asked for")

	shared := func(private bool) *site.Route {
		return &site.Route{SiteID: testSiteID, Site: "marketing", Environment: "prod", Release: rel, SharedCacheSeconds: 10, Private: private}
	}
	assert.Equal(t, "public, max-age=0, s-maxage=10, must-revalidate", cacheFor(shared(false), false, time.Time{}, time.Now()))
	assert.NotContains(t, cacheFor(shared(true), false, time.Time{}, time.Now()), "s-maxage")
	assert.NotContains(t, cacheFor(shared(true), false, time.Time{}, time.Now()), "public")
}
