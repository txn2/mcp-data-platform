// Package httpserver assembles the platform's HTTP surface: the mux and route
// table (MCP streamable HTTP, SSE, OAuth, admin/portal/resources/gateway/
// observability REST APIs, portal UI), CORS, and the drain/shutdown sequencing
// that lets connected agents reconnect to a new build. main.go owns flag
// parsing, config load, platform construction, signal handling, and the
// run/shutdown loop; it hands a fully-constructed platform to Serve.
package httpserver

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/automationwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/livewire"
	"github.com/txn2/mcp-data-platform/internal/refscheme"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	_ "github.com/txn2/mcp-data-platform/internal/apidocs" // Swagger API docs
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/blobsheets"
	"github.com/txn2/mcp-data-platform/internal/buildinfo"
	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accesswire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/adminwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/alertwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apicatalogwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apichangewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apiknowledgewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/appdbwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/assetwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/catalogwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/chatwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/connectionwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/consentwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/corshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/desktopwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/discussionwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/endpointwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/exportwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/formwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/guestwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/health"
	"github.com/txn2/mcp-data-platform/internal/httpserver/holderwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/httpauth"
	"github.com/txn2/mcp-data-platform/internal/httpserver/instanceheader"
	"github.com/txn2/mcp-data-platform/internal/httpserver/mapwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifywire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/operationswire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projecteventwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/readahead"
	"github.com/txn2/mcp-data-platform/internal/httpserver/settingswire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/storagewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/thumbwire"
	"github.com/txn2/mcp-data-platform/internal/platform/listenbridge"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/shutdown"
	"github.com/txn2/mcp-data-platform/internal/site/portalproof"
	"github.com/txn2/mcp-data-platform/internal/ui"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/session"
)

const (
	defaultReadHeaderTimeout = 10 * time.Second
	// defaultIdleTimeout closes a keep-alive connection that sends no next
	// request, so idle connections cannot accumulate without bound. A
	// request's own body and response (an upload, an SSE stream) are not
	// bounded by it.
	defaultIdleTimeout       = 120 * time.Second
	fallbackGracePeriod      = 25 * time.Second
	fallbackPreShutdownDelay = 2 * time.Second
)

// logKeyError is the structured-log key for an error value.
const logKeyError = "error"

// sessionDrainSettle is how long in-flight requests are given to finish before
// live MCP sessions are closed on shutdown (#675). Long-lived SSE and streamable
// streams never go idle, so until the sessions are closed the agent stays on the
// old build; closing them drops the stream so Claude Code auto-reconnects to the
// new build. A var so tests can lower it; capped at the grace period at use.
var sessionDrainSettle = 3 * time.Second

// httpConfig holds configuration extracted from the platform for HTTP servers.
type httpConfig struct {
	requireAuth   bool
	portalUI      bool
	tlsEnabled    bool
	tlsCertFile   string
	tlsKeyFile    string
	streamableCfg platform.StreamableConfig
	shutdownCfg   platform.ShutdownConfig
	observe       httpobs.Config // the request observer's metrics and slow threshold (#1889)
	// mcpServer is closed-out on shutdown so connected agents reconnect to the new
	// build (#675). Carried on the config so listenAndServe stays within its arg budget.
	mcpServer *mcp.Server
	// authenticator is the same auth entry point the protocol middleware uses. The
	// MCP auth gateway calls it to reject a present-but-invalid token at the HTTP
	// layer with 401 + WWW-Authenticate (#926). Nil when the platform is nil
	// (tests) — the gate then stays presence-only.
	authenticator middleware.Authenticator
	// drainBackground is the platform's Drain: the background work in flight
	// (a managed-script run) is given the HTTP drain's budget to finish, from
	// the moment the shutdown signal arrives (#2058). Nil without a platform.
	drainBackground func(context.Context) error
	// closeStreams ends the live updates of open pages (#3601) when the requests
	// are about to be waited for: they end at no other time, and each page then
	// opens another on a replica that stays. Nil without a platform.
	closeStreams func()
}

