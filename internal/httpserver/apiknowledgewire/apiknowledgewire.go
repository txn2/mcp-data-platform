// Package apiknowledgewire assembles an API catalog's vendor knowledge
// (#2880) from the platform: the archive check and its schedule, which
// catalogs' pages and templates each caller sees (only those with a trusted
// connection their persona reaches), the vendor libraries a script loads, the
// pages api_discover lists, the templates manage_script offers, the admin
// routes and the portal's template routes. A package of its own because the
// composition root is at its size budget.
package apiknowledgewire

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/admin/apiknowledgeapi"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/savegatewire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// scriptStore is where a copy of a template is saved (*scriptstore.Store).
type scriptStore interface {
	GetByName(ctx context.Context, owner, name string) (*script.Script, error)
	GetByID(ctx context.Context, id string) (*script.Script, error)
	Create(ctx context.Context, sc *script.Script, author script.Author) error
}

// configModeFile is the config store mode in which the admin API is read
// only, as pkg/admin reads it.
const configModeFile = "file"

// Feature is the assembled feature. A nil *Feature (no database, no API
// catalogs or no knowledge pages) does nothing.
type Feature struct {
	p       *platform.Platform
	store   *apiknowledge.Store
	svc     *apiknowledge.Service
	loop    *apiknowledge.Loop
	pages   knowledgepage.VendorReconciler
	gate    *scriptsave.Gate
	scripts scriptStore
	isAdmin func([]string) bool
	// personas resolves the personas a caller's roles hold; trust is every
	// catalog's connections with their trust, read live.
	personas *persona.Registry
	trust    func() map[string][]vendorlinks.TrustRef
	// portalBase is the portal's public address, for a link in a mail.
	portalBase string

	mu       sync.Mutex
	notifier *apichange.ChannelNotifier
	enqueue  *notification.Enqueuer
}

// One feature per platform: the server and the portal mount reach the same one.
var built sync.Map

// For is the platform's feature, built and installed on the first call. The
// server passes notify; the portal mount, which may come first, passes nil.
func For(p *platform.Platform, notify *notifydelivery.Handle) *Feature {
	if p == nil {
		return nil
	}
	v, _ := built.LoadOrStore(p, &onceFeature{})
	of, _ := v.(*onceFeature)
	of.once.Do(func() { of.f = build(p) })
	of.f.withNotify(p, notify)
	return of.f
}

type onceFeature struct {
	once sync.Once
	f    *Feature
}

func build(p *platform.Platform) *Feature {
	if p.DB() == nil || p.APIGatewayCatalogStore() == nil {
		return nil
	}
	pages, ok := p.PortalKnowledgePageStore().(knowledgepage.VendorReconciler)
	if !ok {
		return nil
	}
	f := &Feature{
		p: p, store: &apiknowledge.Store{DB: p.DB()}, pages: pages, gate: savegatewire.Gate(p),
		scripts: scriptstore.New(p.DB()), isAdmin: p.PersonaRegistry().AdminRule(p.Config().Admin.Persona),
		personas: p.PersonaRegistry(), trust: catalogTrust(p.ToolkitRegistry()), portalBase: p.Config().Portal.PublicBaseURL,
	}
	limits := limitsOf(p.Config().APIGateway.CatalogFetch.Knowledge)
	f.svc = &apiknowledge.Service{
		Store: f.store, Pages: pages, Trusted: f.trusted, Limits: limits, Gate: f.importGate, Notify: f.notify,
		Fetch: fetcher(limits.MaxArchiveBytes),
		Checker: apiknowledge.Checker{
			Registered: func() []string {
				return platform.RegisteredToolNames(p.ToolkitRegistry().AllTools(), p.PlatformTools())
			},
			Secrets: secretscan.Detector{Known: platformfeedbackwire.KnownValues(p)},
		},
	}
	f.loop = &apiknowledge.Loop{Service: f.svc, DB: p.DB()}
	knowledgepage.SetVendorScope(f.scope)
	scriptlib.SetNamespaced(&apiknowledge.Libraries{Store: f.store, Trusted: f.trusted})
	vendorlinks.Set(f.knowledgeLinks)
	scriptexamples.SetVendors(vendors{f: f})
	return f
}

func limitsOf(c apicatalog.KnowledgeLimits) apiknowledge.Limits {
	return apiknowledge.Limits{
		MaxArchiveBytes: c.MaxArchiveBytes, MaxPages: c.MaxPages, MaxPageBytes: c.MaxPageBytes,
		MaxAutomations: c.MaxAutomations, MaxAutomationBytes: c.MaxAutomationBytes,
	}.Normalized()
}

