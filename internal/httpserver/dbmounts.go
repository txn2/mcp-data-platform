package httpserver

// This file isolates the composition-root mount functions whose bodies can
// only run against a live Postgres: they early-return unless the platform has
// constructed its portal/resource stores or a versioning-capable prompt store,
// which requires a real database connection (ping-gated in platform.New).
// dbmounts_realdb_integration_test.go runs them (make test-realdb), and its
// coverage counts beside the unit tests'. The helpers they call that need no
// database stay in mounts.go.

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/homelayout"
	"github.com/txn2/mcp-data-platform/internal/httpserver/livewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcelimitwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablewire"
	"github.com/txn2/mcp-data-platform/internal/listviews"
	"github.com/txn2/mcp-data-platform/internal/live"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyassigned"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbgdraft"

	"github.com/txn2/mcp-data-platform/internal/httpserver/apiknowledgewire"

	"github.com/txn2/mcp-data-platform/internal/httpserver/collectionsweepwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/siteportalwire"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apiwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/applicationwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/assetwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/attachhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/automationwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/changesethttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/chatwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/desktopwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/discussionwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/embedwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/feedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/formpublishwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/formwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/generalfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/guestwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/holderwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/homewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/insightpageshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/integrationwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/knowledgewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/mentionhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifywire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personashare"
	"github.com/txn2/mcp-data-platform/internal/httpserver/platformfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectpagewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/projectwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/promptwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcelevel"
	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcesharewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/savegatewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/eventshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/flowhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/postshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/renamehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/submissionshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/thumbwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/userkeywire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/versionhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/webhookwire"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/knowledgebuiltin"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceaudit"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceupload"
	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec/recstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptwiring"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/contenturl"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/producedview"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	portaltoolkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// portalParts is what the server built before the portal API and the API uses.
type portalParts struct {
	notify   *notifydelivery.Handle
	webhooks *webhookwire.Webhooks
	steps    *undo.Steps
	// discussions are filled here, and given their files by the resources API.
	discussions *discussionwire.Discussions
	// holders is given each kind of request that can be taken or handed over
	// (#3710), nil without a database.
	holders *holder.Service
	// desk is the desktop app's side (#3720).
	desk *desktopwire.Desktop
	// live tells open pages what changed (#3601), nil without a database.
	live *live.Hub
	// assigned tells people of work that is assigned to them (#3756), nil without
	// a database.
	assigned *notifyassigned.Teller
	// chats are made here (#3602).
	chats *chatwire.Chats
	// uiAvailable reports whether this binary carries a frontend build, so the
	// portal application is actually served at /portal/. Passed in rather than
	// read here for the same reason mountPortalUI takes it: it is a property of
	// the build, and a test needs to state it.
	uiAvailable bool
}

