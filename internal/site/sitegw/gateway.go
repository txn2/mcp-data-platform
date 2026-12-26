// Package sitegw is the serving layer for everything the platform answers on a
// hostname other than its own (#2517, #2518): the static sites' environments
// and an application's browser pages. It sits outside the platform's mux and
// routes by Host alone, so a request to a site or page origin never reaches a
// portal, admin, MCP or API route, and a request to any other hostname passes
// through untouched.
//
// Which release a hostname serves is held until something it was read from
// changes (#2965, held.go): at once on the replica that moved it, and within a
// second on the others. File bytes are cached by their digest, which never
// goes stale.
package sitegw

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/reqlog"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitefingerprint"
	"github.com/txn2/mcp-data-platform/internal/site/sitelimit"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/pkg/observability"

	"golang.org/x/sync/singleflight"

	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	routeTTL   = 500 * time.Millisecond
	hostsTTL   = time.Second
	notFound   = "404.html"
	indexFile  = "index.html"
	hdrVary    = "Vary"
	hdrCache   = "Cache-Control"
	hdrType    = "Content-Type"
	hdrNosniff = "X-Content-Type-Options"
	nosniff    = "nosniff"
	plainText  = "text/plain; charset=utf-8"

	cacheImmutable   = "public, max-age=31536000, immutable"
	cacheRevalidate  = "public, max-age=0, must-revalidate"
	headerAcceptEnc  = "Accept-Encoding"
	headerContentEnc = "Content-Encoding"
	logKeyError      = "error"
	pathSep          = "/"
	// textUnread is what a program is told of a fault.
	textUnread = "this site could not be read"
)

// Store reads what a hostname serves.
type Store interface {
	RouteHost(ctx context.Context, hostname string) (*site.Route, error)
	RouteOwn(ctx context.Context, siteName string) (*site.Route, error)
	RouteEnv(ctx context.Context, siteName, env string) (*site.Route, error)
	Files(ctx context.Context, releaseID string) ([]site.File, error)
	// RenderFiles is what a render from content serves (#2955).
	RenderFiles(ctx context.Context, renderID string) ([]site.File, error)
	Hosts(ctx context.Context) ([]string, error)
}

// Objects reads a release's stored files.
type Objects interface {
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) ([]byte, int64, error)
}

// Deps is what the gateway serves from.
type Deps struct {
	Store   Store
	Objects Objects
	Bucket  string
	Config  siteconfig.Config
	// Live, when set, is the configuration in force and Config only its seed.
	Live *siteconfig.Live
	// PortalHost is the portal's own hostname, passed through without a look.
	PortalHost string
	// Pages serves an application's page origin; nil serves none.
	Pages *Pages
	// Access guards a site's own address; with none, no such address answers.
	Access *Access
	// Identity is an application environment's own sign-in (#2878); nil
	// answers none, and an environment opened to an application's people
	// answers 404.
	Identity AppIdentity
	// Cards are the pages shown in place of a site (#3535); nil draws them
	// without a name.
	Cards *sitecards.Pages
	// Metrics records what the gateway answers (#2597); nil records nothing.
	Metrics *observability.Metrics
	// Media serves a site's mounted resource folders (#2591); nil serves none.
	Media Media
	// Traffic is this replica's tally of each site's requests (#2647); nil
	// records nothing.
	Traffic *sitetraffic.Tally
	// Now is the clock an offline answer's Retry-After is read from; nil is
	// time.Now.
	Now func() time.Time
	// Secure is true where the origins answer over https: what decides
	// whether an answer carries Strict-Transport-Security (#2557).
	Secure bool
	// NoDiskCache keeps no file on disk (#2721): a file past what memory holds
	// is served by ranged reads of the object rather than read whole to be
	// written there. The tile page's gateway reads a file once per draw, and
	// reading a large one whole cost its size for each file a page asked for.
	NoDiskCache bool
	// Routes and MediaChanges are what this replica hears of changes to what
	// a hostname serves and to the files mounts serve (#2965); with none, what
	// is held is read again every routeTTL.
	Routes, MediaChanges *sitecache.Changes
}

// Gateway routes by Host.
type Gateway struct {
	deps  Deps
	cache *sitecache.Files
	group singleflight.Group

	heldLookups
	manifests *sitecache.LRU
	// forms are the compressed forms of mounted files.
	forms   *sitecache.Forms
	limiter *sitelimit.Limiter
	reads   *sitelimit.Reads

	mu    sync.Mutex
	hosts heldHosts
}

