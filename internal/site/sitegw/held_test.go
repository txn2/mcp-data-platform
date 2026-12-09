package sitegw

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

var errDown = errors.New("the database is down")

// watched is a harness that hears of changes, serving one public page.
func watched(t *testing.T) (*harness, *sitecache.Changes) {
	t.Helper()
	routes := &sitecache.Changes{}
	h := newHarness(Deps{Routes: routes, MediaChanges: &sitecache.Changes{}})
	h.mapHost(baseRelease(h))
	require.Equal(t, http.StatusOK, h.get(testSiteHost, "/").Code)
	return h, routes
}

func TestHeld_AWarmRequestReadsNothingWhileNothingChanges(t *testing.T) {
	h, routes := watched(t)
	later := time.Now().Add(time.Hour)
	clockAt(h.gateway, later)
	routes.Confirm(later)
	reads, files, gets := h.store.routeHostReads, h.store.fileReads, len(h.objects.gets)
	for _, p := range []string{"/", "/style.css", "/no-such-page"} {
		h.get(testSiteHost, p)
		h.get(testSiteHost, p)
	}
	assert.Equal(t, reads, h.store.routeHostReads, "a route lasts until something changes")
	assert.Equal(t, files, h.store.fileReads)
	assert.LessOrEqual(t, len(h.objects.gets), gets+2, "each file is read once")
}

func TestHeld_AChangeElsewhereIsReadWithinTheGrace(t *testing.T) {
	h, routes := watched(t)
	h.repoint(testSiteHost, h.addRelease(2, nil, testFile{path: indexFile, body: "release two", contentType: ctHTML}))
	routes.Changed()
	require.Eventually(t, func() bool { return h.get(testSiteHost, "/").Body.String() == "release two" }, 5*time.Second, 5*time.Millisecond)

	h.repoint(testSiteHost, h.addRelease(3, nil, testFile{path: indexFile, body: "release three", contentType: ctHTML}))
	routes.Changed()
	clockAt(h.gateway, time.Now().Add(time.Minute))
	assert.Equal(t, "release three", h.get(testSiteHost, "/").Body.String(), "past the grace a request waits for what is true now")
}

func TestHeld_AnOutageLeavesPublicPagesUpAndRefusesPrivateOnes(t *testing.T) {
	h, _ := watched(t)
	own := h.addRelease(2, nil, testFile{path: indexFile, body: "private", contentType: ctHTML})
	h.store.own["marketing"] = &site.Route{SiteID: testSiteID, Site: "marketing", Environment: "prod", Release: own, Private: true}
	h.get(testOwnHost, "/")

	h.store.routeHostErr, h.store.ownErr, h.store.hostsErr, h.store.filesErr = errDown, errDown, errDown, errDown
	clockAt(h.gateway, time.Now().Add(time.Minute))
	assert.Equal(t, "home", h.get(testSiteHost, "/").Body.String())
	assert.Equal(t, http.StatusServiceUnavailable, h.get(testOwnHost, "/").Code, "who may open a private address cannot be checked")

	clockAt(h.gateway, time.Now().Add(outageFor+time.Minute))
	assert.Equal(t, http.StatusServiceUnavailable, h.get(testSiteHost, "/").Code, "past the limit a public address is refused too")

	h.store.routeHostErr, h.store.filesErr = nil, nil
	h.repoint(testSiteHost, own)
	assert.Equal(t, "private", h.get(testSiteHost, "/").Body.String(), "once the database answers, what it says is served")
}

func TestHeld_AMoveOnThisReplicaIsNeverOutlived(t *testing.T) {
	h, _ := watched(t)
	h.gateway.Invalidate(testSiteHost)
	h.store.routeHostErr = errDown
	assert.Equal(t, http.StatusServiceUnavailable, h.get(testSiteHost, "/").Code, "what it replaced is forgotten, not served through an outage")
}

func TestHeld_PathsAndHostsThatDoNotExistEvictNothingThatDoes(t *testing.T) {
	h := newHarness(Deps{Config: siteconfig.Config{Cache: siteconfig.CacheConfig{MemoryBytes: 1 << 20}}, Routes: &sitecache.Changes{}})
	h.mapHost(baseRelease(h))
	clockAt(h.gateway, time.Now())
	h.get(testSiteHost, "/")
	reads := h.store.routeHostReads
	for i := range 2000 {
		h.get("nobody"+strconv.Itoa(i)+"."+testPagesDomain, "/")
	}
	assert.Equal(t, http.StatusOK, h.get(testSiteHost, "/").Code)
	assert.Equal(t, reads, h.store.routeHostReads, "the site's route is still held")
	assert.LessOrEqual(t, h.gateway.routes.Misses.Used(), int64(1<<20)*missShare/wholePercent)
	assert.Positive(t, h.gateway.routes.Misses.Len(), "they are evicted one at a time, not all at once")
}

func TestHeld_ReleasesStayWithinTheMemoryLimit(t *testing.T) {
	const memory = 1 << 20
	h := newHarness(Deps{Config: siteconfig.Config{Cache: siteconfig.CacheConfig{MemoryBytes: memory}}})
	for n := 1; n <= 40; n++ {
		files := make([]testFile, 0, 100)
		for i := range 100 {
			files = append(files, testFile{path: "page-" + strconv.Itoa(i) + ".html", body: strconv.Itoa(n) + strings.Repeat("x", 200) + strconv.Itoa(i), contentType: ctHTML})
		}
		h.mapHost(h.addRelease(n, nil, files...))
		require.Equal(t, http.StatusOK, h.get(testSiteHost, "/page-0").Code)
	}
	used := h.gateway.manifests.Used() + h.gateway.cache.used + h.gateway.routes.Found.Used() + h.gateway.routes.Misses.Used()
	assert.LessOrEqual(t, used, int64(memory))
	assert.Greater(t, h.gateway.manifests.Len(), 1)
}