// mountPortalAPI registers the portal REST API on the mux if portal is enabled.
func mountPortalAPI(mux *http.ServeMux, p *platform.Platform, built portalParts) error {
	if p == nil || portalDisabled(p) {
		return nil
	}
	if p.PortalAssetStore() == nil || p.PortalShareStore() == nil {
		slog.Warn("Portal enabled but stores not available (database required)")
		return nil
	}

	// Build the trusted-proxy-aware client-IP resolver for the public viewer's
	// rate limiter (#904). A malformed CIDR is a boot-time configuration error
	// surfaced here, the genuine startup path for the portal.
	rl := p.Config().Portal.RateLimit
	rlResolver, err := portalRateLimitResolver(rl, p.Config().Server.TrustedProxies)
	if err != nil {
		return err
	}

	var portalAuthOpts []portal.AuthenticatorOption
	if p.BrowserSessionAuth() != nil {
		portalAuthOpts = append(portalAuthOpts, portal.WithBrowserAuth(p.BrowserSessionAuth()))
	}
	portalAuth := portal.NewAuthenticator(p.Authenticator(), portalAuthOpts...)

	var adminRoles []string
	if pr := p.PersonaRegistry(); pr != nil {
		if adminP, ok := pr.Get(p.Config().Admin.Persona); ok {
			adminRoles = adminP.Roles
		}
	}
	// The one administrator rule (#2228): the persona a user's roles resolve
	// to is the admin persona. Every portal surface below asks it.
	isAdmin := p.PersonaRegistry().AdminRule(p.Config().Admin.Persona)

	notify, steps := built.notify, built.steps
	brandName := portalBrandName(p)
	embeds := embedwire.New(p.DB(), p.Config().Portal.Embeds)
	embedwire.Mount(mux, embeds, p.DB(), adminAuthIfEnabled(p), adminEmail)
	filescan.RegisterSettings(mux, adminAuthIfEnabled(p), filescan.New(p.DB(), p.Config().FileScan), adminEmail, adminchange.Trail{Audit: p.Audit().Logger()})
	resourcelimitwire.Mount(mux, p, adminAuthIfEnabled(p), adminEmail)                                                                                    // upload, zip and extract limits (#3153, #3572)
	scriptbgdraft.RegisterSettings(mux, adminAuthIfEnabled(p), scriptbgdraft.NewSettings(p.DB(), p.Config().Scripts.Draft), adminEmail, personaExists(p)) // draft limits by persona (#3246)

	deps := portal.Deps{
		AssetStore:                  p.PortalAssetStore(),
		ShareStore:                  p.PortalShareStore(),
		VersionStore:                p.PortalVersionStore(),
		CollectionStore:             p.PortalCollectionStore(),
		ThreadStore:                 p.PortalThreadStore(),
		KnowledgePageStore:          p.PortalKnowledgePageStore(),
		KnowledgePageDedupThreshold: p.Config().Knowledge.Pages.Resolve().DedupThreshold,
		// The way back from hiding a built-in page (#1390); the seam no-ops on
		// a store without the capability.
		RestoreBuiltinPages: func(ctx context.Context) (int, error) {
			return knowledgebuiltin.Restore(ctx, p.PortalKnowledgePageStore(), knowledgebuiltin.MapsOf(p.DB()))
		},
		S3Client:      p.PortalS3Client(),
		S3Bucket:      p.Config().Portal.S3Bucket,
		S3Prefix:      p.Config().Portal.S3Prefix,
		PublicBaseURL: p.Config().Portal.PublicBaseURL,
		// The managed resources an asset's content references (#1474). The
		// reader and blob client are the resource layer's, not the portal's:
		// a reference points at a resource, which lives in its own bucket.
		ContentRefs:      p.PortalContentRefStore(),
		FormViewerKey:    formwire.ViewerKey(p),
		ResourceReader:   p.ResourceStore(),
		ResourceBlobs:    p.ResourceS3Client(),
		ResourceS3Bucket: p.Config().Resources.Managed.S3Bucket,
		// The upload limit the resource write routes apply, reported on /me
		// so the upload dialog states the one in force (#1628, #3572).
		ResourceUploadLimit: resourcelimitwire.Of(p).MaxUploadBytes,
		// The hosts an HTML asset may frame and play media from (#2069).
		EmbedHosts: embeds.Hosts,
		// What produced an asset or a managed resource (#1569), and the lookup
		// that says whether a script producer still exists.
		Producers:          producedby.NewPostgres(p.DB()),
		ScriptNames:        portalScriptNames(p.DB()),
		ScriptRefs:         portalScriptRefs(p.DB()),
		RateLimit:          portal.RateLimitConfig{RequestsPerMinute: rl.RequestsPerMinute, BurstSize: rl.BurstSize},
		MaxRefs:            p.Config().Portal.AssetRefs.Resolved(),
		RateLimitResolver:  rlResolver,
		OIDCEnabled:        p.BrowserSessionFlow() != nil,
		AdminRoles:         adminRoles,
		AdminRule:          isAdmin,
		Authenticator:      portalAuth,
		PromptStore:        p.PromptStore(),
		PromptRegistrar:    p,
		PromptInfoProvider: p,
	}
	// A deleted asset must not leave a table serving its file (#1327), and a
	// new version of one moves the tables that follow it (#1536).
	hooks := tablewire.HooksOf(p)
	deps.OnAssetDeleted = hooks.AssetDeleted
	deps.OnAssetRevised = hooks.AssetRevised

	// The notifier, the feedback routes and the guest path ask whether an
	// address is an external person's (#2290).
	personashare.Wire(&deps, p.PersonaRegistry(), people.Directory(p.UserStore(), p.BoundPrincipals()))

	userkeywire.Wire(&deps, p)
	peoplewire.MountSelf(&deps, p) // #2883: your addresses, where notifications go
	assetwire.Wire(&deps, p, assetwire.Shared{Claims: resourceClaimsExtractor(p), Undo: steps, Projects: mux})
	knowledgewire.Wire(&deps, p, knowledgewire.Shared{Undo: steps, Lists: mux, Claims: resourceClaimsExtractor(p)}, notify) // the Knowledge pages (#3333 to #3341)

	// Signed content URLs (#1848) are keyed off the browser-session signing
	// key, as the guest and unsubscribe links are; without it they are off.
	deps.ContentURLKey = contentURLKey(p)

	wirePortalOptionalDeps(&deps, p, steps)

	// What is waiting on the person (#2907): each feature below adds its
	// source as it is mounted, and the portal handler serves the list.
	deps.Waiting = waiting.New()

	// Who a mention and a reply reach (#2512), after the persona resolver.
	reach := feedbackwire.Wire(&deps, feedbackwire.Sources{
		Directory: p.UserStore(), Audit: p.Audit().Logger(), HasDatabase: p.DB() != nil,
		Undo: feedbackapi.Undo{Steps: steps, DB: p.DB()},
	})
	built.discussions.Portal(&deps, p, discussionwire.Shared{ // files, reactions and following (#3595, #3596), and topics (#3597)
		Reach: reach, Steps: steps, People: projectpagewire.Directory(p), Scanner: p.Config().FileScan,
		Search: p.KnowledgeRouter(), PortalBase: p.Config().Portal.PublicBaseURL,
	})
	general := notifywire.WirePortalNotifications(&deps, p, notify, mentionhttp.Audience(p.DB()), reach)
	collectionsweepwire.Wire(p, reach, deps.ShareStore) // items owners cannot open, swept (#2752)

	// Guest access path for email shares (#1001): branded denial pages plus
	// one-time view links for recipients without an account. The share store
	// is present on this path (checked at the top of this function).
	requests, _ := accessreqwire.Asking(p, notify)
	deps.ShareGuest = guestwire.Service(p, guestwire.Deps{
		Name: brandName, Notify: notify, Shares: p.PortalShareStore(), Assets: p.PortalAssetStore(), Collections: p.PortalCollectionStore(),
		DB: p.DB(), External: deps.ExternalAddress, Requests: requests,
	})

	// Authentication proves identity; the gate decides access. Every
	// authenticated portal route runs through both, so an account the IdP will
	// issue a token for but no persona claims reaches nothing. The public
	// share viewer under /portal/view/ is deliberately outside this chain —
	// Handler.ServeHTTP routes it to its own unauthenticated mux.
	// Whether a signed-in reader of a share link would actually be served the
	// portal application, which is what the share viewer asks before sending
	// one there instead of rendering the public page (#1473).
	deps.PortalAppAdmits = portalAppAdmitter(p, built.uiAvailable)

	deps.SitesRegistrar = siteportalwire.Registrar(p, deps.PersonaResolver, notify, steps) // #2559
	gate := portalAccessGate(p, deps.PersonaResolver)
	wrap := portalAuthChain(portalAuth, gate)

	handler := portal.NewHandler(deps, wrap)
	mux.Handle("/api/v1/portal/", handler)
	mux.Handle("/portal/view/", handler)
	// The reference-serving route (#1474). It is a separate mount for the same
	// reason /portal/view/ is: the portal handler routes both to muxes of their
	// own that take no session, and neither path is under /api/v1/portal/.
	//
	// Without it the pattern that matches is mountPortalUI's "/portal/", so
	// every reference URL the rewrite writes into served content is answered
	// by the SPA's index.html with 200 and text/html -- an image element gets
	// a document instead of a picture, and the file never reaches the reader.
	// It is registered from the assetrefs constant so the mount and the URL
	// the rewrite emits cannot drift apart.
	mux.Handle(assetrefs.PathPrefix, handler)
	mountPromptVersionPortalAPI(mux, p, wrap, isAdmin, steps)
	mountScriptPortalAPI(mux, p, wrap, isAdmin)
	applicationwire.Mount(mux, p, wrap, isAdmin, savegatewire.Gate(p)) // applications (#2411, #2412)
	built.webhooks.MountPortal(mux, p, wrap)                           // mailbox passwords (#3129)
	knowledge := deps.AccessChecker()
	projectwire.Mount(mux, p, projectwire.Deps{ // projects (#2892)
		Wrap: wrap, AdminWrap: adminAuthIfEnabled(p), IsAdmin: isAdmin, Author: adminEmail,
		WritesKnowledge: func(roles []string) bool { return knowledge.CanWriteKnowledge(&portal.User{Roles: roles}) },
		Portal:          func(roles []string) persona.PortalAccess { return knowledge.Portal(&portal.User{Roles: roles}) },
		Steps:           steps, Assigned: built.assigned,
	})
	// The operation browser a caller reads before composing a gateway call
	// (#1478), and the pages of operations, which can send one (#3425).
	apis := apiwire.Pages(p)
	apiwire.Mount(mux, wrap, apiwire.Deps{
		Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(),
		Resolver: deps.PersonaResolver, IsAdmin: isAdmin, Stored: platform.StoredConnections(p),
		Pages: apis, AdminWrap: adminAuthIfEnabled(p),
	})
	mountMentionAPI(mux, p, wrap, isAdmin, reach)
	steps.Mount(mux, undo.Portal{
		SignedIn: portal.RequirePortalAuth(portalAuth), Gate: gate.Require, Who: portalEmail,
		Record: adminchange.Trail{Audit: p.Audit().Logger()}.Undone(portalPerson(deps.PersonaResolver)),
	})
	built.desk.MountDevices(mux, wrap, adminAuthIfEnabled(p), adminEmail) // a person's computers with the desktop app (#3720)
	livewire.Mount(mux, p, built.live, livewire.Deps{                     // live updates and desktop alerts (#3601, #3752)
		Wrap: wrap, Notify: notify, Reach: reach, Device: p.BrowserSessionAuth().DeviceName, Chat: built.chats.MayHear,
	})
	homelayout.Mount(mux, p.DB(), wrap, portalEmail)                                          // how a person arranged Home (#3650)
	listviews.Mount(mux, p.DB(), wrap, portalEmail)                                           // a person's own views of the lists (#3584)
	changesethttp.Mount(mux, wrap, changesethttp.KnowledgeHandler(p), changesethttp.Audience{ // #2337
		Shown: knowledgewire.ShownChanges(&deps, p), Resolver: deps.PersonaResolver, IsAdmin: isAdmin,
	})
	insightpageshttp.Mount(mux, p, adminAuthIfEnabled(p)) // #3042
	accessreqwire.Mount(mux, p, accessreqwire.Deps{
		Wrap: wrap, IsAdmin: isAdmin, Notify: notify, AdminWrap: adminAuthIfEnabled(p), Author: adminEmail, Waiting: deps.Waiting, Holder: built.holders,
		SignedIn: portal.RequirePortalAuth(portalAuth), Steps: steps,
		Portal: func(u *portal.User) (persona.PortalAccess, bool) {
			return knowledge.Portal(u), deps.PersonaResolver(u.Roles) != nil
		},
	})
	homewire.Mount(mux, p, homewire.Deps{ // Home, Inbox and Activity (#3305 to #3314)
		Wrap: wrap, AdminWrap: adminAuthIfEnabled(p), Steps: steps, Notify: notify, Promoter: deps.CallPromoter,
		Threads: p.PortalThreadStore(), Discussion: deps.Discussion, Reach: reach, Waiting: deps.Waiting, APIs: apis,
	})
	built.discussions.Mount(mux, wrap)
	built.chats.Mount(mux, p, chatwire.Deps{ // chats (#3602, #3603)
		Wrap: wrap, Notify: notify, Discussion: built.discussions.Service(), Live: built.live, Search: p.KnowledgeRouter(),
		Portal: func(roles []string) persona.PortalAccess { return knowledge.Portal(&portal.User{Roles: roles}) },
	})
	generalfeedbackwire.Mount(mux, general, wrap, adminAuthIfEnabled(p), adminEmail)
	// What agents report the platform could not do for them (#2820): bound to
	// manage_feedback action=report, its settings and posts in the admin API.
	platformFeedback := platformfeedbackwire.Service(p, notify)
	platformfeedbackwire.Bind(p, platformFeedback)
	platformfeedbackwire.Mount(mux, platformFeedback, adminAuthIfEnabled(p), adminEmail)
	// A form's preview and the Approvals queue its public use is approved
	// through (#2494, #2437).
	formpublishwire.Mount(mux, p, formpublishwire.Deps{Wrap: wrap, IsAdmin: isAdmin, Notify: notify, Waiting: deps.Waiting, Holder: built.holders})
	built.holders.Register(mux, wrap) // whose a waiting request is by hand (#3710)
	platform.SessionNotices(p).SetWaiting(holderwire.Briefing(deps.Waiting, knowledge.Portal, p.Config().Portal.PublicBaseURL))
	// Table registration serves both the portal's assets and the managed
	// resources API, so it is mounted once here rather than beside each.
	tablewire.Mount(mux, p, wrap, isAdmin, deps.PersonaResolver)
	tablewire.BindTool(p)
	slog.Info("Portal API enabled on /api/v1/portal/ (persona required)")
	return nil
}