// manifest is one release's files by path.
type manifest struct {
	files map[string]site.File
}

// New builds the gateway.
func New(d Deps) *Gateway {
	limits := d.Config.Limits()
	dir := limits.Cache.Dir
	if d.NoDiskCache {
		dir = ""
	}
	memory := limits.Cache.MemoryBytes
	g := &Gateway{
		deps: d, cache: sitecache.NewFiles(memory*filesShare/wholePercent, dir, limits.Cache.DiskBytes),
		manifests: sitecache.NewLRU(memory * manifestsShare / wholePercent), heldLookups: newHeldLookups(d, memory),
		limiter: sitelimit.New(limits.MaxConcurrent, limits.MaxConcurrentPerSite),
		reads:   sitelimit.NewReads(maxReads, maxReadsPerSite),
	}
	g.forms = sitecache.NewForms(g.cache)
	if d.Pages != nil {
		d.Pages.gateway = g
	}
	if d.Access != nil {
		d.Access.resolve, d.Access.cards = g.route, d.Cards
	}
	return g
}

// pagesDomain is the pages domain in force.
func (g *Gateway) pagesDomain() string {
	if g.deps.Live != nil {
		return g.deps.Live.Get().PagesDomain
	}
	return g.deps.Config.PagesDomain
}

// Invalidate forgets every route this replica holds, so a move it made shows
// on its very next request.
func (g *Gateway) Invalidate(string) {
	g.forget()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hosts.epoch++
	g.hosts.stale = true
}

// Wrap sends a request for a served hostname to the gateway, and any other
// through to next.
func (g *Gateway) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := site.NormalizeHost(r.Host)
		if host == g.deps.PortalHost || !g.serves(r.Context(), host) {
			next.ServeHTTP(w, r)
			return
		}
		g.serve(w, r, host)
	})
}

// serve answers a request for a served hostname. The request never reaches
// the mux, so it is recorded under the gateway's own route (#2597), and one
// that resolves to a site or a page origin is counted under its name.
func (g *Gateway) serve(w http.ResponseWriter, r *http.Request, host string) {
	httpobs.SetRoute(r, httpobs.RouteSite)
	g.strictTransport(w, r)
	if host == g.pagesDomain() {
		g.nothingFor(w, r)
		return
	}
	route, err := g.route(r.Context(), host)
	switch {
	case errors.Is(err, site.ErrNoDomain) || errors.Is(err, site.ErrNotFound):
		g.notPublished(w, host)
		return
	case err != nil:
		g.unread(w, r, "sites: reading a route failed", textUnread, err)
		return
	}
	sw := g.observe(w, r, route)
	defer sw.done()
	if !sw.take(r) {
		return
	}
	w = sw
	if route.Application != "" {
		if g.deps.Pages == nil {
			g.nothingFor(w, r)
			return
		}
		g.deps.Pages.serve(w, r, route.Application)
		return
	}
	if g.serveAppSignIn(w, r, route, host) || g.completeCaptureSignIn(w, r, route) {
		return
	}
	viewer, person, ok := g.admit(w, r, route, host)
	if !ok {
		return
	}
	if route.PrimaryHost != "" {
		redirectToPrimary(w, r, route.PrimaryHost, g.deps.Secure || r.TLS != nil)
		return
	}
	if g.serveStatus(w, r, route) {
		return
	}
	if person != nil && r.URL.Path == pathViewer {
		writeAppViewer(w, person)
		return
	}
	if g.serveSiteRoutes(w, r, route, viewer) {
		return
	}
	g.serveSite(w, r, route, viewer)
}

// admit decides who may open route's private addresses: the platform's
// viewer, or the person its application environment's provider signed in;
// false has answered. On an environment opened to its application, a request
// to /endpoints/ goes to the endpoint, whose own access mode admits it (a
// session, a bearer token, or anyone for a public endpoint), as on a public
// domain (#2878).
func (g *Gateway) admit(w http.ResponseWriter, r *http.Request, route *site.Route, host string) (*epform.Viewer, *appidentity.Person, bool) {
	switch {
	case route.Private && route.ApplicationAccess && strings.HasPrefix(r.URL.Path, prefixEP):
		return nil, nil, true
	case route.Private && route.ApplicationAccess:
		p, ok := g.appAllow(w, r, route, host)
		return nil, p, ok
	case route.Private:
		if g.deps.Access == nil {
			g.nothingFor(w, r)
			return nil, nil, false
		}
		v, ok := g.deps.Access.allow(w, r, route)
		return &v, nil, ok
	case r.URL.Path == pathViewer:
		return nil, g.appPerson(r, route, host), true
	}
	return nil, nil, true
}