// fetcher reads an archive through the catalog fetch: the SSRF guard, the
// operator's private prefixes, a conditional request and a size bound.
func fetcher(maxBytes int64) apiknowledge.Fetcher {
	return func(ctx context.Context, url, etag string) (*apiknowledge.Fetched, error) {
		res, err := apicatalog.FetchFromURL(ctx, url, apicatalog.FetchOptions{MaxBytes: maxBytes, IfNoneMatch: etag})
		if errors.Is(err, apicatalog.ErrTooLarge) {
			return nil, apiknowledge.TooLarge(maxBytes)
		}
		if err != nil {
			return nil, errors.New(apicatalogs.Why(err.Error()))
		}
		return &apiknowledge.Fetched{Data: []byte(res.Content), ETag: res.ETag, NotModified: res.NotModified}, nil
	}
}

func (f *Feature) withNotify(p *platform.Platform, notify *notifydelivery.Handle) {
	if f == nil || notify == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.notifier != nil {
		return
	}
	n := &apichange.ChannelNotifier{Settings: apichange.NewSettings(p.DB()), PortalBase: p.Config().Portal.PublicBaseURL}
	if s := notify.AlertChannels(); s != nil {
		n.Sender = s
	}
	f.notifier, f.enqueue = n, notify.Enqueuer()
}

// notify sends a check's notice to the API change channels and, when the
// catalog stopped being trusted, tells each owner of an automation loading
// its libraries.
func (f *Feature) notify(ctx context.Context, n apiknowledge.Notice) {
	f.mu.Lock()
	notifier, enqueue := f.notifier, f.enqueue
	f.mu.Unlock()
	if notifier != nil {
		notifier.Knowledge(ctx, n.Key, n.Catalog, n.Title, n.Body)
	}
	base := f.portalBase
	for owner, scripts := range n.Owners {
		names := make([]string, 0, len(scripts))
		for _, s := range scripts {
			names = append(names, s.Name)
		}
		link := ""
		if base != "" && len(scripts) > 0 {
			link = base + "/portal/automations/" + scripts[0].ID
		}
		_, err := enqueue.Notify(ctx, owner, notification.CategoryScriptRun, notification.Payload{
			Kind: notification.KindVendorLibraryUntrusted, ItemTitle: n.Catalog, Message: strings.Join(names, ", "), Link: link,
		})
		if err != nil {
			slog.WarnContext(ctx, "api knowledge: telling an owner their automations' catalog is untrusted failed",
				"error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// Mount registers the admin routes behind auth, when the admin API is on.
func (f *Feature) Mount(mux *http.ServeMux, auth func(*platform.Platform) func(http.Handler) http.Handler, author func(*http.Request) string) {
	if f == nil || !f.p.Config().Admin.IsEnabled() {
		return
	}
	catalogs := f.p.APIGatewayCatalogStore()
	apiknowledgeapi.Register(mux, auth(f.p), apiknowledgeapi.Config{
		Knowledge: f.store, Service: f.svc, Pages: f.pages, Author: author, Audit: f.p.Audit().Logger(),
		Mutable: f.p.ConfigStore() != nil && f.p.ConfigStore().Mode() != configModeFile,
		CatalogExists: func(ctx context.Context, id string) bool {
			c, err := catalogs.GetCatalog(ctx, id)
			return err == nil && c != nil
		},
		Connections: func(context.Context) map[string][]apiknowledgeapi.Connection {
			out := map[string][]apiknowledgeapi.Connection{}
			for catalog, refs := range f.trust() {
				for _, r := range refs {
					out[catalog] = append(out[catalog], apiknowledgeapi.Connection{Name: r.Name, Trusted: r.Trusted})
				}
			}
			return out
		},
	})
}

// Start begins the scheduled checks and the trust sweep.
func (f *Feature) Start(ctx context.Context) {
	if f != nil {
		f.loop.Start(ctx)
	}
}

// Stop ends them.
func (f *Feature) Stop() {
	if f != nil {
		f.loop.Stop()
	}
}

// catalogTrust reads every catalog's connections, with their trust, as this
// replica's API gateway toolkits serve them at the moment of the call.
func catalogTrust(reg *registry.Registry) func() map[string][]vendorlinks.TrustRef {
	return func() map[string][]vendorlinks.TrustRef {
		out := map[string][]vendorlinks.TrustRef{}
		if reg == nil {
			return out
		}
		for _, tk := range reg.All() {
			if t, ok := tk.(interface {
				CatalogTrust() map[string][]vendorlinks.TrustRef
			}); ok {
				for catalog, refs := range t.CatalogTrust() {
					out[catalog] = append(out[catalog], refs...)
				}
			}
		}
		return out
	}
}

// trusted is each catalog's trusted connections now.
func (f *Feature) trusted(context.Context) map[string][]string {
	out := map[string][]string{}
	for catalog, refs := range f.trust() {
		for _, r := range refs {
			if r.Trusted {
				out[catalog] = append(out[catalog], r.Name)
			}
		}
	}
	return out
}