// undoSteps is the one keeper of changes that can be taken back.
func undoSteps(p *platform.Platform) *undo.Steps {
	if p == nil {
		return undo.New(nil)
	}
	return undo.New(p.DB())
}

// portalPerson is the id and the persona of who asks a portal route.
func portalPerson(resolve portal.PersonaResolver) func(context.Context) (id, personaName string) {
	return func(ctx context.Context) (id, personaName string) {
		u := portal.GetUser(ctx)
		if u == nil {
			return "", ""
		}
		if info := resolve(u.Roles); info != nil {
			personaName = info.Name
		}
		return u.UserID, personaName
	}
}

// portalEmail is who asks a portal route: the address their changes are
// recorded under, or their id where they have none.
func portalEmail(r *http.Request) string {
	u := portal.GetUser(r.Context())
	if u == nil {
		return ""
	}
	return cmp.Or(u.Email, u.UserID)
}

// mountPromptVersionAdminAPI registers the admin prompt-version routes when
// the platform has a versioning store (database deployments). Called from
// mountAdminAPI; a no-DB platform early-returns.
func mountPromptVersionAdminAPI(mux *http.ServeMux, p *platform.Platform, prefix string) {
	deps, ok := promptVersionDeps(p)
	if !ok {
		return
	}
	deps.AdminEmail = adminEmail
	versionhttp.New(deps).RegisterAdmin(mux, prefix, buildAdminAuth(p))
	attachhttp.New(promptAttachmentDeps(p, adminAttachmentIdentity(p.PersonaRegistry(), p.Config().Admin.Persona))).
		Register(mux, prefix, buildAdminAuth(p))
}