func extractHTTPConfig(p *platform.Platform) httpConfig {
	var cfg httpConfig
	if p != nil && p.Config() != nil {
		c := p.Config()
		cfg.requireAuth = !c.Auth.AllowAnonymous
		cfg.portalUI = (c.Portal.Enabled == nil || *c.Portal.Enabled) && ui.Available()
		cfg.tlsEnabled = c.Server.TLS.Enabled
		cfg.tlsCertFile = c.Server.TLS.CertFile
		cfg.tlsKeyFile = c.Server.TLS.KeyFile
		cfg.streamableCfg = c.Server.Streamable
		cfg.shutdownCfg = c.Server.Shutdown
		cfg.drainBackground = p.Drain
		cfg.observe = httpobs.Config{Metrics: p.Metrics(), SlowThreshold: c.Server.SlowRequestThreshold}
		cfg.authenticator = p.Authenticator()
	}
	return cfg
}

// newSSEHandler creates an SSE handler with auth middleware. When auth is
// required it always routes through RequireAuthWithOAuth so the invalid-token
// gate (#926) fires on SSE, matching the streamable transport (mountRootHandler).
// With no OAuth server, resourceMetadataURL is empty and the 401 simply omits the
// resource_metadata parameter.
func newSSEHandler(mcpServer *mcp.Server, requireAuth bool, resourceMetadataURL string, authenticator middleware.Authenticator) http.Handler {
	sseHandler := mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
		return mcpServer
	}, nil)

	if requireAuth {
		return httpauth.RequireAuthWithOAuth(authenticator, resourceMetadataURL)(sseHandler)
	}
	return httpauth.OptionalAuth()(sseHandler)
}

// resourceMetadataURL returns the protected resource metadata URL if OAuth is
// enabled, or empty string otherwise.
func resourceMetadataURL(p *platform.Platform) string {
	if p == nil || p.OAuthServer() == nil {
		return ""
	}
	return p.Config().OAuth.Issuer + "/.well-known/oauth-protected-resource"
}