// primaryRedirectMaxAge is how long a browser may hold a redirect domain's
// answer (#2687): long enough to be a permanent alias, short enough that a
// change of primary reaches visitors within the hour.
const primaryRedirectMaxAge = "public, max-age=3600"

// redirectToPrimary answers a redirect domain: a permanent redirect to the
// environment's primary, path and query kept, 301 for GET and HEAD and 308
// for any other method so a client resends its body. The host is the stored
// primary's alone; nothing in the request chooses it. The scheme is https
// where the origins answer over it, as every deployment's do, and http on a
// development stack that answers in the clear.
func redirectToPrimary(w http.ResponseWriter, r *http.Request, primary string, secure bool) {
	scheme := schemeHTTP
	if secure {
		scheme = schemeHTTPS
	}
	target := url.URL{Scheme: scheme, Host: primary, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
	code := http.StatusMovedPermanently
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		code = http.StatusPermanentRedirect
	}
	w.Header().Set("Cache-Control", primaryRedirectMaxAge)
	w.Header().Set("Location", target.String())
	w.WriteHeader(code)
}

// hdrHSTS is the header that keeps a browser on https.
const hdrHSTS = "Strict-Transport-Security"

// strictTransport sends Strict-Transport-Security on an https answer when the
// deployment turns it on (#2557). The platform does not verify who owns an
// added domain, so every hostname the gateway answers is held to it alike.
func (g *Gateway) strictTransport(w http.ResponseWriter, r *http.Request) {
	cfg := g.deps.Config
	if g.deps.Live != nil {
		cfg = g.deps.Live.Get()
	}
	if v := cfg.TLS.HSTS.Header(); v != "" && (g.deps.Secure || r.TLS != nil) {
		w.Header().Set(hdrHSTS, v)
	}
}

// releaseHeaders sets what the release's _headers file declares for the
// path, and the framing default when it declares no framing rule (#2557). A
// release that has none, or an environment that serves none yet, is held to
// the default alone. A header the release sets replaces the one already set,
// which is how its Referrer-Policy replaces the default (#3079).
func releaseHeaders(w http.ResponseWriter, r *http.Request, route *site.Route) {
	var rules []site.HeaderRule
	if route.Release != nil {
		rules = route.Release.Headers
	}
	h := w.Header()
	set := map[string]bool{}
	for _, hd := range site.HeadersFor(rules, path.Clean(pathSep+r.URL.Path)) {
		if !set[hd.Name] {
			h.Del(hd.Name)
			set[hd.Name] = true
		}
		h.Add(hd.Name, hd.Value)
	}
}

// serveSiteRoutes answers the routes an environment keeps for itself beside
// its files: who is signed in, and, for an environment that is a part of an
// application, that application's endpoints run as the viewer. It reports
// whether it answered. An answer on a public domain has no viewer.
func (g *Gateway) serveSiteRoutes(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer) bool {
	switch {
	case r.URL.Path == pathViewer:
		writeSiteViewer(w, viewer)
		return true
	case route.PartOf != "" && g.deps.Pages != nil && strings.HasPrefix(r.URL.Path, prefixEP):
		g.deps.Pages.siteEndpoint(w, r, route, viewer, g.deps.Access)
		return true
	case route.PartOf != "" && g.deps.Pages != nil && r.URL.Path == pathChallenge:
		g.deps.Pages.siteChallenge(w, r, route)
		return true
	case route.PartOf != "" && r.URL.Path == pathSolver:
		ephttp.ServeSolver(w, r)
		return true
	}
	return false
}