// mountScriptAdminAPI registers the managed-script review routes when the
// deployment has a database to keep scripts in. Called from mountAdminAPI.
//
// The store is built here, over the pool the platform already holds, rather
// than reached through a facade accessor: this is a composition root, the
// script store is stateless over that pool, and the alternative would put a
// pass-through accessor on a package that is at its size budget.
func mountScriptAdminAPI(mux *http.ServeMux, p *platform.Platform, prefix string) {
	deps, ok := scriptDeps(p)
	if !ok {
		return
	}
	deps.AdminEmail = adminEmail
	scripts := scripthttp.New(deps)
	scripts.RegisterAdmin(mux, prefix, buildAdminAuth(p))
	automationwire.Admin(mux, prefix, buildAdminAuth(p), p)
	// A version drawn as a diagram (#1906), read through the same lookup.
	flowhttp.ForAdmin(scripts, deps).RegisterAdmin(mux, prefix, buildAdminAuth(p))
	// Integrations: the script each operation calls (#2659).
	integrationwire.Mount(mux, p, func() func(http.Handler) http.Handler { return buildAdminAuth(p) })
}

// mountScriptPortalAPI registers the portal script routes: the scripts a caller
// may see, one script's contract, and — for the scripts they own — its
// versions, its run history, and its cadence. Called from mountPortalAPI with
// the portal's assembled auth middleware and admin roles.
//
// The portal surface exists because a script's owner is frequently not an
// administrator, and every other script route is admin-only. What it mutates is
// the cadence and the source (#1307), and neither grants anything: a cadence
// carries no authority, and an edit to an approved script becomes a draft for
// review. Approval stays on the admin surface.
func mountScriptPortalAPI(mux *http.ServeMux, p *platform.Platform, portalWrap func(http.Handler) http.Handler, isAdmin func([]string) bool) {
	deps, ok := scriptDeps(p)
	if !ok {
		return
	}
	// Mirror the sibling persona wiring's nil guard (a nil registry would
	// otherwise panic per-request inside the resolver closure).
	var resolver portal.PersonaResolver
	if pr := p.PersonaRegistry(); pr != nil {
		resolver = buildPersonaResolver(pr, p.ToolkitRegistry())
	}
	deps.PortalUser = scripthttp.PortalIdentityOf(isAdmin, resolver)
	// Who other than the owner may run a script (#1846). Portal-only: the
	// admin surface is every script's already.
	deps.Grants = scriptgrant.NewPostgres(p.DB())
	// A signed link to each output the caller's runs wrote (#1848).
	deps.ContentURL = contenturl.Minter(contentURLKey(p), p.Config().Portal.PublicBaseURL)
	// The owner's exercise loop (#1361, #1363, #1364): the connections a
	// parameter may name, and the runner a dry run of an edit executes on. The
	// runner is built over the assembled MCP server, so a draft's platform
	// calls cross the same middleware chain an agent's calls cross.
	lister := connreach.New(connreach.Deps{
		Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p),
	})
	deps.Connections = scriptConnectionEnumerator(lister)
	deps.Drafts = savegatewire.Drafts(p, deps.Gate)
	// A persona without Automations is refused by the persona gate, which
	// decides every portal area from one route table (#2225).
	wrap := portalWrap
	scripts := automationwire.Portal(mux, wrap, p, deps)
	// A version drawn as a diagram (#1906) and a run drawn on it (#1907).
	flowhttp.ForPortal(scripts, deps, p.Audit().Reader(), thumbwire.ScriptTiles(p)).RegisterPortal(mux, wrap)
	// What a run posted to notification channels (#1723).
	postshttp.ForPortal(scripts, deps, notifywire.RunPosts(p)).Register(mux, wrap)
	// A form's stored submissions and their export (#2180), the owner's.
	submissionshttp.ForPortal(scripts, deps, formwire.Submissions(p)).Register(mux, wrap)
	// The webhook source it runs for (#2332), and how its event runs stand.
	eventshttp.ForPortal(scripts, eventshttp.ConfigFor(p.DB(), p.Config().Scripts.Events.MaxQueued)).Register(mux, wrap)
	// Renaming it (#2875), the owner's and an administrator's.
	renamehttp.ForPortal(scriptwiring.ScriptRenamer(p.DB(), p.Endpoints(), p.Audit().Logger(), nil), scripts, deps.PortalUser).Register(mux, wrap)
	// The templates an API catalog's vendor publishes, and a script's vendor libraries (#2880).
	apiknowledgewire.For(p, nil).MountPortal(mux, wrap)
}

