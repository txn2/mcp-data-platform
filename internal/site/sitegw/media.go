package sitegw

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/originalpath"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
	"github.com/txn2/mcp-data-platform/internal/site/sitefingerprint"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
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
	// Original is the name the file was given, its second path (#3568).
	Original string
	// From and Until are when the file is served (#3253), on this replica's
	// clock and counted from the database's; zero for always.
	From, Until time.Time
}

// shown reports whether the file is served now.
func (f *MediaFile) shown(now time.Time) bool {
	return !now.Before(f.From) && (f.Until.IsZero() || now.Before(f.Until))
}

// timed reports a file that is not always served, which no cache may hold for
// good.
func (f *MediaFile) timed() bool { return !f.From.IsZero() || !f.Until.IsZero() }

// mountsOf is the folders an environment serves.
func (g *Gateway) mountsOf(ctx context.Context, route *site.Route) ([]site.Mount, error) {
	outlives := func([]site.Mount) bool { return !route.Private }
	return g.mounts.Get(ctx, "mounts "+route.SiteID+" "+route.Environment, outlives, func(ctx context.Context) (sitecache.Loaded[[]site.Mount], error) {
		mounts, err := g.deps.Media.Mounts(ctx, route.SiteID, route.Environment)
		size := int64(mountCost * (len(mounts) + 1))
		return sitecache.Loaded[[]site.Mount]{Value: mounts, Size: size}, err
	})
}

// mediaAt is the file at rel under a mount, nil when there is none or it is
// not shown now. Its times are read on each request, so a file held while the
// database is down is hidden on time too.
func (g *Gateway) mediaAt(ctx context.Context, route *site.Route, m site.Mount, rel string) (*MediaFile, error) {
	outlives := func(*MediaFile) bool { return !route.Private }
	key := "media " + strconv.Quote(m.Scope) + strconv.Quote(m.ScopeID) + strconv.Quote(m.Folder) + rel
	f, err := g.media.Get(ctx, key, outlives, func(ctx context.Context) (sitecache.Loaded[*MediaFile], error) {
		f, err := g.deps.Media.Find(ctx, m, rel)
		return sitecache.Loaded[*MediaFile]{Value: f, Size: mediaCost, Miss: f == nil}, err
	})
	if err != nil {
		return nil, fmt.Errorf("finding a mounted file: %w", err)
	}
	if f != nil && !f.shown(g.now()) {
		f = nil
	}
	return f, nil
}