// Serve assembles the full HTTP mux (MCP streamable HTTP + SSE, OAuth, admin/
// portal/resources/gateway/observability REST APIs, portal UI, health) and
// blocks serving it on address until ctx is canceled, then drains gracefully.
// Gateway/api-gateway integrations (broadcaster, token stores, catalog
// store, embed-job queue) and the admin self-connection are wired by
// p.WireRuntime in the caller, which runs before this HTTP setup. That
// keeps their ordering in one place (#854): the SSE long-poll path still
// gets the broadcaster wired into the gateway toolkit before the listener
// comes up at the end of this function, so AwareHandler never accepts a
// subscriber ahead of the wiring.
func Serve(ctx context.Context, mcpServer *mcp.Server, p *platform.Platform, address string) error {
	if p != nil {
		// Start the background OAuth refresher once toolkits and
		// connection store are wired. Single-call here (not in the
		// platform constructor) so the resolver can read the live
		// ConnectionStore + OAuthKindHandlers from the fully-set-up
		// platform — these are not available at platform.New time.
		connectionwire.StartRefresher(p)
	}

	// Email notification substrate (queue + send worker + LISTEN adapter).
	// Owned by this composition root: started before the surfaces that
	// enqueue into it mount, stopped after the HTTP server drains.
	notify := notifywire.BuildNotifications(p, notifywire.Brand{
		Name:           portalBrandName(p),
		UnsubscribeURL: guestwire.UnsubscribeURL(p),
	})
	budgets, assigned := projectwire.BudgetNotices(p, notify), projectwire.AssignedNotices(p, notify)
	chats := chatwire.Build(notify) // judges every notice of a chat, so it is there before the first is sent (#3602)
	defer chats.Close()
	notify.Start(ctx)
	defer notify.Stop()
	stopBudgets := budgets.Start(ctx)
	defer stopBudgets()

	// Scheduled knowledge review-queue staleness check (#803). It enqueues
	// through the substrate above, so it starts after it and stops before it.
	stopAlerts := alertwire.StartReviewAlerts(ctx, p, notify)
	defer stopAlerts()
	stopReminders := assetwire.StartReminders(ctx, p, notify)
	defer stopReminders()

	// Connection-revocation alerts (#1694). The sink is attached to the
	// auth-event writer here, once the substrate it enqueues into exists; the
	// escalation sweep starts and stops alongside the check above.
	connEscalator := alertwire.WireConnRevocationAlert(p, notify)
	connEscalator.Start(ctx)
	defer connEscalator.Stop()

	mux := http.NewServeMux()
	hcfg := extractHTTPConfig(p)
	hc := health.NewChecker()
	if p != nil && p.DB() != nil {
		hc.WatchPool(health.NewPoolProbe(p.DB(), health.DefaultPoolWait, health.DefaultPoolStarvedFor))
	}

	if !hcfg.tlsEnabled {
		slog.WarnContext(ctx, "HTTP transport without TLS; credentials may be transmitted in plaintext")
	}

	// Health endpoints (registered before catch-all /)
	mux.Handle("/healthz", hc.LivenessHandler())
	mux.Handle("/readyz", hc.ReadinessHandler())

	// robots.txt and the tab icon every page names, both read without a session (#2460).
	var logos []string
	if p != nil {
		logos = []string{p.Config().Portal.LogoLight, p.Config().Portal.Logo}
	}
	ui.MountSiteFiles(mux, logos...)

	adminwire.MountClientDocument(mux, p)

	// Mount OAuth server if enabled
	if p != nil && p.OAuthServer() != nil {
		consentwire.Wire(p)
		registerOAuthRoutes(mux, p.OAuthServer())
		slog.InfoContext(ctx, "OAuth server enabled")
	}

	// Mount OAuth protected resource metadata (RFC 9728) when OAuth is
	// enabled. MCP clients discover the authorization server from this
	// endpoint after receiving an HTTP 401 with WWW-Authenticate header.
	rmURL := resourceMetadataURL(p)
	if rmURL != "" {
		issuer := p.Config().OAuth.Issuer
		mux.Handle("/.well-known/oauth-protected-resource",
			sdkauth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
				Resource:               issuer,
				AuthorizationServers:   []string{issuer},
				BearerMethodsSupported: []string{"header"},
				ResourceName:           p.Config().Server.Name,
			}))
		slog.InfoContext(ctx, "OAuth protected resource metadata enabled on /.well-known/oauth-protected-resource")
	}

	// Mount browser auth routes (OIDC login/callback/logout), and the desktop app's.
	desk, updates := desktopwire.New(p, serverClientIPs), livewire.Build(p)
	mountBrowserAuth(mux, p, desk, updates)

	// Mount the no-login notification opt-out linked from email footers (#1001)
	guestwire.MountUnsubscribe(mux, p, notify, portalBrandName(p))

	// What a change replaced, for the few minutes it can be taken back (#3584).
	// A mount that offers undo registers how its kind is restored.
	steps := undoSteps(p)

	// Mount admin API if enabled
	mountAdminAPI(mux, p, notify)

	// Inbound webhooks (#1870): the receiver at /hooks/, the source admin
	// routes, and the compactor, which starts once the mux is complete.
	hooks, err := buildWebhooks(p, address)
	if err != nil {
		return err
	}
	hooks.Mount(mux)
	formwire.Attach(p, hooks) // a form stores its accepted submissions in a webhook source (#2178)
	hooks.AttachScriptRuns(p) // each stored event runs the automations naming its source (#2332)
	// The webhook receiver's alerts (#2149) post through the notification
	// substrate; they start and stop with the receiver.
	enableWebhookAlerts(hooks, p, notify)
	hooks.MountAdmin(mux, p, buildAdminAuth, adminEmail)
	adminwire.MountDatabaseAPIs(mux, p, buildAdminAuth)
	stopStates := connectionwire.Mount(ctx, mux, p, buildAdminAuth, adminEmail) // connections and whether each works (#3461)
	defer stopStates()
	peoplewire.Mount(mux, p, func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, adminEmail, notify) // people, personas, addresses (#2269, #2882, #2883)
	accesswire.Mount(mux, p, buildAdminAuth, adminEmail, steps)                                                       // personas, users, API keys, OAuth clients and secrets (#3479 to #3489)
	assetwire.MountAdmin(mux, p, buildAdminAuth, adminEmail, steps)                                                   // tags, and who owns an asset or a collection (#3449, #3450, #3452)
	// Dashboard, Tools, Change log and what else an administrator runs the platform with (#3435)
	operationswire.Mount(mux, p, operationswire.Deps{
		Auth: func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, Admin: adminEmail, Notify: notify, Steps: steps,
	})
	tablewire.MountAdmin(mux, p, buildAdminAuth) // table registrations and the scratch reconcile (#2136)

	// Street maps (#2068): the basemap archives and their listing, served
	// with no session ahead of the portal UI's catch-all, the settings routes,
	// and the fetch, which starts once the mux is complete.
	streetMaps := mapwire.Build(p)
	streetMaps.Mount(mux, func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, adminEmail)

	// Storage capacity (#2148): the admin routes, and the sampling and alert loop, which starts once the mux is complete.
	apiChanges := apichangewire.Build(p, notify) // API catalog specs kept current (#2469)
	apiChanges.Mount(mux, p, buildAdminAuth, adminEmail)
	apicatalogwire.Mount(mux, p, buildAdminAuth, adminEmail, steps) // the pages of API catalogs (#3457, #3458)
	vendorKnowledge := apiknowledgewire.For(p, notify)              // vendor knowledge pages and automations (#2880)
	vendorKnowledge.Mount(mux, buildAdminAuth, adminEmail)
	storage := storagewire.Build(p, notify)
	storagewire.Mount(mux, p, storage, func() func(http.Handler) http.Handler { return buildAdminAuth(p) })
	appdbwire.Mount(ctx, mux, p, notify, appdbwire.Admin{Auth: func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, Actor: adminEmail}) // application databases (#2406, #2409)

	endpointwire.Mount(mux, p, func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, adminEmail)           // endpoints (#2170)
	sites, err := sitehttp.Build(mux, p, func() func(http.Handler) http.Handler { return buildAdminAuth(p) }, adminEmail) // sites and pages (#2517, #2518)
	if err != nil {
		return err
	}
	sites.AskThrough(accessreqwire.Asking(p, notify))
	proof := portalproof.New(guestwire.SigningKey(p)) // by which this portal recognizes itself under a pages domain (#3517)
	settingswire.Mount(mux, p, settingswire.Parts{    // every section of Settings in one shape (#3502 to #3528)
		Auth: buildAdminAuth, Actor: adminEmail, Steps: steps, Notify: notify, Storage: storage, Webhooks: hooks.AlertState, Proof: proof, Addresses: sites.DomainAddresses,
	})
	catalogScan := catalogwire.Build(p) // the catalog scan (#1918)
	catalogScan.MountAdmin(mux, buildAdminAuth, adminEmail)
	// The built-in platform-admin self-connection (issue #543) that lets an
	// admin drive /api/v1/admin/* through the api gateway is seeded by
	// p.WireRuntime (caller), after the gateway integrations it depends
	// on. The admin API mounted just above is the loopback surface it targets.

	// Mount portal API if enabled
	discussions := &discussionwire.Discussions{}
	holders := holderwire.Build(p, notify)
	if err := mountPortalAPI(mux, p, portalParts{notify: notify, webhooks: hooks, steps: steps, discussions: discussions, holders: holders, desk: desk, live: updates, assigned: assigned, chats: chats, uiAvailable: ui.Available()}); err != nil {
		return err
	}
	// People are reminded of the requests that wait on them (#3710), once every
	// kind of request is mounted.
	stopRequestReminders := holders.StartReminders(ctx, alertwire.ReviewAlertInterval())
	defer stopRequestReminders()
	slog.DebugContext(ctx, "changes that can be taken back", "kinds", steps.Kinds())

	// Mount managed resources API if enabled
	mountResourcesAPI(mux, p, notify, discussions)

	// Mount the REST gateway shim if an apigateway toolkit is loaded.
	// Exposes api_invoke_endpoint over plain HTTP for non-MCP clients
	// (e.g. Apache NiFi). Auth + persona + audit all flow through the
	// MCP middleware chain via an in-memory session.
	mountGatewayAPI(mux, mcpServer, p, hcfg.requireAuth)

	// Mount the authenticated PromQL query proxy the portal's observability
	// views read from (#462); always mounted, 503 when Prometheus is not configured.
	mountObservabilityProxy(mux, p, hcfg.requireAuth)

	// Mount unified portal UI (includes both portal and admin sections)
	mountPortalUI(mux, p, ui.Available())

	// Mount SSE handler (legacy clients)
	wrappedSSE := newSSEHandler(mcpServer, hcfg.requireAuth, rmURL, hcfg.authenticator)
	mux.Handle("/sse", wrappedSSE)
	mux.Handle("/message", wrappedSSE)
	slog.InfoContext(ctx, "SSE transport enabled on /sse, /message")

	// Build and mount the root handler (MCP streamable HTTP + session + browser redirect).
	rootHandler := buildRootHandler(ctx, mcpServer, p, hcfg)
	mountRootHandler(mux, rootHandler, hcfg, rmURL)

	// The export routes (PDF, #1983; standalone download, #2530) and the tile worker read the complete mux, through the CORS layer a browser's reads pass; the worker stops after the drain.
	exportwire.MountFor(mux, p)
	thumbs := thumbwire.Build(p, corshttp.Middleware(mux))
	thumbwire.BindCaptures(p, corshttp.WithoutHooks(mux, corshttp.Middleware(mux))) // pages captured (#2949); an endpoint answers its own cross-origin requests, as at the listener (#3186)
	// The platform-admin connection serves a managed script's call with the same complete mux, as the script's own identity (#2086).
	if p != nil {
		selfcall.Install(p.ToolkitRegistry().All(), corshttp.Middleware(mux))
	}
	blobsheets.Install() // a content route answers ?sheets= with a workbook's sheets (#2952)
	thumbs.Start(ctx)
	defer thumbs.Stop()
	go automationwire.EndGoneKeys(ctx, p)

	hooks.Start(ctx)
	defer hooks.Stop()
	catalogScan.Start(ctx)
	defer catalogScan.Stop()

	streetMaps.Start(ctx)
	defer streetMaps.Stop()
	storage.Start(ctx)
	defer storage.Stop()
	stopSites := sites.Start(ctx, instanceheader.HostName(address), notify.Enqueuer())
	defer stopSites()
	apiChanges.Start(ctx)
	defer apiChanges.Stop()
	vendorKnowledge.Start(ctx)
	defer vendorKnowledge.Stop()
	stopEvents := projecteventwire.Start(ctx, p) // what happens in a project starts an automation (#3740)
	defer stopEvents()
	stopReading := readahead.Start(ctx, p) // what a page reads of the automations' sources, read before it asks (#3633)
	defer stopReading()

	stopUpdates := updates.Start(ctx) // what changes, told to open pages (#3601)
	defer stopUpdates()

	hcfg.mcpServer, hcfg.observe.Mux, hcfg.closeStreams = mcpServer, mux, updates.Close
	// The observer is outermost (#1889): every request, a CORS preflight and a webhook included, is measured under its route template.
	return listenAndServe(ctx, address, instanceheader.Middleware(instanceheader.HostName(address), httpobs.Middleware(hcfg.observe)(proof.Middleware(sites.Wrap(corshttp.WithoutHooks(refscheme.HTTP(endpointwire.Raw(p, mux)), corshttp.Gated(streetMaps.SiteCheck(), portalBaseURL(p))(refscheme.HTTP(basedon.Guard("/api/v1/", mux)))))))), hcfg, hc)
}