// scriptDeps assembles the surface-independent script handler dependencies,
// reporting ok=false when the deployment has nowhere to keep scripts.
//
// The store is built here, over the pool the platform already holds, rather
// than reached through a facade accessor: this is a composition root, the
// script store is stateless over that pool, and the alternative would put a
// pass-through accessor on a package that is at its size budget.
func scriptDeps(p *platform.Platform) (scripthttp.Deps, bool) {
	if p.DB() == nil {
		return scripthttp.Deps{}, false
	}
	store := scriptstore.New(p.DB())
	deps := scripthttp.Deps{
		Scripts:    store,
		Versions:   store,
		Schedules:  store,
		Runs:       store,
		Looked:     runlooked.New(p.DB(), store, store),
		DryRuns:    store,
		Contracts:  store,
		LatestRuns: store,
		States:     store,
		// The same declared set the run worker and the tool arm resolve
		// against, so all three answer one question about a destination.
		Destinations: p.Config().Scripts.ScriptDestinations(),
		// Everything the script has written, across every run (#1569), read
		// from the producer relation rather than walked out of run history.
		Produced: producedview.New(
			producedby.NewPostgres(p.DB()), p.PortalAssetStore(), p.ResourceStore(), p.PortalCollectionStore(), store),
		Gate: savegatewire.Gate(p),
		// Which connections a run's recording holds no arguments of (#3183).
		NotKeptOn: recstore.New(p.DB()).NotKeptOn,
		// What each environment of a part's application runs after a save (#3105).
		Environments: savegatewire.Environments(p),
	}
	if auditStore := p.Audit().Store(); auditStore != nil {
		deps.Audit = auditStore
	}
	// A script's handlers (#2441): its endpoints, schedules and webhook
	// sources, carried out as manage_script's handler commands are.
	deps.Handlers = savegatewire.Handlers(p)
	deps.CallTester = savegatewire.CallTester(p)
	return deps, true
}