// serveMediaFile writes a mounted file: from memory or disk when it is small
// enough to hold, compressed for a client that takes it, and by ranges of the
// stored object otherwise. It reports false, having written nothing, when the
// object cannot be read.
func (g *Gateway) serveMediaFile(w http.ResponseWriter, r *http.Request, route *site.Route, f *MediaFile) bool {
	opts := blobserve.Options{Name: f.Name, ContentType: f.ContentType, ModTime: f.ModTime}
	h := w.Header()
	h.Set(hdrCache, cacheFor(route, !f.timed() && sitefingerprint.Has(f.Name), f.Until, g.now()))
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

// decisionKind is what a path of a release answers.
type decisionKind int

const (
	decideFile          decisionKind = iota // file with status: 200, or 404 for the not-found page
	decideMedia                             // a file a mount holds
	decideRedirect                          // target with status
	decidePlainNotFound                     // a not found with no page of the release's own
)

// decision is what a request for one path of a release gets: the routing
// serveSite applies and a path check reports (#3150), never a copy of it.
type decision struct {
	kind    decisionKind
	file    site.File
	media   *MediaFile
	status  int
	target  string
	rewrite bool // a 200 rule of _redirects answered in place
}

// pathAsk is a path asked of a release: dir a trailing slash, hidden a map kept from the asker.
type pathAsk struct {
	path        string
	dir, hidden bool
	// encoded is a path written with an encoded slash, which no original path is.
	encoded bool
}

// decide is what ask's path answers on route's release m: its file (or an
// earlier release's chunk), a mounted file, then afterMedia; an unreadable
// mount is told to failed.
func (g *Gateway) decide(ctx context.Context, route *site.Route, m *manifest, ask pathAsk, failed func(error)) (decision, error) {
	if ask.hidden {
		return notFoundOf(m), nil
	}
	if f, ok := site.ResolvePath(m.files, ask.path, ask.dir); ok {
		return decision{kind: decideFile, file: f, status: http.StatusOK}, nil
	}
	if f, ok := g.earlierChunk(ctx, route, ask.path); ok {
		return decision{kind: decideFile, file: f, status: http.StatusOK}, nil
	}
	f, err := g.mediaFor(ctx, route, ask, failed)
	if err != nil {
		return decision{}, err
	}
	if f != nil {
		return decision{kind: decideMedia, media: f, status: http.StatusOK}, nil
	}
	return afterMedia(route, m, ask.path, ask.dir), nil
}

// afterMedia is what p answers once neither the release nor a mount holds it:
// a redirect rule, a directory's slash, or the not-found answer.
func afterMedia(route *site.Route, m *manifest, p string, dir bool) decision {
	if target, status, ok := site.MatchRedirect(route.Release.Redirects, p); ok {
		if status != http.StatusOK {
			return decision{kind: decideRedirect, target: target, status: status}
		}
		// A rewrite answers in place with the file the rule names, or with
		// the not-found answer when the release has none. The target's query
		// string is not a file's.
		name, _, _ := strings.Cut(target, "?")
		if f, found := site.ResolvePath(m.files, path.Clean(name), strings.HasSuffix(name, pathSep)); found {
			return decision{kind: decideFile, file: f, status: http.StatusOK, rewrite: true}
		}
		return notFoundOf(m)
	}
	if p != pathSep && !dir {
		if _, ok := m.files[strings.TrimPrefix(p, pathSep)+pathSep+indexFile]; ok {
			return decision{kind: decideRedirect, target: p + pathSep, status: http.StatusMovedPermanently}
		}
	}
	return notFoundOf(m)
}

// notFoundOf is the release's 404 page, or a plain not found.
func notFoundOf(m *manifest) decision {
	if f, ok := m.files[notFound]; ok {
		return decision{kind: decideFile, file: f, status: http.StatusNotFound}
	}
	return decision{kind: decidePlainNotFound, status: http.StatusNotFound}
}

// mediaFor is the mounted file at ask's path, or the one filed from it (#3568);
// nil for a path no mount serves, a content record, or no file there.
func (g *Gateway) mediaFor(ctx context.Context, route *site.Route, ask pathAsk, failed func(error)) (*MediaFile, error) {
	if g.deps.Media == nil {
		return nil, nil //nolint:nilnil // no mount serves it
	}
	mounts, err := g.mountsOf(ctx, route)
	if err != nil {
		failed(err)
		return nil, nil //nolint:nilnil // passed over, as a request passes it over
	}
	m, rel, ok := site.MountFor(mounts, ask.path)
	if !ok {
		return nil, nil //nolint:nilnil // no mount serves it
	}
	return originalpath.Find(originalpath.Ask{Rel: rel, Content: m.Content, Encoded: ask.encoded},
		func(at string) (*MediaFile, error) { return g.mediaAt(ctx, route, m, at) }, func(f *MediaFile) string { return f.Original })
}

// Router is the routing route's release serves, for a check of its paths
// (#3150): the manifest read once, each path decided as a request is.
func (g *Gateway) Router(ctx context.Context, route *site.Route) (sitepaths.Resolve, error) {
	if route == nil || route.Release == nil {
		return nil, sitepaths.ErrNoRelease
	}
	m, err := g.manifestOf(ctx, route.Release)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, p string, dir, hidden bool) (sitepaths.Served, error) {
		if siteRoute(route, p) {
			return sitepaths.Served{Endpoint: true}, nil
		}
		d, err := g.decide(ctx, route, m, pathAsk{path: p, dir: dir, hidden: hidden}, func(error) {})
		if err != nil {
			return sitepaths.Served{}, err
		}
		return servedOf(d), nil
	}, nil
}

// siteRoute reports a path serveSiteRoutes answers before the release.
func siteRoute(route *site.Route, p string) bool {
	return p == pathViewer || route.PartOf != "" && (strings.HasPrefix(p, prefixEP) || p == pathChallenge || p == pathSolver)
}

// servedOf is a decision as a check reports it.
func servedOf(d decision) sitepaths.Served {
	s := sitepaths.Served{Status: d.status}
	switch d.kind {
	case decideFile:
		s.ContentType, s.From = d.file.ContentType, "release"
		if d.rewrite {
			s.From = "rewrite"
		}
	case decideMedia:
		s.ContentType, s.From = d.media.ContentType, "media"
	case decideRedirect, decidePlainNotFound:
		s.Redirect, s.Target = d.kind == decideRedirect, d.target
	}
	return s
}
