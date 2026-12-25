// Package sitehttp assembles the serving layer for sites and browser pages
// (#2517, #2518) over the platform's mux: the Host-routing gateway the
// listener is wrapped in, the portal routes that hand a signed-in person to a
// page origin or a site's own address, and the REST routes of the portal's
// Sites section and its administration (#2559).
package sitehttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/adminhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/sitepeople"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitepages"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/site/sitecache"
	"github.com/txn2/mcp-data-platform/internal/site/sitecards"
	"github.com/txn2/mcp-data-platform/internal/site/sitegw"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/sitewatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

const (
	sweepEvery = time.Hour
	// refreshEvery is how soon a replica reads a setting another one saved.
	refreshEvery = 5 * time.Second
)

// Layer is the assembled serving layer; a nil one passes everything through.
type Layer struct {
	gateway *sitegw.Gateway
	access  *sitegw.Access
	runtime *sitewire.Runtime
	// watcher tells the gateway what changed (#2965); nil where nothing does.
	watcher *sitewatch.Watcher
	// instance is this process's X-Platform-Instance, the name its traffic
	// is recorded under (#2647).
	instance string
	stop     chan struct{}
	done     chan struct{}
}

// Build assembles the layer, nil where the deployment has no sites.
func Build(mux *http.ServeMux, p *platform.Platform, adminAuth func() func(http.Handler) http.Handler, author func(*http.Request) string) (*Layer, error) {
	if !Serving(p) {
		return nil, nil //nolint:nilnil // a deployment with no sites
	}
	rt := p.Endpoints().Sites
	deps, err := gatewayDeps(p, rt)
	if err != nil {
		return nil, err
	}
	if deps.Pages != nil {
		mux.HandleFunc("GET /pages/handoff", deps.Pages.Handoff)
	}
	mux.HandleFunc("GET /sites/handoff", deps.Access.Handoff)
	mux.HandleFunc("GET /sites/signout", deps.Access.SignOut)
	gateway := sitegw.New(deps)
	rt.Service.Invalidate = rt.Certificates.Checking(gateway.Invalidate)
	// A path check decides each path by the gateway's own routing (#3150).
	rt.Paths.Router = gateway.Router
	rt.Service.External, rt.Service.PersonaExists = sitepeople.Checks(p.PersonaRegistry(), p.UserStore)
	rt.Service.SignedIn = sitepeople.SignedIn(p.UserStore)
	layer := &Layer{gateway: gateway, access: deps.Access, runtime: rt, watcher: sitewatch.New(p.Config().Database.DSN, deps.Routes, deps.MediaChanges)}
	if rt.ContentPages != nil {
		layer.watcher.OnChange = rt.ContentPages.Wake
	}
	if p.Config().Admin.IsEnabled() {
		adminhttp.Register(mux, adminAuth(), adminhttp.Deps{Runtime: rt, Author: author, Fail: fail})
	}
	return layer, nil
}

// DomainAddresses are the IP addresses the domains of sites point to, as
// saved.
func (l *Layer) DomainAddresses() []string {
	if l == nil {
		return nil
	}
	return l.runtime.Live.Get().DomainAddresses
}

// schemeHTTPS is the scheme an origin that answers over TLS is written with.
const schemeHTTPS = "https"

// Serving reports whether the deployment serves sites at all.
func Serving(p *platform.Platform) bool {
	return p != nil && p.Endpoints() != nil && p.Endpoints().Sites != nil && p.Endpoints().Sites.Serving()
}

