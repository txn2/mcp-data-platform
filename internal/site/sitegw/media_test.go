package sitegw

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepath"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

const mediaBucket = "resources"

// fakeMedia is a library holding a few files under one mounted folder.
type fakeMedia struct {
	mounts    []site.Mount
	files     map[string]string // tail under the folder -> content type
	objects   *memObjects
	mountErr  error
	findErr   error
	mountRead int
	// original is the name a file was given, by tail; finds counts the lookups.
	original map[string]string
	finds    atomic.Int64
	// from and until are when every file is served.
	from, until time.Time
}

func (f *fakeMedia) Mounts(context.Context, string, string) ([]site.Mount, error) {
	f.mountRead++
	return f.mounts, f.mountErr
}

func (f *fakeMedia) Find(_ context.Context, m site.Mount, rel string) (*MediaFile, error) {
	f.finds.Add(1)
	if f.findErr != nil {
		return nil, f.findErr
	}
	ct, ok := f.files[m.Folder+"/"+rel]
	if !ok {
		return nil, nil //nolint:nilnil // no file at that path
	}
	return &MediaFile{
		From: f.from, Until: f.until, Original: f.original[m.Folder+"/"+rel],
		Name: rel, ContentType: ct, ModTime: time.Unix(1700000000, 0),
		Object: blobserve.Object{Store: f.objects, Bucket: mediaBucket, Key: "resources/global/" + m.Folder + "/" + rel},
	}, nil
}

func mediaHarness(t *testing.T) (*harness, *fakeMedia) {
	t.Helper()
	media := &fakeMedia{
		mounts: []site.Mount{{Prefix: "/media/", Scope: "global", Folder: "sites/m"}},
		files:  map[string]string{"sites/m/logo.png": "image/png", "sites/m/page.html": "text/html", "sites/m/index.html": "image/png"},
	}
	h := newHarness(Deps{Media: media})
	media.objects = h.objects
	for tail, body := range map[string]string{"sites/m/logo.png": "PNGBYTES", "sites/m/page.html": "<script>x</script>", "sites/m/index.html": "MOUNTED"} {
		h.objects.bodies[objectName(mediaBucket, "resources/global/"+tail)] = []byte(body)
	}
	return h, media
}

func TestMedia_AMountedFileIsServedByRange(t *testing.T) {
	h, _ := mediaHarness(t)
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))

	rec := h.get(testSiteHost, "/media/logo.png")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "PNGBYTES", rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get(hdrType))
	assert.Equal(t, cacheRevalidate, rec.Header().Get(hdrCache))
	assert.NotEmpty(t, rec.Header().Get(headerETag))

	ranged := h.do(http.MethodGet, testSiteHost, "/media/logo.png", http.Header{"Range": {"bytes=0-2"}})
	assert.Equal(t, http.StatusPartialContent, ranged.Code)
	assert.Equal(t, "PNG", ranged.Body.String())
}

func TestMedia_AnActiveTypeIsADownload(t *testing.T) {
	h, _ := mediaHarness(t)
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))
	rec := h.get(testSiteHost, "/media/page.html")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "attachment", "a media folder is never a second site")
	assert.Equal(t, nosniff, rec.Header().Get(hdrNosniff))
}

func TestMedia_AReleaseFileWinsAndAMissIsTheNotFoundPage(t *testing.T) {
	h, _ := mediaHarness(t)
	h.mapHost(h.addRelease(1, nil,
		testFile{path: indexFile, body: "home", contentType: ctHTML},
		testFile{path: "media/index.html", body: "FROM THE RELEASE", contentType: ctHTML},
		testFile{path: notFound, body: "nothing here", contentType: ctHTML},
	))
	rec := h.get(testSiteHost, "/media/index.html")
	assert.Equal(t, "FROM THE RELEASE", rec.Body.String(), "a release file at the same path wins over a mount")

	for _, p := range []string{"/media/missing.png", "/elsewhere.png"} {
		rec := h.get(testSiteHost, p)
		assert.Equal(t, http.StatusNotFound, rec.Code, p)
		assert.Equal(t, "nothing here", rec.Body.String(), p)
	}
}