// mountDownloadLinks serves the files download links name (#2847) and gives
// manage_resource action=download_link its minter, nil where browser sessions
// have no signing key or the portal no public address.
func mountDownloadLinks(mux *http.ServeMux, p *platform.Platform) *resourcedownload.Service {
	s := resourcedownload.New(resourcedownload.Options{
		Master: guestwire.SigningKey(p), Base: p.Config().Portal.PublicBaseURL,
		Store: p.ResourceStore(), Objects: p.ResourceS3Client(), Bucket: p.Config().Resources.Managed.S3Bucket,
		Uses: resourcedownload.NewUses(p.DB()), ZipLinks: resourcedownload.NewZipLinks(p.DB()),
		ZipMaxBytes: resourcelimitwire.Of(p).ZipMaxBytes,
	})
	if s == nil {
		return nil
	}
	s.Mount(mux)
	for _, k := range p.ToolkitRegistry().All() {
		if d, ok := k.(interface {
			SetDownloadLinks(portaltoolkit.DownloadLinks)
		}); ok {
			d.SetDownloadLinks(s)
		}
	}
	return s
}

// contentURLKey derives the signed-content-URL key, nil where browser sessions
// have no signing key.
func contentURLKey(p *platform.Platform) []byte {
	master := guestwire.SigningKey(p)
	if master == nil {
		return nil
	}
	return shareguest.DeriveKey(master, contenturl.KeyLabel)
}

// mountPromptVersionPortalAPI registers the portal prompt-version routes.
// Called from mountPortalAPI with the portal's assembled auth middleware and
// admin roles.
func mountPromptVersionPortalAPI(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, isAdmin func([]string) bool, steps *undo.Steps) {
	deps, ok := promptVersionDeps(p)
	if !ok {
		return
	}
	// Mirror the sibling persona wiring's nil guard (a nil registry would
	// otherwise panic per-request inside the resolver closure).
	var resolver portal.PersonaResolver
	if pr := p.PersonaRegistry(); pr != nil {
		resolver = buildPersonaResolver(pr, p.ToolkitRegistry())
	}
	deps.PortalUser = portalIdentityResolver(isAdmin, resolver)
	claims := portalAttachmentIdentity(p.PersonaRegistry(), p.Config().Admin.Persona)
	if pages := promptwire.Mount(mux, p, promptwire.Deps{ // the pages of prompts (#3426 to #3429, #3451)
		Wrap: wrap, AdminWrap: adminAuthIfEnabled(p), Personas: resolver, IsAdmin: isAdmin, Steps: steps,
		Claims: claims, AdminClaims: adminAttachmentIdentity(p.PersonaRegistry(), p.Config().Admin.Persona),
	}); pages != nil {
		deps.VisibleCounts = pages.VisibleCounts
	}
	versionhttp.New(deps).RegisterPortal(mux, wrap)
	files := promptAttachmentDeps(p, claims)
	if deps.SharedPromptIDs != nil {
		files.SharedPromptIDs = deps.SharedPromptIDs
	}
	attachhttp.New(files).Register(mux, "/api/v1/portal", wrap)
}