// gatewayDeps is what the gateway serves from, Pages set where the deployment
// has an endpoint handler: the pages domain can be saved at any time.
func gatewayDeps(p *platform.Platform, rt *sitewire.Runtime) (sitegw.Deps, error) {
	objects, ok := p.PortalS3Client().(sitegw.Objects)
	if !ok {
		return sitegw.Deps{}, errors.New("sites: the portal's object client cannot read by range")
	}
	portal, err := url.Parse(p.Config().Portal.PublicBaseURL)
	if err != nil {
		return sitegw.Deps{}, errors.New("sites: portal.public_base_url is not a URL")
	}
	deps := sitegw.Deps{
		Store: rt.Store, Objects: objects, Bucket: p.Config().Portal.S3Bucket, Config: rt.Config, Live: rt.Live, PortalHost: rt.Service.PortalHost,
		Access: accessOver(p, rt, portal), Metrics: p.Metrics(), Media: rt.Media, Secure: portal.Scheme == schemeHTTPS,
		Traffic: rt.Traffic, Routes: &sitecache.Changes{}, MediaChanges: &sitecache.Changes{},
		Cards: &sitecards.Pages{From: outsidebrand.Elsewhere(p), PortalURL: p.Config().Portal.PublicBaseURL},
	}
	if p.Endpoints().Handler != nil {
		deps.Pages = sitepages.Over(p, rt, portal)
	}
	// An application environment's own sign-in on its site environments'
	// hosts and its page origin (#2878).
	if id := p.Endpoints().Identity; id != nil {
		id.From = deps.Cards.From
		deps.Identity = id
		if deps.Pages != nil {
			deps.Pages.Identity = id
		}
	}
	return deps, nil
}

// accessOver is what guards a site's own address. Its session reads the portal's
// browser cookie alone, so an API key signs nobody in, and it has no persona
// gate: an external person with a grant and no Sites area gets through to the
// check made on every request.
func accessOver(p *platform.Platform, rt *sitewire.Runtime, portal *url.URL) *sitegw.Access {
	reg, admin := p.PersonaRegistry(), p.Config().Admin.Persona
	external := func(name string) bool {
		found, ok := reg.Get(name)
		return ok && found.External
	}
	a := &sitegw.Access{
		Store: rt.Store, FormKey: p.Endpoints().Runner.FormKey, PortalURL: p.Config().Portal.PublicBaseURL,
		PagesDomain: func() string { return rt.Live.Get().PagesDomain },
		IsAdmin:     func(name string) bool { return reg.IsAdminName(name, admin) },
		IsExternal:  external, Secure: portal.Scheme == schemeHTTPS, PublicPort: portal.Port(),
		PersonaFor: func(roles []string) string {
			if found, ok := reg.GetForRoles(roles); ok {
				return found.Name
			}
			return ""
		},
		Session: func(*http.Request) (*sitegw.SiteViewer, error) { return nil, nil }, //nolint:nilnil // no browser sign-in: nobody is signed in
		MayManage: func(ctx context.Context, siteID, email string) bool {
			st, err := rt.Service.Find(ctx, siteID)
			return err == nil && rt.Service.MayEdit(ctx, sitesvc.Actor{Email: email}, st) == nil
		},
	}
	if ba := p.BrowserSessionAuth(); ba != nil {
		a.Session = func(r *http.Request) (*sitegw.SiteViewer, error) {
			info, err := ba.AuthenticateHTTP(r)
			if err != nil || info == nil {
				return nil, err
			}
			v := &sitegw.SiteViewer{UserID: info.UserID, Email: info.Email, Roles: info.Roles}
			if found, ok := reg.GetForRoles(info.Roles); ok {
				v.Persona = found.Name
			}
			v.Name = sitepeople.DisplayName(r.Context(), p.UserStore(), info.Email)
			verified, stated := info.Claims[browsersession.ClaimEmailVerified].(bool)
			v.EmailUnverified, v.Stated = stated && !verified, info.UnverifiedEmail
			return v, nil
		}
	}
	return a
}

// Wrap sends a served hostname to the gateway.
func (l *Layer) Wrap(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return l.gateway.Wrap(l.access.AfterSignOut(next))
}

// AskThrough lets a page that refuses somebody offer to ask the site's owner
// for access (#3535), through the portal's own requests; ok is false on a
// deployment without them. It is called before the layer serves.
func (l *Layer) AskThrough(d accessreq.Deps, ok bool) {
	if l == nil || !ok {
		return
	}
	l.access.Asks = &sitegw.Asks{
		Before: func(ctx context.Context, siteID, userID string) (sitecards.Asked, error) {
			h, err := d.BeforeSite(ctx, siteID, userID)
			if err != nil {
				return sitecards.Asked{}, err
			}
			out := sitecards.Asked{TooOften: h.Today >= accessreq.MaxPerDay}
			if h.Pending != nil {
				out.Since = &h.Pending.CreatedAt
			}
			return out, nil
		},
		Ask: func(ctx context.Context, siteID, env string, v epform.Viewer, message string) error {
			return d.AskSite(ctx, &access.User{UserID: v.UserID, Email: v.Email, Roles: v.Roles}, siteID, env, message)
		},
	}
}