// lookup reads a hostname's route. A label under the pages domain is an
// application's page origin or a site's own address; a site and an application
// cannot be created with one name, and a pair from before that rule goes to the
// application so that nobody takes over a live page origin by creating a site.
// Anything else is an added domain.
//
// A label holding "--" is <site>--<env>, an environment's own address; no
// site or environment name holds "--", and an application created after #2604
// cannot either, so an application keeps the label only when it held it first.
func (g *Gateway) lookup(ctx context.Context, host string) (*site.Route, error) {
	domain := g.pagesDomain()
	label, under := strings.CutSuffix(host, "."+domain)
	if !under || domain == "" {
		return g.deps.Store.RouteHost(ctx, host)
	}
	if strings.Contains(label, ".") {
		return nil, site.ErrNoDomain
	}
	isApp, err := g.namesApplication(ctx, label)
	if err != nil {
		return nil, err
	}
	if isApp {
		return &site.Route{Application: label}, nil
	}
	if siteName, env, ok := site.ParseEnvLabel(label); ok {
		return g.deps.Store.RouteEnv(ctx, siteName, env)
	}
	return g.deps.Store.RouteOwn(ctx, label)
}

// manifestOf is the files by path of a release, or of the render of it the
// environment serves, held while there is room: neither ever changes.
func (g *Gateway) manifestOf(ctx context.Context, rel *site.Release) (*manifest, error) {
	id, read := rel.ID, g.deps.Store.Files
	if rel.RenderID != "" {
		id, read = rel.RenderID, g.deps.Store.RenderFiles
	}
	if v, ok := g.manifests.Get(id); ok {
		m, _ := v.(*manifest)
		return m, nil
	}
	// One caller's fetch serves every caller waiting, so a client that hangs
	// up must not fail the others.
	shared := context.WithoutCancel(ctx)
	v, err, _ := g.group.Do("manifest:"+id, func() (any, error) {
		files, err := read(shared, id)
		if err != nil {
			return nil, err
		}
		built := &manifest{files: make(map[string]site.File, len(files))}
		var size int64
		for _, f := range files {
			built.files[f.Path] = f
			size += fileSize(f)
		}
		g.manifests.Put(id, built, size)
		return built, nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading release %s: %w", rel.ID, err)
	}
	built, _ := v.(*manifest)
	return built, nil
}

// serveSite answers a request for an environment's release: the file at the
// path, a directory's index, a redirect rule, or the release's 404 page.
func (g *Gateway) serveSite(w http.ResponseWriter, r *http.Request, route *site.Route, viewer *epform.Viewer) {
	w.Header().Set(hdrNosniff, nosniff)
	w.Header().Set(site.HeaderReferrerPolicy, site.ReferrerPolicyDefault)
	releaseHeaders(w, r, route)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		g.deps.Cards.Refuse(w, r, http.StatusMethodNotAllowed, g.deps.Cards.TakesNothing(site.NormalizeHost(r.Host)), func() {
			http.Error(w, "a site answers GET and HEAD", http.StatusMethodNotAllowed)
		})
		return
	}
	if route.Release == nil {
		g.deps.Cards.Refuse(w, r, http.StatusNotFound, g.deps.Cards.NoRelease(r), func() {
			http.Error(w, "this environment has no release yet", http.StatusNotFound)
		})
		return
	}
	m, err := g.manifestOf(r.Context(), route.Release)
	if err != nil {
		g.unread(w, r, "sites: reading a manifest failed", textUnread, err)
		return
	}
	g.answer(w, r, route, m, viewer)
}

func (g *Gateway) answer(w http.ResponseWriter, r *http.Request, route *site.Route, m *manifest, viewer *epform.Viewer) {
	p := path.Clean(pathSep + r.URL.Path)
	dir := strings.HasSuffix(r.URL.Path, pathSep)
	failed := func(err error) { reqlog.Failed(r, "sites: reading a site's media failed", err) }
	d, err := g.decide(r.Context(), route, m, pathAsk{
		path: p, dir: dir, hidden: g.hiddenMap(r, route, p, viewer), encoded: strings.Contains(strings.ToLower(r.URL.RawPath), "%2f"),
	}, failed)
	if err != nil {
		g.unreadable(w, r, err)
		return
	}
	if d.kind == decideMedia {
		if g.serveMediaFile(w, r, route, d.media) {
			return
		}
		d = afterMedia(route, m, p, dir) // unread, nothing written: on to redirects and not found
	}
	g.serveDecision(w, r, route, d)
}