// promptVersionDeps assembles the surface-independent handler dependencies,
// reporting ok=false when the platform has no prompt versioning (no database).
// The versioning capability is asserted from the prompt store, which the
// prompt layer's notifying wrapper preserves.
func promptVersionDeps(p *platform.Platform) (versionhttp.Deps, bool) {
	store := p.PromptStore()
	versions, _ := store.(prompt.VersionStore)
	if versions == nil {
		return versionhttp.Deps{}, false
	}
	deps := versionhttp.Deps{
		Store:       store,
		Versions:    versions,
		Registrar:   p,
		Collections: prompt.AsCollectionStore(store),
	}
	if s := p.Audit().Store(); s != nil {
		deps.Usage = s
	}
	// Prompts shared person-to-person are as visible as the caller's own, so
	// their usage joins the portal rollup (#1010).
	if ss := p.PortalShareStore(); ss != nil {
		deps.SharedPromptIDs = func(ctx context.Context, userID, email string) ([]string, error) {
			refs, err := ss.ListSharedPromptsWithUser(ctx, userID, email)
			if err != nil {
				return nil, err
			}
			ids := make([]string, 0, len(refs))
			for _, ref := range refs {
				ids = append(ids, ref.PromptID)
			}
			return ids, nil
		}
	}
	return deps, true
}

// mountResourcesAPI registers the managed resources REST API on the mux if enabled.
func mountResourcesAPI(mux *http.ServeMux, p *platform.Platform, notify *notifydelivery.Handle, discussions *discussionwire.Discussions) {
	if p == nil || p.ResourceStore() == nil {
		return
	}

	extractClaims := resourceClaimsExtractor(p)
	resourceupload.MountFrom(mux, p.ToolkitRegistry().All()) // a file PUT to an upload link (#2639)
	downloads := mountDownloadLinks(mux, p)                  // a file read through a download link (#2847)
	siteportalwire.BindExports(p, downloads)                 // a site release's zip answers a link (#3093)

	// A deleted resource must not leave a table serving its file (#1327), and
	// a revision of one moves the tables that follow it (#1536).
	hooks := tablewire.HooksOf(p)
	deps := resource.Deps{
		Store:       p.ResourceStore(),
		S3Client:    p.ResourceS3Client(),
		S3Bucket:    p.Config().Resources.Managed.S3Bucket,
		URIScheme:   p.Config().Resources.Managed.URIScheme,
		MaxVersions: p.Config().Resources.Managed.MaxVersions,
		// The upload limit in force, read for each upload (#1628, #3572).
		UploadLimit: resourcelimitwire.Of(p).MaxUploadBytes,
		OnCreate:    p.RegisterManagedResource,
		OnDelete:    p.UnregisterManagedResource,
		OnDeleteID:  hooks.ResourceDeleted,
		OnRevised:   hooks.ResourceRevised,
		// What produced each resource (#1569). Built here from the platform's
		// database, as the script store on this mux is: the store holds no
		// state of its own, so one built here is the same record the portal's
		// write funnels fill.
		Producers:   producedby.NewPostgres(p.DB()),
		IndexPolicy: p.Config().Resources.Index.Resolver(), // when the uploader does not say (#2111)
		OnSites:     siteportalwire.OnSites(p),             // the sites that make a page of it (#3253)
	}
	if bin := resourcetrash.New(p.DB(), deps.S3Client, deps.S3Bucket); bin != nil {
		deps.Trash = bin // a deleted file stays for 30 days (#3349)
	}
	if downloads != nil {
		deps.DownloadLink = func(res *resource.Resource, expires string) (string, time.Time, error) {
			link, err := downloads.Mint(context.Background(), res, expires) // a person's: to the file as it is
			return link.URL, link.ExpiresAt, err
		}
		deps.ZipLink = func(ctx context.Context, by, name string, folder resource.ScopeFilter, path string, files []*resource.Resource, whole bool, expires string) (string, time.Time, error) {
			link, err := downloads.MintZip(ctx, resourcedownload.Zip{Name: name, Folder: folder, Path: path, Files: files, By: by, Whole: whole}, expires)
			return link.URL, link.ExpiresAt, err
		}
	}
	// Content revision and version history are a capability of the store, not a
	// requirement of it: the Postgres store implements VersionStore, and a store
	// that does not leaves the revision routes answering 503 while metadata CRUD
	// keeps working (#1014).
	if vs, ok := deps.Store.(resource.VersionStore); ok {
		deps.Versions = vs
	}
	// Stored folders (#1872) are a capability of the store in the same way.
	if fs, ok := deps.Store.(resource.FolderStore); ok {
		deps.Folders = fs
	}
	if pl, ok := deps.Store.(resource.PeopleLister); ok {
		deps.People = pl
	}
	// Read audit and usage stats are gated on the audit store existing, which is
	// the same switch that gates audit everywhere else. The writes go through the
	// store directly rather than the platform's async writer: this surface serves
	// a human clicking Download, not an agent's read path, and the audit row is
	// one insert (the same choice the portal catalog surface makes).
	if store := p.Audit().Store(); store != nil {
		deps.Usage = store
		tracker, _ := deps.Store.(resource.ReadTracker) // nil when unsupported
		rec := resourceaudit.New(middleware.NewAuditStoreAdapter(store), tracker)
		deps.ReadRecorder = rec
		// The same recorder answers both trails: a move is a write to the same
		// resource, written through the same logger with the same identity
		// overlay (#1502).
		deps.MoveRecorder = rec
		deps.DeleteRecorder = rec
	}

	// Shared files (#2258): the claims carry the caller's share lookup.
	shares := resourcesharewire.New(p, notify)
	// External files (#2290): the caller's level reaches external folders.
	external := externalfiles.New(externalfiles.NewStore(p.DB()), p.PersonaRegistry().GetForRoles)
	claims := shares.Bind(external.Bind(extractClaims))
	discussions.Library(p, &deps, claims) // the files of a comment (#3595)
	handler := resource.NewHandler(deps, claims, nil)
	resourceupload.MountPortalFrom(mux, p.ToolkitRegistry().All(), claims) // the Resources page's upload links (#2844)
	shares.Register(mux, func() func(http.Handler) http.Handler { return buildAdminAuth(p) })
	external.Register(mux)
	siteportalwire.ServedAt(mux, p, claims)          // where a file answers on sites (#3568)
	siteportalwire.FolderMoves(mux, p, deps, claims) // a folder to another path or library (#3570)
	mux.Handle("/api/v1/resources/", handler)
	mux.Handle("/api/v1/resources", handler)
	slog.Info("Managed resources API enabled on /api/v1/resources")
}