// Start begins the handoff sweep, the reading of saved settings, the release
// sweep's schedule and the traffic flush, and returns what stops them.
// instance is this process's X-Platform-Instance, the name its traffic is
// recorded under.
func (l *Layer) Start(ctx context.Context, instance string, notify *notification.Enqueuer) (stop func()) {
	if l == nil {
		return func() {}
	}
	l.instance = instance
	l.stop, l.done = make(chan struct{}), make(chan struct{})
	var loops sync.WaitGroup
	loops.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteHandoffSweep, Every: sweepEvery, Stop: l.stop, Body: func(ctx context.Context) error {
			return l.runtime.Store.ExpireHandoffs(ctx, time.Now())
		}})
	})
	loops.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteSettingsRefresh, Every: refreshEvery, Stop: l.stop, Body: l.runtime.Refresh})
	})
	l.startOptional(ctx, &loops)
	l.runtime.TellManagersThrough(notify)
	loops.Go(func() { l.runtime.Certificates.Run(ctx, l.stop) })
	l.startTraffic(ctx, &loops)
	go func() {
		loops.Wait()
		close(l.done)
	}()
	return l.shutdown
}

// startOptional starts the loops a deployment may leave out: the change
// watcher, content pages, release pruning and type checks.
func (l *Layer) startOptional(ctx context.Context, loops *sync.WaitGroup) {
	goIf := func(on bool, run func()) {
		if on {
			loops.Go(run)
		}
	}
	goIf(l.watcher != nil, func() { l.watcher.Run(ctx, l.stop) })
	goIf(l.runtime.ContentPages != nil, func() { l.runtime.ContentPages.Run(ctx, l.stop) })
	goIf(l.runtime.Prune != nil, func() { l.runtime.Prune.Loop(ctx, l.stop) })
	goIf(l.runtime.Typechecks != nil, func() { l.runtime.Typechecks.Loop(ctx, l.stop) })
}

// startTraffic starts the traffic flush and sweep where the deployment
// records traffic.
func (l *Layer) startTraffic(ctx context.Context, loops *sync.WaitGroup) {
	f := l.trafficFlusher()
	if f == nil {
		return
	}
	loops.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{
			Name: bgloop.NameSiteTrafficFlush, Every: sitetraffic.FlushEvery, Stop: l.stop, Body: f.Flush,
			// What a replica holds when it stops is written once more.
			Final: func(ctx context.Context) { _ = f.Flush(ctx) },
		})
	})
	loops.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteTrafficSweep, Every: sweepEvery, Stop: l.stop, Body: l.sweepTraffic})
	})
}

// trafficFlusher is the loop body that adds this replica's traffic into the
// shared rows (#2647), named by the X-Platform-Instance it answers as; nil
// where the deployment records none.
func (l *Layer) trafficFlusher() *sitetraffic.Flusher {
	rt := l.runtime
	if rt.Traffic == nil || rt.TrafficStore == nil {
		return nil
	}
	return &sitetraffic.Flusher{
		Tally: rt.Traffic, Store: rt.TrafficStore, Instance: l.instance, Beat: rt.TrafficStore.Beat,
		Enabled: func() bool { return rt.Live.Get().Traffic.IsEnabled() },
	}
}

// sweepTraffic removes traffic rows past their retention.
func (l *Layer) sweepTraffic(ctx context.Context) error {
	cfg := l.runtime.Live.Get().Traffic
	now := time.Now()
	n, err := l.runtime.TrafficStore.Sweep(ctx, now.Add(-cfg.Minutes()), now.Add(-cfg.Hours()))
	bgloop.Purged(ctx, bgloop.NameSiteTrafficSweep, n)
	return err
}

func (l *Layer) shutdown() {
	if l.stop != nil {
		close(l.stop)
		<-l.done
	}
}