func TestHeld_AnApplicationTakingALabelIsSeenAtOnce(t *testing.T) {
	ph := newPageHarness()
	ph.gateway.deps.Routes = &sitecache.Changes{}
	found, err := ph.gateway.namesApplication(t.Context(), "shop")
	require.NoError(t, err)
	assert.True(t, found)
	found, err = ph.gateway.namesApplication(t.Context(), "nobody")
	require.NoError(t, err)
	assert.False(t, found)
}

// bigMedia is a site with one mounted JSON file of a known size.
func bigMedia(t *testing.T) (*harness, *sizedMedia) {
	t.Helper()
	m := &sizedMedia{name: "listings.json", contentType: "application/json", body: `{"rows":"` + strings.Repeat("listing ", 4000) + `"}`, at: time.Unix(1700000000, 0)}
	m.mounts = []site.Mount{{Prefix: "/content/", Scope: "global", Folder: "news"}}
	h := newHarness(Deps{Media: m})
	m.objects = h.objects
	m.store()
	h.mapHost(baseRelease(h))
	clockAt(h.gateway, time.Now())
	return h, m
}

// sizedMedia is a library whose records say what their objects hold, as the
// platform's do.
type sizedMedia struct {
	fakeMedia
	name, contentType, body string
	at                      time.Time
	finds                   int
}

func (m *sizedMedia) store() { m.objects.bodies[objectName(mediaBucket, m.name)] = []byte(m.body) }

func (m *sizedMedia) Find(_ context.Context, _ site.Mount, rel string) (*MediaFile, error) {
	m.finds++
	if rel != m.name {
		return nil, nil //nolint:nilnil // no file at that path
	}
	return &MediaFile{Name: m.name, ContentType: m.contentType, ModTime: m.at, Object: blobserve.Object{Store: m.objects, Bucket: mediaBucket, Key: m.name, Size: int64(len(m.body))}}, nil
}

func TestMedia_AMountedFileIsHeldAndCompressed(t *testing.T) {
	h, m := bigMedia(t)
	for _, enc := range []string{"br", "gzip"} {
		// A file not yet compressed is sent as it is after compressWait.
		var rec *httptest.ResponseRecorder
		require.Eventually(t, func() bool {
			rec = h.do(http.MethodGet, testSiteHost, "/content/listings.json", http.Header{headerAcceptEnc: {enc}})
			return rec.Header().Get(headerContentEnc) == enc
		}, 30*time.Second, 5*time.Millisecond)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Less(t, rec.Body.Len(), len(m.body)/10)
		assert.Contains(t, rec.Header().Values(hdrVary), headerAcceptEnc)
		assert.Equal(t, "application/json", rec.Header().Get(hdrType))
		again := h.do(http.MethodGet, testSiteHost, "/content/listings.json", http.Header{headerAcceptEnc: {enc}, "If-None-Match": {rec.Header().Get(headerETag)}})
		assert.Equal(t, http.StatusNotModified, again.Code)
	}
	plain := h.get(testSiteHost, "/content/listings.json")
	assert.Equal(t, m.body, plain.Body.String())
	assert.Empty(t, plain.Header().Get(headerContentEnc))
	ranged := h.do(http.MethodGet, testSiteHost, "/content/listings.json", http.Header{"Range": {"bytes=0-3"}})
	assert.Equal(t, `{"ro`, ranged.Body.String())
	assert.Len(t, h.objects.gets, 1, "the object is read once")
	assert.Equal(t, 1, m.finds, "and the library asked once")

	h.get(testSiteHost, "/content/none.json")
	h.get(testSiteHost, "/content/none.json")
	assert.Equal(t, 2, m.finds, "a path that names no file is asked once too")

	m.body, m.at = `{"rows":"replaced"}`, m.at.Add(time.Second)
	m.store()
	clockAt(h.gateway, time.Now().Add(time.Minute))
	assert.Equal(t, m.body, h.get(testSiteHost, "/content/listings.json").Body.String(), "a replaced file is served")
}

func TestMedia_AFingerprintedNameIsKeptByBrowsersOnAPublicAddress(t *testing.T) {
	h, m := bigMedia(t)
	assert.Equal(t, cacheRevalidate, h.get(testSiteHost, "/content/listings.json").Header().Get(hdrCache))
	m.name = "photo.3f2a9c1b.webp"
	m.contentType = "image/webp"
	m.store()
	assert.Equal(t, cacheImmutable, h.get(testSiteHost, "/content/photo.3f2a9c1b.webp").Header().Get(hdrCache))
}

// What a warm replica does for a public page, for one revalidated and for a
// path the site does not hold (#2965).
func BenchmarkServeAPage(b *testing.B)         { benchServe(b, "/", false) }
func BenchmarkServeARevalidation(b *testing.B) { benchServe(b, "/", true) }
func BenchmarkServeAMiss(b *testing.B)         { benchServe(b, "/missing", false) }

func benchServe(b *testing.B, path string, revalidate bool) {
	b.Helper()
	h := newHarness(Deps{})
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: strings.Repeat("home ", 400), contentType: ctHTML}))
	req := httptest.NewRequestWithContext(b.Context(), http.MethodGet, "http://"+testSiteHost+path, http.NoBody)
	if revalidate {
		req.Header.Set("If-None-Match", h.get(testSiteHost, path).Header().Get("ETag"))
	}
	b.ReportAllocs()
	for b.Loop() {
		h.handler.ServeHTTP(httptest.NewRecorder(), req)
	}
}