// resourceClaimsExtractor authenticates a resources API request and returns
// the caller's claims narrowed to their persona's portal level.
func resourceClaimsExtractor(p *platform.Platform) func(*http.Request) (*resource.Claims, error) {
	var portalAuthOpts []portal.AuthenticatorOption
	if p.BrowserSessionAuth() != nil {
		portalAuthOpts = append(portalAuthOpts, portal.WithBrowserAuth(p.BrowserSessionAuth()))
	}
	portalAuth := portal.NewAuthenticator(p.Authenticator(), portalAuthOpts...)

	pr := p.PersonaRegistry()
	adminPersona := p.Config().Admin.Persona
	return func(r *http.Request) (*resource.Claims, error) {
		user, err := portalAuth.Authenticate(r)
		if err != nil {
			return nil, resourcelevel.SignIn(err)
		}
		if user == nil {
			return nil, errors.New("authentication required")
		}
		claims, err := buildResourceClaims(user, pr, adminPersona)
		if err != nil {
			return nil, err
		}
		// What the request changes is recorded as this person's.
		*r = *r.WithContext(savedat.ActingAs(r.Context(), user.Email))
		return resourcelevel.Apply(r.Context(), claims, pr, r.Method)
	}
}

// mountMentionAPI registers the people and mention routes with the portal's
// authentication middleware. Called from mountPortalAPI; each route registers
// only when the dependency behind it exists.
func mountMentionAPI(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, isAdmin func([]string) bool, reach mentionhttp.Reach) {
	deps := mentionhttp.Deps{
		Threads:  p.PortalThreadStore(),
		Caller:   mentionhttp.IdentityResolver(isAdmin),
		External: p.PersonaRegistry().IsExternalRoles,
		Reach:    reach,
	}
	// Assign only a live audience: a typed nil in the interface field would
	// read as wired and panic on the first lookup.
	if aud := mentionhttp.Audience(p.DB()); aud != nil {
		deps.Audience = aud
	}
	if us := p.UserStore(); us != nil {
		deps.Directory = us
		if names, ok := us.(mentionhttp.NameReader); ok {
			deps.Names = names
		}
	}
	mentionhttp.New(deps).Register(mux, wrap)
}

// personaExists reports whether a persona is one of the platform's.
func personaExists(p *platform.Platform) func(name string) bool {
	return func(name string) bool {
		reg := p.PersonaRegistry()
		if reg == nil {
			return false
		}
		_, ok := reg.Get(name)
		return ok
	}
}