// buildRootHandler constructs the MCP streamable HTTP handler with optional
// session-aware wrapping, whose listen bridge runs until ctx ends. Browser
// redirect is applied in mountRootHandler so it wraps outside the auth gateway.
func buildRootHandler(ctx context.Context, mcpServer *mcp.Server, p *platform.Platform, hcfg httpConfig) http.Handler {
	streamableHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcpServer
	}, &mcp.StreamableHTTPOptions{
		SessionTimeout: hcfg.streamableCfg.SessionTimeout,
		Stateless:      hcfg.streamableCfg.Stateless,
	})

	// Wrap with AwareHandler when using external session store (database mode
	// forces Stateless: true on the SDK; sessions are managed against the store).
	var handler http.Handler = streamableHandler
	if p != nil && p.SessionStore() != nil && hcfg.streamableCfg.Stateless {
		aware := session.NewAwareHandler(streamableHandler, session.HandlerConfig{
			Store:       p.SessionStore(),
			TTL:         p.Config().Sessions.TTL,
			Broadcaster: p.Broadcaster(),
			// A session resumed on another build is told its tool list
			// changed (#1946).
			Build: buildinfo.Version,
		})
		// A 2026-07-28 client (Stateless only) is told on its listen stream (#1967).
		handler = aware
		listenbridge.Wire(ctx, mcpServer, p.Broadcaster(), aware)
		// Broadcaster() is non-nil after New; operators grep "+ broadcaster".
		slog.InfoContext(ctx, "Session-aware handler enabled (external session store + broadcaster)")
	}

	return handler
}

