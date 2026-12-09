package sitegw

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

// Media is what a site's mounts serve (#2591): the folders mounted at URL
// prefixes, and the file a mounted path names.
type Media interface {
	Mounts(ctx context.Context, siteID, env string) ([]site.Mount, error)
	// Find is the file at rel under a mount, nil when there is none.
	Find(ctx context.Context, m site.Mount, rel string) (*MediaFile, error)
}

// MediaFile is one file a mount serves.
type MediaFile struct {
	Name        string
	ContentType string
	ModTime     time.Time
	Object      blobserve.Object
}

// mountsOf is the folders an environment serves.
func (g *Gateway) mountsOf(ctx context.Context, route *site.Route) ([]site.Mount, error) {
	outlives := func([]site.Mount) bool { return !route.Private }
	return g.mounts.Get(ctx, "mounts "+route.SiteID+" "+route.Environment, outlives, func(ctx context.Context) (sitecache.Loaded[[]site.Mount], error) { //nolint:wrapcheck // logged by the caller
		mounts, err := g.deps.Media.Mounts(ctx, route.SiteID, route.Environment)
		size := int64(mountCost * (len(mounts) + 1))
		return sitecache.Loaded[[]site.Mount]{Value: mounts, Size: size}, err //nolint:wrapcheck // logged by the caller
	})
}

// mediaAt is the file at rel under a mount, nil when there is none.
func (g *Gateway) mediaAt(ctx context.Context, route *site.Route, m site.Mount, rel string) (*MediaFile, error) {
	outlives := func(*MediaFile) bool { return !route.Private }
	key := "media " + strconv.Quote(m.Scope) + strconv.Quote(m.ScopeID) + strconv.Quote(m.Folder) + rel
	return g.media.Get(ctx, key, outlives, func(ctx context.Context) (sitecache.Loaded[*MediaFile], error) { //nolint:wrapcheck // said by the caller
		f, err := g.deps.Media.Find(ctx, m, rel)
		return sitecache.Loaded[*MediaFile]{Value: f, Size: mediaCost, Miss: f == nil}, err //nolint:wrapcheck // said by the caller
	})
}

// serveMedia answers a path a mount serves, and reports whether it did. A
// file is served by range with its validators, an active type (HTML, SVG,
// JavaScript, XML) as a download, so a media folder cannot become a second,
// unreviewed site. A path no mount serves, or no file at it, is left to the
// redirects and the not-found page.
func (g *Gateway) serveMedia(w http.ResponseWriter, r *http.Request, route *site.Route, p string) bool {
	if g.deps.Media == nil {
		return false
	}
	mounts, err := g.mountsOf(r.Context(), route)
	if err != nil {
		reqlog.Failed(r, "sites: reading a site's media failed", err)
		return false
	}
	m, rel, ok := site.MountFor(mounts, p)
	if !ok || (m.Content && siterender.IsContentRecord(rel)) {
		return false
	}
	f, err := g.mediaAt(r.Context(), route, m, rel)
	if err != nil {
		g.unreadable(w, r, err)
		return true
	}
	if f == nil {
		return false
	}
	return g.serveMediaFile(w, r, route, f)
}

// serveMediaFile writes a mounted file: from memory or disk when it is small
// enough to hold, compressed for a client that takes it, and by ranges of the
// stored object otherwise. It reports false, having written nothing, when the
// object cannot be read.
func (g *Gateway) serveMediaFile(w http.ResponseWriter, r *http.Request, route *site.Route, f *MediaFile) bool {
	opts := blobserve.Options{Name: f.Name, ContentType: f.ContentType, ModTime: f.ModTime}
	h := w.Header()
	h.Set(hdrCache, cacheFor(route, fingerprinted(f.Name)))
	if body, enc, ok := g.mediaBytes(w, r, route, f); ok {
		h.Add(hdrVary, headerAcceptEnc)
		if enc != "" {
			h.Set(headerContentEnc, contentEncoding(enc))
		}
		opts.Data = body
		opts.ETag = strings.TrimSuffix(blobserve.ObjectETag(f.Object, f.ModTime), `"`) + suffix(enc) + `"`
		blobserve.Serve(w, r, opts)
		return true
	}
	obj := f.Object
	if store, ok := obj.Store.(rangeReader); ok {
		obj.Store = turns{store, g.reads, route.SiteID}
	}
	if !blobserve.ServeRanged(w, r, opts, obj) {
		h.Del(hdrCache)
		return false
	}
	return true
}

// mediaBytes is a mounted file's content in the form the request takes, false
// for one that is not held whole: too large, of unknown size, or unreadable.
func (g *Gateway) mediaBytes(w http.ResponseWriter, r *http.Request, route *site.Route, f *MediaFile) (body []byte, enc string, ok bool) {
	store, reads := f.Object.Store.(wholeReader)
	if size := f.Object.Size; !reads || size <= 0 || size > maxMemoryItem {
		return nil, "", false
	}
	// A file that is replaced is stored under another key, or at another time.
	key := "media/" + f.Object.Bucket + pathSep + f.Object.Key + pathSep + strconv.FormatInt(f.ModTime.UnixNano(), decimal)
	body, held, err := g.bytesFrom(r.Context(), store, object{site: route.SiteID, bucket: f.Object.Bucket, key: f.Object.Key}, key)
	if err != nil || len(body) == 0 {
		return nil, "", false
	}
	if held {
		fromCache(w)
	}
	if len(body) < contentenc.MinBytes || !contentenc.Compressible(f.ContentType) {
		return body, "", true
	}
	body, enc = g.inForm(r, key, body)
	return body, enc, true
}

// inForm is body in the form the request takes, and which that is.
func (g *Gateway) inForm(r *http.Request, key string, body []byte) (form []byte, enc string) {
	br, gz := contentenc.Accepted(r.Header.Get(headerAcceptEnc))
	switch {
	case br:
		enc = "br"
	case gz:
		enc = "gz"
	default:
		return body, ""
	}
	if form := g.compressed(r.Context(), key, enc, body); form != nil {
		return form, enc
	}
	return body, ""
}

// decimal is the base numbers are written in.
const decimal = 10

// compressWait is how long a request waits for a file to be compressed before
// it is sent as it is.
const compressWait = 250 * time.Millisecond

// compressed is body in the form enc, nil when it is not worth sending so or
// not ready yet. A file is compressed once, whoever waits.
func (g *Gateway) compressed(ctx context.Context, key, enc string, body []byte) []byte {
	key += pathSep + enc
	if form, ok := g.cache.get(key); ok {
		return nonEmpty(form)
	}
	done := g.group.DoChan("compress:"+key, func() (any, error) {
		g.compressing <- struct{}{}
		defer func() { <-g.compressing }()
		compress := contentenc.Gzip
		if enc == "br" {
			compress = contentenc.Brotli
		}
		form, err := compress(body)
		if err != nil || !contentenc.Worthwhile(len(body), len(form)) {
			form = []byte{} // held as not worth it
		}
		g.cache.put(key, form)
		return form, nil
	})
	timer := time.NewTimer(compressWait)
	defer timer.Stop()
	select {
	case res := <-done:
		form, _ := res.Val.([]byte)
		return nonEmpty(form)
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil
}

func nonEmpty(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}