func TestMedia_APrivateEnvironmentKeepsItPrivate(t *testing.T) {
	h, _ := mediaHarness(t)
	rel := h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML})
	h.store.hosts[testSiteHost] = &site.Route{SiteID: testSiteID, Site: "marketing", Environment: "prod", Release: rel, Private: true}
	// A private route answers only through an access guard; with none, the
	// mounted file is never served.
	rec := h.get(testSiteHost, "/media/logo.png")
	assert.NotEqual(t, "PNGBYTES", rec.Body.String())
}

func TestMedia_ReadsAreCachedAndFailuresAnswer(t *testing.T) {
	h, media := mediaHarness(t)
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))
	h.get(testSiteHost, "/media/logo.png")
	h.get(testSiteHost, "/media/logo.png")
	assert.Equal(t, 1, media.mountRead, "a site's mounts are read once per route lifetime")
	h.gateway.Invalidate("")
	h.get(testSiteHost, "/media/logo.png")
	assert.Equal(t, 2, media.mountRead, "a change on this replica is read at once")

	media.findErr = errors.New("down")
	h.gateway.Invalidate("")
	assert.Equal(t, http.StatusServiceUnavailable, h.get(testSiteHost, "/media/logo.png").Code)

	media.findErr, media.mountErr = nil, errors.New("down")
	h.gateway.Invalidate("")
	assert.Equal(t, http.StatusNotFound, h.get(testSiteHost, "/media/logo.png").Code, "mounts that cannot be read serve nothing")

	media.mountErr = nil
	h.gateway.Invalidate("")
	delete(h.objects.bodies, objectName(mediaBucket, "resources/global/sites/m/logo.png"))
	rec := h.get(testSiteHost, "/media/logo.png")
	assert.Equal(t, http.StatusNotFound, rec.Code, "a record whose object is gone answers not found")
	assert.Empty(t, rec.Header().Get(hdrCache))
}

// A content folder's records are pages, not files (#2955).
func TestMedia_AContentRecordIsNotServedAsAFile(t *testing.T) {
	h, media := mediaHarness(t)
	media.mounts[0].Content = true
	for _, p := range []string{"posts/a.json", "posts/a.png", "posts/deep/a.json", "a.json"} {
		media.files["sites/m/"+p] = "image/png"
		h.objects.bodies[objectName(mediaBucket, "resources/global/sites/m/"+p)] = []byte("x")
	}
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))
	assert.Equal(t, http.StatusNotFound, h.get(testSiteHost, "/media/posts/a.json").Code)
	for _, p := range []string{"posts/a.png", "posts/deep/a.json", "a.json"} {
		assert.Equal(t, http.StatusOK, h.get(testSiteHost, "/media/"+p).Code, p)
	}
}

// An environment that serves a render serves its files in place of the
// release's.
func TestARenderIsServedInPlaceOfItsRelease(t *testing.T) {
	h := newHarness(Deps{})
	rel := h.addRelease(1, nil, testFile{path: indexFile, body: "release", contentType: ctHTML})
	other := h.addRelease(2, nil, testFile{path: indexFile, body: "rendered", contentType: ctHTML}, testFile{path: "posts/a/index.html", body: "post", contentType: ctHTML})
	h.mapHost(rel)
	assert.Equal(t, "release", h.get(testSiteHost, "/").Body.String())
	rel.RenderID = other.ID
	assert.Equal(t, "rendered", h.get(testSiteHost, "/").Body.String())
	assert.Equal(t, "post", h.get(testSiteHost, "/posts/a/").Body.String())
}