// mountRootHandler registers the root handler on the mux, optionally wrapping
// it with the MCP auth gateway when authentication is required.
// Browser redirect wraps OUTSIDE the auth gateway so that browser requests
// (Accept: text/html) redirect to /portal/ without hitting the 401.
func mountRootHandler(mux *http.ServeMux, rootHandler http.Handler, hcfg httpConfig, rmURL string) {
	handler := rootHandler
	if hcfg.requireAuth {
		handler = httpauth.MCPAuthGateway(hcfg.authenticator, rmURL)(handler)
		slog.Info("Streamable HTTP transport enabled on / (auth required)")
	} else {
		slog.Info("Streamable HTTP transport enabled on / (anonymous)")
	}

	if hcfg.portalUI {
		handler = browserRedirectMiddleware(handler)
	}

	mux.Handle("/", handler)
}

func listenAndServe(ctx context.Context, addr string, handler http.Handler, hcfg httpConfig, hc *health.Checker) error {
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		IdleTimeout:       defaultIdleTimeout,
	}

	gracePeriod := hcfg.shutdownCfg.GracePeriod
	if gracePeriod == 0 {
		gracePeriod = fallbackGracePeriod
	}
	preDelay := hcfg.shutdownCfg.PreShutdownDelay
	if preDelay == 0 {
		preDelay = fallbackPreShutdownDelay
	}

	// drained closes when the drain sequence below has finished, which is what
	// the return path waits on: every background component the platform holds —
	// the notification worker, the managed-script run worker — is stopped by the
	// caller once this function returns, and stopping them while requests are
	// still in flight would tear down the machinery those requests are using.
	// The documented shutdown budget (pre-shutdown delay, then the HTTP drain,
	// then the lifecycle stop) describes exactly this order.
	drained := make(chan struct{})
	// failed ends the drain goroutine when the server never came up: left
	// waiting on ctx it would drain a server that never served, after the
	// caller had already returned the startup error.
	failed := make(chan struct{})
	go func() { // #nosec G118 -- ctx is the application-level shutdown context, not a request-scoped context
		defer close(drained)
		select {
		case <-ctx.Done():
		case <-failed:
			return
		}
		// Both may be ready by the time this runs, and select picks either.
		select {
		case <-failed:
			return
		default:
		}

		// Background work stops being taken on at the signal and is given until
		// the HTTP drain's own deadline to finish (#2058).
		background := shutdown.InBackground(hcfg.drainBackground, preDelay+gracePeriod)
		defer func() { <-background }()

		// Mark not-ready so K8s load balancer stops sending traffic.
		if hc != nil {
			hc.SetDraining()
			slog.InfoContext(ctx, "shutdown: readiness set to draining, waiting for LB deregistration",
				"pre_shutdown_delay", preDelay)
			time.Sleep(preDelay)
		}

		if hcfg.closeStreams != nil {
			hcfg.closeStreams()
		}
		slog.InfoContext(ctx, "shutdown: draining HTTP connections", "grace_period", gracePeriod)
		drainHTTPServer(server, hcfg.mcpServer, gracePeriod)
	}()

	// Mark ready just before we start accepting connections.
	if hc != nil {
		hc.SetReady()
	}

	err := listen(server, hcfg, addr)
	if err != nil && ctx.Err() == nil {
		// The server never came up, so there is nothing to drain. Waiting on
		// drained would hang on a startup failure.
		close(failed)
		return err
	}

	// Shutdown closes the listeners first and waits for connections second, so
	// the listen call above returns while requests are still being served.
	// Returning here would hand control back to the caller mid-drain — which is
	// true of the error path during a drain as much as the clean one, so the
	// wait comes before the error does. It is bounded by the drain's own grace
	// deadline, so a connection that never goes idle cannot hold shutdown open.
	<-drained
	return err
}

