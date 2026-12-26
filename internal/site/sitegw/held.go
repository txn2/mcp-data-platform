package sitegw

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
)

// How the memory limit is shared, in percent. What a request can ask for
// without end, paths and hostnames that do not exist, has a share of its own,
// so it evicts nothing but itself.
const (
	filesShare     = 70
	manifestsShare = 20
	foundShare     = 5
	missShare      = 5
	wholePercent   = 100

	// outageFor is how long a public address keeps answering from what this
	// replica holds while the database cannot be read.
	outageFor = 5 * time.Minute
	// hostsTimeout bounds the read of the added hostnames, which the portal's
	// own requests may wait on.
	hostsTimeout = time.Second

	// What holding a value costs beside its text, roughly.
	routeCost, mountCost, mediaCost, fileCost = 1024, 256, 320, 320
)

// heldLookups is what the gateway holds of the database.
type heldLookups struct {
	routes *sitecache.Held[*site.Route]
	mounts *sitecache.Held[[]site.Mount]
	media  *sitecache.Held[*MediaFile]
	chunks *sitecache.Held[*site.File]
}

func newHeldLookups(d Deps, memory int64) heldLookups {
	down := &atomic.Bool{}
	found, misses := sitecache.NewLRU(memory*foundShare/wholePercent), sitecache.NewLRU(memory*missShare/wholePercent)
	return heldLookups{
		routes: heldOf[*site.Route](found, misses, d.Routes, down),
		mounts: heldOf[[]site.Mount](found, misses, d.Routes, down),
		media:  heldOf[*MediaFile](found, misses, d.MediaChanges, down),
		chunks: heldOf[*site.File](found, misses, d.Routes, down),
	}
}

func heldOf[T any](found, misses *sitecache.LRU, changes *sitecache.Changes, down *atomic.Bool) *sitecache.Held[T] {
	return &sitecache.Held[T]{Found: found, Misses: misses, Changes: changes, TTL: routeTTL, Outage: outageFor, Down: down}
}

func (h heldLookups) forget() {
	h.routes.Clear()
	h.mounts.Clear()
	h.media.Clear()
	h.chunks.Clear()
}

// route is what host serves. Only a public address outlives the database: who
// may open a private one cannot be checked without it.
func (g *Gateway) route(ctx context.Context, host string) (*site.Route, error) {
	route, err := g.routes.Get(ctx, "route "+host, publicRoute, func(ctx context.Context) (sitecache.Loaded[*site.Route], error) {
		r, err := g.lookup(ctx, host)
		if errors.Is(err, site.ErrNoDomain) {
			return sitecache.Loaded[*site.Route]{Miss: true}, nil
		}
		if err != nil {
			return sitecache.Loaded[*site.Route]{}, err
		}
		return sitecache.Loaded[*site.Route]{Value: r, Size: routeSize(r)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading a route: %w", err)
	}
	if route == nil {
		return nil, site.ErrNoDomain
	}
	return route, nil
}

func publicRoute(r *site.Route) bool { return r != nil && !r.Private && r.Application == "" }

func routeSize(r *site.Route) int64 {
	size := int64(routeCost)
	if r.Release == nil {
		return size
	}
	for _, rd := range r.Release.Redirects {
		size += int64(len(rd.From)+len(rd.To)) + mountCost
	}
	for _, h := range r.Release.Headers {
		for _, hd := range h.Headers {
			size += int64(len(hd.Name)+len(hd.Value)) + mountCost
		}
	}
	return size
}

func fileSize(f site.File) int64 {
	return int64(2*len(f.Path)+len(f.SHA256)+len(f.ContentType)+len(f.StoredIn)) + fileCost
}

// namesApplication reports whether a label under the pages domain is an
// application's. A route held until a change is read from the application as
// it is now, not as the pages cache last saw it.
func (g *Gateway) namesApplication(ctx context.Context, label string) (bool, error) {
	if g.deps.Pages == nil {
		return false, nil
	}
	if g.deps.Routes == nil {
		return g.deps.Pages.application(ctx, label) != nil, nil
	}
	_, err := g.deps.Pages.Apps.GetByName(ctx, label)
	if errors.Is(err, application.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading an application: %w", err)
	}
	return true, nil
}

// heldHosts is the added hostnames as this replica last read them.
type heldHosts struct {
	set   map[string]bool
	at    time.Time
	gen   uint64
	stale bool
	// epoch moves when this replica changes one, so a read begun before does
	// not count as current.
	epoch uint64
	// retry is when a read that failed may be tried again.
	retry time.Time
}

// serves reports whether host is under the pages domain or an added domain.
// It answers from memory: the portal's own traffic costs no query here.
func (g *Gateway) serves(ctx context.Context, host string) bool {
	if site.SameOrUnder(host, g.pagesDomain()) {
		return true
	}
	now := time.Now()
	g.mu.Lock()
	h := g.hosts
	g.mu.Unlock()
	known := h.set[host]
	if now.Before(h.retry) {
		return known
	}
	if h.set != nil && !h.stale {
		if state, _ := g.deps.Routes.StateOf(h.gen, h.at, now, hostsTTL); state == sitecache.Current {
			return known
		}
	}
	read := g.group.DoChan("hosts", func() (any, error) { return g.readHosts(context.WithoutCancel(ctx)), nil })
	if known {
		return true // a hostname taken away answers so from its route
	}
	res := <-read
	set, _ := res.Val.(map[string]bool)
	return set[host]
}

func (g *Gateway) readHosts(ctx context.Context) map[string]bool {
	ctx, cancel := context.WithTimeout(ctx, hostsTimeout)
	defer cancel()
	g.mu.Lock()
	epoch := g.hosts.epoch
	g.mu.Unlock()
	gen, at := g.deps.Routes.Generation(), time.Now()
	list, err := g.deps.Store.Hosts(ctx)
	if err != nil {
		slog.WarnContext(ctx, "sites: reading the added hostnames failed", logKeyError, logsan.SanitizeForLog(err.Error()))
		g.mu.Lock()
		defer g.mu.Unlock()
		g.hosts.retry = time.Now().Add(hostsTTL)
		return g.hosts.set
	}
	set := make(map[string]bool, len(list))
	for _, h := range list {
		set[h] = true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hosts = heldHosts{set: set, at: at, gen: gen, epoch: g.hosts.epoch, stale: g.hosts.epoch != epoch}
	return set
}