// Outside its times a mounted file answers as one that was never there, to
// every way of asking, whatever this replica holds of it (#3253).
func TestMedia_AFileIsNowhereOutsideItsTimes(t *testing.T) {
	for _, page := range []bool{true, false} {
		h, media := mediaHarness(t)
		files := []testFile{{path: indexFile, body: "home", contentType: ctHTML}}
		if page {
			files = append(files, testFile{path: notFound, body: "nothing here", contentType: ctHTML})
		}
		h.mapHost(h.addRelease(1, nil, files...))
		now := time.Unix(1800000000, 0)
		h.gateway.deps.Now = func() time.Time { return now }
		media.from, media.until = now.Add(time.Hour), now.Add(2*time.Hour)

		same := func(why string) {
			t.Helper()
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				for _, hdr := range []http.Header{nil, {"Range": {"bytes=0-2"}}, {"If-None-Match": {"*"}}, {headerAcceptEnc: {"br, gzip"}}} {
					hidden := h.do(method, testSiteHost, "/media/logo.png", hdr)
					never := h.do(method, testSiteHost, "/media/never.png", hdr)
					require.Equal(t, http.StatusNotFound, never.Code)
					assert.Equal(t, never.Code, hidden.Code, why)
					assert.Equal(t, never.Body.String(), hidden.Body.String(), why)
					assert.Equal(t, never.Header(), hidden.Header(), why)
				}
			}
		}
		same("before its time")
		now = media.from
		rec := h.get(testSiteHost, "/media/logo.png")
		require.Equal(t, "PNGBYTES", rec.Body.String(), "served from the moment it names, though the replica read it before")
		now = media.until
		same("from the moment its time ends")

		// The database is down, and the replica answers from what it holds.
		media.findErr = errors.New("down")
		same("while the database is down")
	}
}

// No cache keeps a file past the time it stops being served.
func TestMedia_NoCacheOutlivesAFilesTime(t *testing.T) {
	h, media := mediaHarness(t)
	now := time.Unix(1800000000, 0)
	h.gateway.deps.Now = func() time.Time { return now }
	media.files["sites/m/photo.3f2a9c1b.webp"] = "image/webp"
	h.objects.bodies[objectName(mediaBucket, "resources/global/sites/m/photo.3f2a9c1b.webp")] = []byte("WEBP")
	h.mapHost(h.addRelease(1, nil, testFile{path: indexFile, body: "home", contentType: ctHTML}))
	h.store.hosts[testSiteHost].SharedCacheSeconds = 60
	header := func() string {
		h.gateway.Invalidate("")
		return h.get(testSiteHost, "/media/photo.3f2a9c1b.webp").Header().Get(hdrCache)
	}
	assert.Equal(t, cacheImmutable, header())
	media.until = now.Add(20 * time.Second)
	assert.Equal(t, "public, max-age=0, s-maxage=20, must-revalidate", header())
	media.until = now.Add(time.Hour)
	assert.Equal(t, "public, max-age=0, s-maxage=60, must-revalidate", header())
	media.from, media.until = now.Add(-time.Hour), time.Time{}
	assert.Equal(t, "public, max-age=0, s-maxage=60, must-revalidate", header(), "nor for good, as its time may be moved")
}

// A page made from content is held no longer than until its content next
// changes by the clock, and never for good.
func TestPages_NoCacheOutlivesTheNextTime(t *testing.T) {
	h := newHarness(Deps{})
	now := time.Unix(1800000000, 0)
	h.gateway.deps.Now = func() time.Time { return now }
	rel := baseRelease(h)
	h.mapHost(rel)
	route := h.store.hosts[testSiteHost]
	route.SharedCacheSeconds = 60
	for left, want := range map[time.Duration]string{
		0: cacheRevalidate, -time.Minute: cacheRevalidate, 500 * time.Millisecond: cacheRevalidate,
		7 * time.Second: "public, max-age=0, s-maxage=7, must-revalidate", time.Hour: "public, max-age=0, s-maxage=60, must-revalidate",
	} {
		route.ContentUntil = now.Add(left)
		h.gateway.Invalidate("")
		assert.Equal(t, want, h.get(testSiteHost, "/").Header().Get(hdrCache), left.String())
	}

	for storedIn, want := range map[string]string{"": cacheImmutable, site.RenderPrefix + "render_1": cacheRevalidate} {
		w := httptest.NewRecorder()
		f := site.File{Path: "posts/launch.3f2a9c1b.css", SHA256: "x", ContentType: ctHTML, StoredIn: storedIn}
		h.objects.bodies[objectName(h.gateway.deps.Bucket, sitepath.ObjectKey(testSiteID, f, ""))] = []byte("x")
		h.gateway.serveFile(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody),
			&site.Route{SiteID: testSiteID}, f, http.StatusOK)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, want, w.Header().Get(hdrCache), storedIn)
	}
}