// listen serves until the server is shut down, reporting only a real listen
// failure: ErrServerClosed is the expected end of a drained server.
func listen(server *http.Server, hcfg httpConfig, addr string) error {
	if hcfg.tlsEnabled {
		slog.Info("Starting HTTP server with TLS", "addr", addr)
		if err := server.ListenAndServeTLS(hcfg.tlsCertFile, hcfg.tlsKeyFile); err != http.ErrServerClosed {
			return fmt.Errorf("listening with TLS on %s: %w", addr, err)
		}
		return nil
	}

	slog.Info("Starting HTTP server", "addr", addr)
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	return nil
}

// drainHTTPServer gracefully drains the HTTP server, then closes lingering MCP
// sessions so connected agents reconnect to the new build (#675). Long-lived
// SSE/streamable streams never go idle, so server.Shutdown does not complete until
// its grace deadline and the agent stays on the old build the whole time. It runs
// concurrently: in-flight requests get a brief settle, then the sessions are closed
// to drop those streams and trigger client auto-reconnect.
func drainHTTPServer(server *http.Server, mcpServer *mcp.Server, gracePeriod time.Duration) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), gracePeriod)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- server.Shutdown(shutdownCtx) }()

	settle := min(sessionDrainSettle, gracePeriod)
	select {
	case err := <-done:
		shutdown.LogHTTPDrain(err)
	case <-time.After(settle):
		shutdown.CloseSessions(shutdownCtx, mcpServer)
		shutdown.LogHTTPDrain(<-done)
	}
}

// portalBaseURL is the address people open the portal at, the platform's own
// origin beside the host a request arrives on; empty with no platform.
func portalBaseURL(p *platform.Platform) string {
	if p == nil || p.Config() == nil {
		return ""
	}
	return p.Config().Portal.PublicBaseURL
}