// serveDecision writes what decide decided for r.
func (g *Gateway) serveDecision(w http.ResponseWriter, r *http.Request, route *site.Route, d decision) {
	switch d.kind {
	case decideFile:
		g.serveFile(w, r, route, d.file, d.status)
	case decideRedirect:
		target := d.target
		if r.URL.RawQuery != "" && !strings.Contains(target, "?") {
			target += "?" + r.URL.RawQuery
		}
		// nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		http.Redirect(w, r, target, d.status) // #nosec G710 -- the target is a validated rule of this release's redirect map, or a path.Clean'd absolute path of a directory the manifest holds
	default:
		g.deps.Cards.Refuse(w, r, http.StatusNotFound, g.deps.Cards.NoPage(site.NormalizeHost(r.Host)), func() {
			w.Header().Set(hdrType, plainText)
			http.Error(w, "not found", http.StatusNotFound)
		})
	}
}

// encoding is the stored form to send for the request's Accept-Encoding: "br",
// "gz", or "" for the file itself.
func encoding(accept string, f site.File) string {
	br, gz := contentenc.Accepted(accept)
	switch {
	case br && f.BrotliSize > 0:
		return "br"
	case gz && f.GzipSize > 0:
		return "gz"
	}
	return ""
}

// contentEncoding is the header value of a stored form.
func contentEncoding(enc string) string {
	if enc == "gz" {
		return "gzip"
	}
	return enc
}

func sizeOf(f site.File, enc string) int64 {
	switch enc {
	case "br":
		return f.BrotliSize
	case "gz":
		return f.GzipSize
	}
	return f.Size
}

// serveFile writes one file: a strong validator per stored form, immutable
// caching for a fingerprinted name, and ranges and conditional requests from
// http.ServeContent. A 404 page is sent whole with its status.
func (g *Gateway) serveFile(w http.ResponseWriter, r *http.Request, route *site.Route, f site.File, status int) {
	enc := encoding(r.Header.Get(headerAcceptEnc), f)
	h := w.Header()
	h.Add(hdrVary, headerAcceptEnc)
	h.Set(hdrType, f.ContentType)
	if enc != "" {
		h.Set(headerContentEnc, contentEncoding(enc))
	}
	key := sitesvc.ObjectKey(route.SiteID, f, enc)
	cacheKey := f.SHA256 + pathSep + enc
	if status != http.StatusOK {
		if !route.Private {
			h.Set(hdrCache, "no-cache")
		}
		body, held, err := g.bytes(r.Context(), route.SiteID, cacheKey, key)
		if err != nil {
			g.unreadable(w, r, err)
			return
		}
		if held {
			fromCache(w)
		}
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body) // #nosec G705 -- a file the site published, on the site's own origin; the request only chooses which
		}
		return
	}
	h.Set("ETag", `"`+f.SHA256+suffix(enc)+`"`)
	chunk := strings.HasPrefix(pathSep+f.Path, chunkPrefix) && !strings.HasSuffix(f.Path, ".map")
	// What a render of content wrote may be gone at the next one, whatever it
	// is called (#3253).
	immutable := !f.Rendered() && (chunk || sitefingerprint.Has(path.Base(f.Path)))
	h.Set(hdrCache, cacheFor(route, immutable, route.ContentUntil, g.now()))
	content, err := g.open(r.Context(), route.SiteID, cacheKey, key, sizeOf(f, enc))
	if err != nil {
		g.unreadable(w, r, err)
		return
	}
	defer content.close()
	if content.held {
		fromCache(w)
	}
	http.ServeContent(w, r, "", time.Time{}, content)
}

// cacheFor is how long a file may be held: for good when its name changes with
// its content, and otherwise checked each time, or by a shared cache every few
// seconds where the environment allows one (#2965). No shared cache holds a
// private address's, nor any past until, when what is served changes by the
// clock (#3253); zero is never.
func cacheFor(route *site.Route, immutable bool, until, now time.Time) string {
	shared := route.SharedCacheSeconds
	if !until.IsZero() {
		shared = min(shared, int(until.Sub(now)/time.Second))
	}
	switch {
	case route.Private:
		return cachePrivate
	case immutable:
		return cacheImmutable
	case shared > 0:
		return "public, max-age=0, s-maxage=" + strconv.Itoa(shared) + ", must-revalidate"
	}
	return cacheRevalidate
}

func suffix(enc string) string {
	if enc == "" {
		return ""
	}
	return "-" + enc
}

func (g *Gateway) unreadable(w http.ResponseWriter, r *http.Request, err error) {
	w.Header().Del(headerContentEnc)
	g.unread(w, r, "sites: reading a file failed", "this file could not be read", err)
}

// Where a file body came from, the outcome site_cache_reads_total counts.
const (
	cacheReadMemory = "memory"
	cacheReadDisk   = "disk"
	cacheReadObject = "object_store"
	cacheReadRange  = "range"
)

func (g *Gateway) cacheRead(ctx context.Context, outcome string) {
	g.deps.Metrics.RecordSiteCacheRead(ctx, outcome)
}

// bytes is an object of the sites bucket's content, and whether this replica
// held it.
func (g *Gateway) bytes(ctx context.Context, siteID, cacheKey, objectKey string) (body []byte, held bool, err error) {
	return g.bytesFrom(ctx, g.deps.Objects, object{site: siteID, bucket: g.deps.Bucket, key: objectKey}, cacheKey)
}

// wholeReader reads an object whole.
type wholeReader interface {
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
}

// object is where an object is stored, and the site whose turn it is read in.
type object struct{ site, bucket, key string }

// How many stored files a replica reads at once, in all and for any one site.
const maxReads, maxReadsPerSite = 32, 8

// opened is a file being read.
type opened struct {
	io.ReadSeeker
	close func()
	// held is true for a file this replica's memory or disk held.
	held bool
}

// open is a seekable view of an object: its bytes when it is small enough to
// hold, a disk copy when it is not, and ranges of the object itself past what
// is cached at all.
func (g *Gateway) open(ctx context.Context, siteID, cacheKey, objectKey string, size int64) (*opened, error) {
	noop := func() {}
	// Past what memory holds, with no disk to hold it, ranges of the object
	// are what serve it: fetching it whole per request would cost a full read
	// for every Range.
	if size <= sitecache.MaxDiskItem && (size <= sitecache.MaxMemoryItem || g.cache.Dir() != "") {
		if size > sitecache.MaxMemoryItem {
			if f := g.cache.OpenDisk(cacheKey); f != nil {
				g.cacheRead(ctx, cacheReadDisk)
				return &opened{ReadSeeker: f, close: func() { _ = f.Close() }, held: true}, nil
			}
		}
		body, held, err := g.bytes(ctx, siteID, cacheKey, objectKey)
		if err != nil {
			return nil, err
		}
		return &opened{ReadSeeker: bytes.NewReader(body), close: noop, held: held}, nil
	}
	g.cacheRead(ctx, cacheReadRange)
	return &opened{ReadSeeker: sitelimit.NewRanges(ctx, sitelimit.Turns{RangeReader: g.deps.Objects, Reads: g.reads, Site: siteID}, g.deps.Bucket, objectKey, size), close: noop}, nil
}

// serveBytes answers from body, with ranges and conditional requests.
func serveBytes(w http.ResponseWriter, r *http.Request, body []byte) {
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// bytesFrom is an object's content: from memory, disk, or object storage, one
// fetch per object at a time. held is false for one read from storage.
func (g *Gateway) bytesFrom(ctx context.Context, from wholeReader, obj object, cacheKey string) (body []byte, held bool, err error) {
	if body, ok := g.cache.Get(cacheKey); ok {
		g.cacheRead(ctx, cacheReadMemory)
		return body, true, nil
	}
	shared := context.WithoutCancel(ctx)
	v, err, _ := g.group.Do("object:"+cacheKey, func() (any, error) {
		if f := g.cache.OpenDisk(cacheKey); f != nil {
			defer func() { _ = f.Close() }()
			var buf bytes.Buffer
			if _, err := buf.ReadFrom(f); err == nil {
				g.cache.Put(cacheKey, buf.Bytes())
				g.cacheRead(ctx, cacheReadDisk)
				return fetched{buf.Bytes(), true}, nil
			}
		}
		done, err := g.reads.Wait(shared, obj.site)
		if err != nil {
			return nil, err
		}
		defer done()
		body, _, err := from.GetObject(shared, obj.bucket, obj.key)
		if err != nil {
			return nil, err
		}
		g.cache.Put(cacheKey, body)
		g.cache.WriteDisk(cacheKey, body)
		g.cacheRead(ctx, cacheReadObject)
		return fetched{body, false}, nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("reading object: %w", err)
	}
	got, _ := v.(fetched)
	return got.body, got.held, nil
}

// fetched is an object's content, and whether this replica's disk held it.
type fetched struct {
	body []byte
	held bool
}
