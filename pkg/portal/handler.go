package portal

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/txn2/mcp-data-platform/internal/d2render"

	"github.com/txn2/mcp-data-platform/internal/contentviewer"
	"github.com/txn2/mcp-data-platform/internal/exporttrunc"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/contenturl"
	"github.com/txn2/mcp-data-platform/internal/portal/embedhosts"
	"github.com/txn2/mcp-data-platform/internal/portal/feedbackapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/producerapi"
	"github.com/txn2/mcp-data-platform/internal/portal/reachapi"
	"github.com/txn2/mcp-data-platform/internal/portal/sharelink"
	"github.com/txn2/mcp-data-platform/internal/portal/shareview"
	"github.com/txn2/mcp-data-platform/internal/portal/viewerlimit"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/sourcecheck"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// Common error messages, path value keys, and query parameter names.
const (
	errAuthRequired        = "authentication required"
	errOwnAddressRequired  = "a user identity with an email address is required to read your own records"
	errSearchScopeRequired = "a user identity (email) is required to scope search results"
	errAssetNotFound       = "asset not found"
	errAssetDeleted        = "asset has been deleted"
	errStorageNotReady     = "content storage not configured"
	errAccessDenied        = "access denied"
	// logKeyError is the structured-logging key for an error value.
	logKeyError       = "error"
	pathKeyID         = "id"
	paramLimit        = "limit"
	paramOffset       = "offset"
	paramSort         = "sort"
	paramDir          = "dir"
	paramQuery        = "q"
	headerContentType = "Content-Type"
)

// DefaultNoticeText is the notice shown on public shares when no custom text is
// provided. Exported so out-of-package share creators (e.g. the export adapters)
// apply the same default rather than re-declaring the literal.
const DefaultNoticeText = portaldomain.DefaultNoticeText

// defaultNoticeText is the internal alias retained for existing references.
const defaultNoticeText = DefaultNoticeText

// AuditMetrics provides aggregate audit metrics scoped to individual users.
type AuditMetrics interface {
	Timeseries(ctx context.Context, filter audit.TimeseriesFilter) ([]audit.TimeseriesBucket, error)
	Breakdown(ctx context.Context, filter audit.BreakdownFilter) ([]audit.BreakdownEntry, error)
	Overview(ctx context.Context, filter audit.MetricsFilter) (*audit.Overview, error)
}

// InsightReader provides read-only access to user insights.
type InsightReader interface {
	List(ctx context.Context, filter knowledge.InsightFilter) ([]knowledge.Insight, int, error)
	Stats(ctx context.Context, filter knowledge.InsightFilter) (*knowledge.InsightStats, error)
	// Get returns a single insight by id, used to surface a knowledge page's
	// source-insight lineage (#678). A drained or deleted insight returns an error.
	Get(ctx context.Context, id string) (*knowledge.Insight, error)
}

// MemoryReader provides read-only access to user memory records. The
// search methods back the portal's per-user "my knowledge" search: both
// queries are scoped to the caller via CreatedBy server-side, so a user
// can never search another user's records.
type MemoryReader interface {
	List(ctx context.Context, filter memory.Filter) ([]memory.Record, int, error)
	HybridSearch(ctx context.Context, q memory.HybridQuery) ([]memory.ScoredRecord, error)
	LexicalSearch(ctx context.Context, q memory.LexicalQuery) ([]memory.ScoredRecord, error)
}

// InsightSearcher is the optional relevance-search capability of the insight
// store, declared canonically in the knowledge package next to its query and
// result types. The knowledge-search route (and the recall_insight tool) are
// registered only when the wired InsightStore satisfies it; the memory-backed
// adapter does, the legacy separate-table store does not.
type InsightSearcher = knowledge.InsightSearcher

// PersonaInfo holds resolved persona details for the current user.
type PersonaInfo struct {
	Name  string
	Tools []string // resolved tool names from Allow/Deny patterns
	// Portal is the persona's portal permissions, every area resolved
	// (#2225). An administrator's are FullPortalAccess whatever this says;
	// read a user's through the access checker's Portal.
	Portal persona.PortalAccess
	// SharingDenied is the persona withholding sharing (#2241): no Share
	// action, and every share-creating route refuses. The zero value shares.
	SharingDenied bool
	// ReachesCatalogRef reports whether the persona may reach the connection a
	// platform catalog reference names: a dataset, a column, a schema document
	// (#1918). A reference naming no connection is reachable. Nil reaches every
	// reference.
	ReachesCatalogRef func(reference string) bool
}

// portalOf is the persona's portal permissions with every area resolved: an
// area Portal leaves unset reads from Tools. A nil info resolves every area
// with no tool.
func portalOf(i *PersonaInfo) persona.PortalAccess {
	if i == nil {
		return persona.PortalAccess{}.Resolve(nil)
	}
	return i.Portal.Resolve(i.Tools)
}

// PersonaResolver resolves a user's roles to their persona info.
type PersonaResolver func(roles []string) *PersonaInfo

// HasCatalogAccess reports whether a user may read the platform catalog: their
// portal permissions give the catalog the read level or above (#2225), which a
// persona with no catalog setting resolves from fetch, the tool that reads it
// over MCP; an admin always may. It is the one rule behind the catalog reads
// the portal serves outside the catalog routes, the knowledge-page reference
// labels (#1159).
func HasCatalogAccess(user *User, resolver PersonaResolver, isAdmin func(*User) bool) bool {
	if user == nil {
		return false
	}
	if isAdmin(user) {
		return true
	}
	if resolver != nil {
		if info := resolver(user.Roles); info != nil {
			return persona.AtLeast(portalOf(info).Catalog, persona.PortalRead)
		}
	}
	return false
}

// Deps holds dependencies for the portal handler.
type Deps struct {
	AssetStore         AssetStore
	ShareStore         ShareStore
	VersionStore       VersionStore
	CollectionStore    CollectionStore
	ThreadStore        ThreadStore
	KnowledgePageStore knowledgepage.Store
	// RestoreBuiltinPages un-hides the operator-hidden built-in knowledge pages
	// and reconciles them to the running release, returning how many came back
	// (#1390). Wired by the composition root (the reconcile lives in an
	// internal seam this package cannot import); nil leaves the route
	// unregistered.
	RestoreBuiltinPages func(ctx context.Context) (int, error)
	// KnowledgePageDedupThreshold is the create-time duplicate-gate threshold (#705)
	// the REST create path shares with the MCP apply path. 0 disables the gate. The
	// platform resolves it (default/disabled) before wiring; the handler treats it as
	// final.
	KnowledgePageDedupThreshold float64
	S3Client                    S3Client
	S3Bucket                    string
	// S3Prefix is portal.s3_prefix, the prefix every asset object this
	// handler writes is stored under (#1903). An object written under an
	// earlier layout keeps the key its row recorded.
	S3Prefix      string
	PublicBaseURL string
	// ContentURLKey signs the expiring content URLs an asset's reader mints
	// (#1848). Empty leaves both routes unmounted.
	ContentURLKey []byte
	RateLimit     RateLimitConfig
	// MaxRefs is the per-asset reference cap, the value
	// portal.asset_refs.max resolved to (#2021). The reference route's rate
	// limit scales with it and the reference panel reports it; zero selects
	// the default.
	MaxRefs int
	// RateLimitResolver attributes the client IP for the public viewer's
	// rate limiter with trusted-proxy awareness (#904). nil yields the safe
	// trust-none default (direct peer address; X-Forwarded-For ignored), so an
	// attacker cannot mint unlimited per-IP buckets with a spoofed header.
	RateLimitResolver *ratelimit.Resolver
	OIDCEnabled       bool
	AdminRoles        []string // roles that grant admin access in the portal, read when AdminRule is nil
	// AdminRule is the platform's one administrator rule (#2228): the persona
	// a user's roles resolve to is the admin persona. Nil falls back to
	// AdminRoles.
	AdminRule          func(roles []string) bool
	PromptStore        PromptStore
	PromptRegistrar    PromptRegistrar
	PromptInfoProvider PromptInfoProvider
	AuditMetrics       AuditMetrics
	// SessionViewer reads sessions off the audit log. The portal serves it
	// scoped to the caller: the same read model the operator surface uses,
	// narrowed to the sessions the reader ran themselves. nil (no database)
	// leaves the routes unregistered.
	SessionViewer SessionViewer
	// AuditEvents reads one of the caller's own calls in full: the drill-down
	// behind a session timeline row, which carries neither the parameters nor
	// the error text. nil leaves that route unregistered.
	AuditEvents AuditEvents
	// CallCatalog is the record of the data-access calls the caller made
	// (#1321), served scoped to them. nil (no database) leaves the routes
	// unregistered.
	CallCatalog CallCatalog
	// CallPromoter publishes a record its owner chose to publish. nil leaves
	// the promote and reject actions unregistered.
	CallPromoter      *CallPromoter
	InsightStore      InsightReader
	ChangesetReader   ChangesetReader
	MemoryStore       MemoryReader
	MemoryWriter      MemoryWriter
	EmbeddingProvider embedding.Provider
	PersonaResolver   PersonaResolver
	// PortalAppAdmits reports whether a signed-in caller holding these roles
	// would be served the portal application at /portal/ — the SPA is mounted
	// in this build, and the shell's own gate admits the account. The public
	// share viewer asks before sending a signed-in reader there instead of
	// rendering the public page (#1473).
	//
	// Supplied by the composition root, the only place that knows both facts.
	// nil means no portal application is served for this handler, and no share
	// is ever redirected.
	PortalAppAdmits func(roles []string) bool
	// SearchRouter backs GET /api/v1/portal/search, the REST surface over the
	// unified knowledge federation. nil disables the endpoint (no searchable
	// source configured).
	SearchRouter SearchRouter
	// CatalogRegistrar, when set, registers the portal catalog routes (#1921)
	// onto the portal mux. It is provided by the composition root
	// (internal/httpserver/catalogapi) so the feature lives in its own package;
	// nil leaves the /api/v1/portal/catalog/* routes unregistered.
	CatalogRegistrar func(*http.ServeMux)
	// SitesRegistrar, when set, registers the Sites section's routes (#2559).
	SitesRegistrar func(*http.ServeMux)
	// OnAssetDeleted, when set, is called after an asset is deleted so the
	// tables registered over its file are dropped (#1327). A delete is soft
	// and leaves the object in place, so a table still pointing at it would
	// keep serving rows out of a schema the owner can no longer see. Nil on a
	// deployment that cannot register tables.
	OnAssetDeleted func(context.Context, string)
	// OnAssetRevised, when set, is called after a new version of an asset's
	// content is written -- an edit or a revert -- so the tables registered
	// over its file follow it (#1536). It returns what happened to each table,
	// which the response carries: a following table now reads the new version,
	// a pinned one is behind it. The write is never failed by it. Nil on a
	// deployment that cannot register tables.
	OnAssetRevised func(ctx context.Context, id string, version int) []string
	// CatalogLabeler names the catalog definitions a knowledge page references
	// (#1159), so a citation to a glossary term, a tag, or a domain renders as
	// its display name instead of the generated key inside its reference. It is
	// provided by the same wiring as CatalogRegistrar; nil (no database) falls
	// back to the name derivable from the reference itself.
	CatalogLabeler CatalogLabeler
	// MentionResolver filters the @-mentions written in a thread comment to
	// the people who can open the thread's target (#627). nil disables
	// mentions (no database): tokens stay ordinary text and notify nobody.
	MentionResolver MentionResolver
	// AuditLogger records a feedback message edited or deleted (#2514).
	AuditLogger middleware.AuditLogger
	// FeedbackUndo brings back a deleted thread or message (#3307).
	FeedbackUndo feedbackapi.Undo
	// Discussion is the files and reactions of messages, and what a project's
	// page makes of the caller (#3595, #3596). nil has neither.
	Discussion threads.Discussion
	// Topics is the Discussions of projects (#3597). nil serves none.
	Topics feedbackapi.Topics
	// Authenticator resolves a logged-in user from a public (unauthenticated)
	// request, for the shared links. Optional; nil reads everyone as anonymous.
	Authenticator *Authenticator

	// Notifier receives share and thread trigger events (issue #631). nil
	// disables email notifications; implementations log their own failures
	// and never fail the originating request.
	Notifier Notifier
	// ShareGuest is the guest access path for email shares (#1001): branded
	// denial pages, one-time view links, and guest sessions. nil keeps the
	// pre-#1001 plain-text denials and registers no guest routes.
	ShareGuest *shareguest.Service
	// ExternalAddress reports whether an address has an external account
	// (#2092): such a person is never mentioned in an internal thread (#2227).
	// nil treats no address as one.
	ExternalAddress func(ctx context.Context, email string) bool
	// GeneralFeedbackPeople is who the General feedback list reaches now
	// (#2603); they change a General thread's status (#2908).
	GeneralFeedbackPeople func(ctx context.Context) []string
	// Personas lists every persona a share can be addressed to (#2089); nil
	// offers none.
	Personas func() []SharePersona
	// EditorSharing is whether an asset's editors may share it (#2940), and
	// KnownPerson finds a person and their personas (#2947).
	EditorSharing assetshare.Settings
	KnownPerson   func(ctx context.Context, userID, email string) (*User, string)
	// PersonaMembers lists the addresses of the people whose roles resolve to
	// a persona, whom a share addressed to it notifies (#2089).
	PersonaMembers func(ctx context.Context, persona string) []string
	// PersonaMemberCounts is how many people each persona reaches, counted
	// as PersonaMembers lists them, in one read of the directory (#2291).
	PersonaMemberCounts func(ctx context.Context) map[string]int
	// HasAccount reports whether the directory holds an address; one it does
	// not is a guest, who can only view (#2291). nil treats every address as
	// one.
	HasAccount func(ctx context.Context, email string) bool
	// NotificationRegistrar, when set, registers the self-scoped
	// notification-preference REST routes onto the portal's authenticated
	// mux (the CatalogRegistrar pattern): the feature lives with the
	// notification substrate, not in this package. nil leaves the
	// /api/v1/portal/notification-prefs routes unregistered.
	NotificationRegistrar func(*http.ServeMux)
	// APIKeyRegistrar, when set, registers the self-scoped API key routes a
	// person manages their own keys through (#1759) onto the portal's
	// authenticated mux, the same way NotificationRegistrar does: the feature
	// lives with the key substrate, not in this package. nil leaves the
	// /api/v1/portal/api-keys routes unregistered, which is what a deployment
	// with no key store should do.
	APIKeyRegistrar func(*http.ServeMux)
	// Mounts register the asset organization seams under internal/portal
	// (#2511) onto the authenticated mux with this handler's authorization
	// core, so each decides access with the rule every portal route uses.
	Mounts []func(*http.ServeMux, *access.Checker)
	// Waiting is the Inbox's Waiting on you (#2907); nil serves none.
	Waiting *waiting.Service

	// ContentRefs records the managed resources an asset's content
	// references (#1474). Every content read this handler serves rewrites the
	// declared mcp:// URIs into the serving URL below; nil (no database, or no
	// managed-resource layer) leaves content served exactly as stored, which
	// is what an asset with no references gets anyway.
	//
	// Its type is not aliased into this package's namespace, unlike the store
	// contracts around it: pkg/portal sits exactly at the exported-surface
	// budget, and this is an implementation package rather than a supported
	// import surface (docs/library/stability.md), so the composition root
	// names the internal type directly.
	ContentRefs assetrefs.Store
	// FormViewerKey signs the viewer token an asset embedding an
	// authenticated form is served with for a signed-in reader
	// (epform.ViewerKey, #2177); nil writes none.
	FormViewerKey []byte
	// ResourceReader and ResourceBlobs read a referenced resource's metadata
	// and its bytes. They are the managed-resource layer's store and object
	// client, not the portal's: a reference points at a resource, which lives
	// in its own bucket. Either nil leaves the serving route unregistered.
	ResourceReader assetrefs.Resources
	ResourceBlobs  assetrefs.BlobReader
	// ResourceS3Bucket is the bucket managed-resource blobs live in.
	ResourceS3Bucket string
	// ResourceMaxUploadBytes is the deployment's resource upload ceiling,
	// reported to the browser on /me so the upload dialog states this
	// deployment's own number rather than a second copy of the default
	// compiled into the page (#1628). Non-positive is reported as
	// resource.MaxUploadBytes, the same value the write routes apply.
	ResourceMaxUploadBytes int64
	ResourceUploadLimit    func(ctx context.Context) int64    // the limit in force where one can be saved over it (#3572); nil is ResourceMaxUploadBytes
	EmbedHosts             func(ctx context.Context) []string // hosts an HTML asset may embed (#2069); nil serves the default

	// Producers is the record of what wrote each asset and each managed
	// resource (#1569), read by the producer routes from the target end. Nil
	// (no database) leaves those routes unregistered. Its type is named
	// directly for the reason ContentRefs's is.
	Producers producedby.Store
	// ScriptNames resolves a script producer to the name it carries now, and
	// so to whether it still exists at all. Nil reports every script producer
	// as existing.
	ScriptNames producerapi.ScriptNames
	// ScriptRefs looks up a managed script a knowledge page cites (#1855): the
	// name it is shown by. ok is false when no such script exists; err is a
	// lookup that failed, which withholds the citation rather than showing it
	// as deleted. Nil resolves every script citation as unavailable.
	ScriptRefs func(ctx context.Context, id string) (label string, ok bool, err error)
}

// Handler provides portal REST API endpoints.
type Handler struct {
	mux         *http.ServeMux
	publicMux   *http.ServeMux
	authedMux   http.Handler
	deps        Deps
	rateLimiter *viewerlimit.RateLimiter
	access      *access.Checker
	reach       *reachapi.Handler
	// viewerAssets serves the share viewer's code-split chunks. See ServeHTTP
	// for why it is dispatched by prefix rather than registered on publicMux.
	viewerAssets http.Handler
	// refMux serves the asset resource references (#1474). It is its own mux
	// for the reason the public mux is: the route takes no session, and
	// mounting it beside the authenticated routes would mean carving an
	// exception out of the chain every other route depends on. nil on a
	// deployment with no managed-resource layer, which serves the prefix as an
	// unknown path.
	refMux *http.ServeMux
	// refLimiter bounds the reference route. It is separate from rateLimiter
	// because the two count different things: the viewer limiter is sized in
	// page views, and one page view legitimately fetches up to
	// MaxAssetRefs references at once, which that bucket would answer
	// 429 and blank every image on the page.
	refLimiter *viewerlimit.RateLimiter
	// contentLimiter bounds the public content route, which one page view now
	// calls many times: a viewer that reads its file by byte range issues one
	// request per range (#1833), and the viewer bucket, sized in page views,
	// would answer the eleventh 429 and leave the file half read.
	contentLimiter *viewerlimit.RateLimiter
}

// NewHandler creates a new portal API handler.
func NewHandler(deps Deps, authMiddle func(http.Handler) http.Handler) *Handler {
	h := &Handler{
		mux:         http.NewServeMux(),
		publicMux:   http.NewServeMux(),
		deps:        deps,
		rateLimiter: viewerlimit.New(deps.RateLimit, deps.RateLimitResolver, httpobs.LimiterPortalViewer),
		access:      deps.AccessChecker(),
	}
	h.reach = reachapi.New(reachapi.Config{
		Assets: deps.AssetStore, Collections: deps.CollectionStore, Shares: deps.ShareStore, Access: h.access,
		Versions: deps.VersionStore, Embed: h.embedSearchQuery,
	})
	h.viewerAssets = contentviewer.Handler()
	h.refLimiter = viewerlimit.New(refRateLimit(deps.RateLimit, deps.MaxRefs), deps.RateLimitResolver, httpobs.LimiterPortalRefs)
	h.contentLimiter = viewerlimit.New(contentRateLimit(deps.RateLimit), deps.RateLimitResolver, httpobs.LimiterPortalContent)
	h.registerRoutes()

	// Wrap the authenticated mux once at startup, not on every request. The
	// auth layer clones the request before h.mux matches, so the route
	// template is resolved on h.mux first (#1889).
	if authMiddle != nil {
		h.authedMux = httpobs.Routed(h.mux, authMiddle)
	} else {
		h.authedMux = h.mux
	}

	return h
}

// AccessChecker builds the portal's authorization core from the wired
// dependencies. This package, the seams under internal/portal and what judges
// a person outside a request (a notification, #2907) all ask it, so a check
// cannot come to mean two different things in two places.
func (deps Deps) AccessChecker() *access.Checker {
	cfg := access.Config{
		Assets:      deps.AssetStore,
		Collections: deps.CollectionStore,
		Shares:      deps.ShareStore,
		Prompts:     deps.PromptStore,
		AdminRoles:  deps.AdminRoles,
		AdminRule:   deps.AdminRule,
	}
	if deps.PersonaResolver != nil {
		cfg.PortalPermissions = func(roles []string) persona.PortalAccess {
			return portalOf(deps.PersonaResolver(roles))
		}
		cfg.PersonaTools = func(roles []string) []string {
			if info := deps.PersonaResolver(roles); info != nil {
				return info.Tools
			}
			return nil
		}
	}
	return access.New(cfg)
}

// registerTopics serves the Discussions of projects (#3597), which write what is
// said in them with feedback.
func (h *Handler) registerTopics(feedback *feedbackapi.Handler) {
	if h.deps.Topics != nil {
		h.deps.Topics.Register(h.mux, feedback)
	}
}

// feedbackConfig projects the portal's dependencies onto the feedback seam's
// narrower contract. The authorization core is passed rather than rebuilt, so
// the seam and the routes that stayed here answer permission questions through
// one checker.
func (h *Handler) feedbackConfig() feedbackapi.Config {
	cfg := feedbackapi.Config{
		Threads:         h.deps.ThreadStore,
		Assets:          h.deps.AssetStore,
		Collections:     h.deps.CollectionStore,
		Shares:          h.deps.ShareStore,
		Prompts:         h.deps.PromptStore,
		KnowledgePages:  h.deps.KnowledgePageStore,
		Changesets:      h.deps.ChangesetReader,
		MemoryWriter:    h.deps.MemoryWriter,
		Mentions:        h.deps.MentionResolver,
		Notifier:        h.deps.Notifier,
		Access:          h.access,
		ExternalAddress: h.deps.ExternalAddress,
		GeneralPeople:   h.deps.GeneralFeedbackPeople,
		Audit:           h.deps.AuditLogger,
		Undo:            h.deps.FeedbackUndo,
		Discussion:      h.deps.Discussion,
	}
	if h.deps.PersonaResolver != nil {
		cfg.PersonaName = func(roles []string) string {
			if info := h.deps.PersonaResolver(roles); info != nil {
				return info.Name
			}
			return ""
		}
	}
	return cfg
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The share viewer's own chunks. This is checked ahead of the share
	// routes rather than registered alongside them because every share route
	// puts the token in this position, and a pattern with a literal there
	// overlaps all of them without being more specific — which ServeMux
	// rejects outright. A share token is hex (portaldomain.GenerateShareToken),
	// so no token can ever reach this prefix.
	//
	// It is outside both the share access gate and the rate limiter. The gate
	// has nothing to gate on: no token is in the path, no share is looked up,
	// and the bytes are identical for every viewer, so gating would leave every
	// public share page blank. The limiter is wrong here for a different
	// reason — it is sized for share page loads (60/min, burst 10), and one
	// cold view of a markdown document with a diagram in it legitimately
	// fetches around thirty chunks at once, which that bucket would answer 429
	// and blank the page. Nothing here justifies the bucket either: a request
	// costs a map lookup and a read from memory, the names are content hashes
	// with nothing to enumerate, and the responses are immutable-cached so a
	// returning viewer fetches none of them. This matches how the portal's own
	// SPA bundle is already served.
	if strings.HasPrefix(r.URL.Path, contentviewer.AssetPathPrefix) {
		h.viewerAssets.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/portal/view/") || strings.HasPrefix(r.URL.Path, contenturl.Path) {
		h.publicMux.ServeHTTP(w, r)
		return
	}
	// The reference prefix is claimed whether or not this deployment can serve
	// references. With no managed-resource layer there is nothing to serve, and
	// the answer is that the URL names nothing; letting it fall through to the
	// authenticated mux below would answer a reader inside a sandboxed frame
	// with "authentication required" for a path that takes no session by
	// design.
	if strings.HasPrefix(r.URL.Path, assetrefs.PathPrefix) {
		if h.refMux == nil {
			http.NotFound(w, r)
			return
		}
		h.refMux.ServeHTTP(w, r)
		return
	}
	h.authedMux.ServeHTTP(w, r)
}

func (h *Handler) registerRoutes() {
	// Authenticated routes
	h.mux.HandleFunc("GET /api/v1/portal/me", h.getMe)
	// Self-scoped notification preferences (#631), registered by the
	// notification substrate onto the authenticated mux.
	if h.deps.NotificationRegistrar != nil {
		h.deps.NotificationRegistrar(h.mux)
	}
	// Self-scoped API keys (#1759), registered by the key substrate onto the
	// authenticated mux.
	if h.deps.APIKeyRegistrar != nil {
		h.deps.APIKeyRegistrar(h.mux)
	}
	for _, mount := range h.deps.Mounts {
		mount(h.mux, h.access)
	}
	h.mux.HandleFunc("GET /api/v1/portal/assets", h.listAssets)
	// Search and facets over the caller's reach (#2500); search is mounted
	// only where the wired store ranks (pgvector-backed deployments).
	h.reach.Register(h.mux)
	h.mux.HandleFunc("POST /api/v1/portal/assets", h.createAsset)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}", h.getAsset)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/provenance", h.listAssetProvenance)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/content", h.getAssetContent)
	h.mux.HandleFunc("PUT /api/v1/portal/assets/{id}/content", h.updateAssetContent)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/thumbnail", h.getThumbnail)
	h.mux.HandleFunc("DELETE /api/v1/portal/assets/{id}/thumbnail", h.clearThumbnail)
	h.mux.HandleFunc("PUT /api/v1/portal/assets/{id}", h.updateAsset)
	h.mux.HandleFunc("DELETE /api/v1/portal/assets/{id}", h.deleteAsset)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/versions", h.listVersions)
	h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/versions/{version}/content", h.getVersionContent)
	h.mux.HandleFunc("POST /api/v1/portal/assets/{id}/versions/{version}/revert", h.revertToVersion)
	h.mux.HandleFunc("POST /api/v1/portal/assets/{id}/shares", h.createShare)
	h.shares().Register(h.mux)
	h.mux.HandleFunc("DELETE /api/v1/portal/shares/{id}", h.revokeShare)
	h.mux.HandleFunc("GET /api/v1/portal/shared-with-me", h.listSharedWithMe)
	h.mux.HandleFunc("GET /api/v1/portal/share-personas", h.listSharePersonas)
	h.mux.HandleFunc("POST /api/v1/portal/assets/{id}/copy", h.copyAsset)

	// The managed resources an asset's content references, from both ends:
	// the asset's own list and the resource's "what uses this?" (#1475).
	h.registerRefAPI()

	// What produced an asset or a managed resource (#1569). The other end of
	// the same relation -- what a script has produced -- is registered beside
	// the script routes, where the authority to see a script is resolved.
	producerapi.Register(h.mux, producerapi.Config{
		Producers: h.deps.Producers,
		Assets:    h.deps.AssetStore,
		Resources: h.deps.ResourceReader,
		Access:    h.access,
		Claims:    h.resourceClaims,
		Scripts:   h.deps.ScriptNames,
	})

	// Collection routes
	if h.deps.CollectionStore != nil {
		h.mux.HandleFunc("POST /api/v1/portal/collections", h.createCollection)
		h.mux.HandleFunc("GET /api/v1/portal/collections", h.listCollections)
		h.mux.HandleFunc("GET /api/v1/portal/collections/{id}", h.getCollection)
		h.mux.HandleFunc("PUT /api/v1/portal/collections/{id}", h.updateCollection)
		h.mux.HandleFunc("DELETE /api/v1/portal/collections/{id}", h.deleteCollection)
		h.mux.HandleFunc("PUT /api/v1/portal/collections/{id}/config", h.updateCollectionConfig)
		h.mux.HandleFunc("PUT /api/v1/portal/collections/{id}/sections", h.setCollectionSections)
		h.mux.HandleFunc("GET /api/v1/portal/collections/{id}/thumbnail", h.getCollectionThumbnail)
		h.mux.HandleFunc("POST /api/v1/portal/collections/{id}/shares", h.createCollectionShare)
		h.mux.HandleFunc("GET /api/v1/portal/collections/{id}/shares", h.listCollectionShares)
		h.mux.HandleFunc("GET /api/v1/portal/shared-collections", h.listSharedCollections)
		h.registerCollectionItemRoutes()
	}

	// Prompt routes
	h.registerPromptRoutes()

	// Knowledge page routes (canonical business/domain knowledge)
	h.registerKnowledgePageRoutes()

	// Unified knowledge search (one query across every source the caller can access)
	h.registerSearchRoutes()

	// The platform catalog: browse, search, read and curate (#1921). Registered
	// by the composition root via internal/httpserver/catalogapi so the feature
	// stays in its own package.
	if h.deps.CatalogRegistrar != nil {
		h.deps.CatalogRegistrar(h.mux)
	}
	if h.deps.SitesRegistrar != nil {
		h.deps.SitesRegistrar(h.mux)
	}

	// Feedback: threads, activity, worklists, sign-off, validation, and
	// capturing a thread as a reviewable insight. The family lives in
	// internal/portal/feedbackapi; this package supplies its dependencies.
	feedback := feedbackapi.New(h.feedbackConfig())
	feedback.Register(h.mux)
	feedback.RegisterInsightCapture(h.mux)
	h.deps.Waiting.Register(h.mux, feedback.WaitingSources()...)
	h.registerTopics(feedback)

	// Who is behind an asset and whom it is shared with (#2531) live in
	// internal/portal/peopleapi.
	h.registerPeopleRoutes()

	// An item's general link and a grant's permission, changed in place
	// (#2291), live in internal/portal/sharelink.
	sharelink.New(sharelink.Config{
		Shares: h.deps.ShareStore, Assets: h.deps.AssetStore, Collections: h.deps.CollectionStore,
		Prompts: h.deps.PromptStore, Access: h.access, Sharing: h.sharingAllowed,
		HasAccount: h.deps.HasAccount, PublicBaseURL: h.deps.PublicBaseURL,
	}).Register(h.mux)

	// The caller's own sessions: the individual runs behind the activity
	// dashboard's aggregates, each openable.
	h.registerSessionRoutes()
	h.registerCallRoutes()

	// Activity routes (user-scoped audit metrics)
	if h.deps.AuditMetrics != nil {
		h.mux.HandleFunc("GET /api/v1/portal/activity/overview", h.getActivityOverview)
		h.mux.HandleFunc("GET /api/v1/portal/activity/timeseries", h.getActivityTimeseries)
		h.mux.HandleFunc("GET /api/v1/portal/activity/breakdown", h.getActivityBreakdown)
	}

	// Knowledge routes (user-scoped insights)
	if h.deps.InsightStore != nil {
		h.mux.HandleFunc("GET /api/v1/portal/knowledge/insights", h.listMyInsights)
		h.mux.HandleFunc("GET /api/v1/portal/knowledge/insights/stats", h.getMyInsightStats)
		// Relevance search is registered only when the wired insight store
		// supports it (memory-backed deployments); see InsightSearcher.
		if _, ok := h.deps.InsightStore.(InsightSearcher); ok {
			h.mux.HandleFunc("GET /api/v1/portal/knowledge/insights/search", h.searchMyInsights)
		}
	}

	// Memory routes (user-scoped memory records)
	if h.deps.MemoryStore != nil {
		h.mux.HandleFunc("GET /api/v1/portal/memory/records", h.listMyMemories)
		h.mux.HandleFunc("GET /api/v1/portal/memory/records/stats", h.getMyMemoryStats)
		h.mux.HandleFunc("GET /api/v1/portal/memory/records/search", h.searchMyMemories)
	}

	// Public routes: rate limited, then gated on the share's access mode.
	// shareview.Pages.Register gates every one of its routes (#999).
	// A signed content URL carries its own authority and expiry (#1848): it is
	// rate limited like share content and takes no session.
	if h.contentURLsReady() {
		h.mux.HandleFunc("GET /api/v1/portal/assets/{id}/content-url", h.mintContentURL)
		h.publicMux.Handle("GET /api/v1/portal/content/{token}", h.contentLimiter.Middleware(http.HandlerFunc(h.serveSignedContent)))
	}
	h.sharePages().Register(h.publicMux, h.rateLimiter.Middleware, h.contentLimiter.Middleware)

	// Asset resource references (#1474): rate limited, and outside every gate,
	// because the token in the path is the authorization.
	h.registerRefRoutes()
}

// sharePages serves the shared links.
func (h *Handler) sharePages() *shareview.Pages {
	return shareview.New(shareview.Deps{
		Assets: h.deps.AssetStore, Versions: h.deps.VersionStore, Collections: h.deps.CollectionStore, Shares: h.deps.ShareStore,
		Objects: h.deps.S3Client, Bucket: h.deps.S3Bucket, Viewer: h.signedIn, FormToken: h.formToken, Persona: h.personaName, Admits: h.deps.PortalAppAdmits,
		Guest: h.deps.ShareGuest, Refs: h.serveRefs, EmbedHosts: h.embedHosts, BaseURL: h.deps.PublicBaseURL,
	})
}

// signedIn is who is signed in on a request to a page that needs no sign-in,
// nil for nobody.
func (h *Handler) signedIn(r *http.Request) *User {
	if h.deps.Authenticator == nil {
		return nil
	}
	user, err := h.deps.Authenticator.Authenticate(r)
	if err != nil {
		return nil
	}
	return user
}

// formToken is what a form on such a page carries for someone signed in by
// cookie (shareguest.Person.FormToken).
func (h *Handler) formToken(userID string) string {
	if h.deps.Authenticator == nil {
		return ""
	}
	return h.deps.Authenticator.IssueCSRF(userID)
}

// embedHosts is the embed hosts list in force (#2069).
func (h *Handler) embedHosts(r *http.Request) []string {
	return embedhosts.From(r.Context(), h.deps.EmbedHosts)
}

// serveVersionRange answers one recorded version's binary content by range,
// and reports whether it did.
func (h *Handler) serveVersionRange(w http.ResponseWriter, r *http.Request, name string, v *AssetVersion) bool {
	opts := blobserve.Options{Name: name, ContentType: v.ContentType, ModTime: v.CreatedAt}
	return shareview.ServeRanged(w, r, opts, blobserve.Object{Store: h.deps.S3Client, Bucket: v.S3Bucket, Key: v.S3Key})
}

// --- Me handler ---

// meResponse is returned by GET /api/v1/portal/me.
type meResponse struct {
	UserID string `json:"user_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Email  string `json:"email,omitempty" example:"analyst@example.com"`
	// UnverifiedEmail is the address the identity provider stated and has not
	// verified, left out otherwise. Nothing that belongs to that address, or is
	// shared with it, is open to the caller until it is verified, and email is
	// one the platform made for them.
	UnverifiedEmail string   `json:"unverified_email,omitempty" example:"analyst@example.com"`
	Roles           []string `json:"roles" example:"analyst,data_engineer"`
	IsAdmin         bool     `json:"is_admin" example:"false"`
	Persona         string   `json:"persona,omitempty" example:"analyst"`
	Tools           []string `json:"tools,omitempty" example:"trino_query,search"`
	// CSRFToken is set only for cookie sessions; the SPA echoes it in the
	// X-CSRF-Token header on mutations. API-key clients are exempt.
	CSRFToken string `json:"csrf_token,omitempty"`
	// MaxUploadBytes is the largest file the managed-resource write routes
	// accept on this deployment (#1628). The same fact for every caller, sent
	// on the payload the SPA already bootstraps from so the upload dialog can
	// state it without a second copy of the number in the page.
	MaxUploadBytes int64 `json:"max_upload_bytes" example:"104857600"`
	// Portal is what this caller may do in the portal, one setting per area
	// (#2225): their persona's, or every area for an administrator. The
	// navigation shows what it allows, and every route of an area refuses
	// what it does not.
	Portal persona.PortalAccess `json:"portal"`
	// Sharing is whether this caller may share what they own, with a person
	// or to a channel (#2241): false when their persona withholds it, always
	// true for an administrator.
	Sharing bool `json:"sharing" example:"true"`
	// EmbedHosts: hosts an HTML asset may frame and play media from (#2069), enforced in the asset frame.
	EmbedHosts []string `json:"embed_hosts" example:"https://fast.wistia.net,https://player.vimeo.com"`
	// WritePersonaFolders is the persona folders in Resources this caller
	// adds to, replaces and deletes in, by the rule the resource routes
	// authorize with (#2899): each persona they hold whose Resources level
	// gives its people the folder. An administrator writes every folder
	// whatever this says. [] for none.
	WritePersonaFolders []string `json:"write_persona_folders" example:"sales"`
}

// maxUploadBytes is the resource upload limit in force.
func (h *Handler) maxUploadBytes(ctx context.Context) int64 {
	if h.deps.ResourceUploadLimit != nil {
		return resource.NormalizeMaxUploadBytes(h.deps.ResourceUploadLimit(ctx))
	}
	return resource.NormalizeMaxUploadBytes(h.deps.ResourceMaxUploadBytes)
}

// getMe handles GET /api/v1/portal/me.
//
// @Summary      Get current user info
// @Description  Returns the authenticated user's profile including roles, persona, and available tools.
// @Tags         User
// @Produce      json
// @Success      200  {object}  meResponse
// @Failure      401  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/me [get]
func (h *Handler) getMe(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	resp := meResponse{
		UserID:  user.UserID,
		Email:   user.Email,
		Roles:   user.Roles,
		IsAdmin: h.access.IsAdmin(user),

		UnverifiedEmail: user.UnverifiedEmail,

		MaxUploadBytes: h.maxUploadBytes(r.Context()),
		Portal:         h.access.Portal(user),
		Sharing:        h.sharingAllowed(user),
		EmbedHosts:     h.embedHosts(r),
		// Filled below from the persona the caller resolves to.
		WritePersonaFolders: []string{},
	}
	// Cookie sessions carry a CSRF token the SPA echoes on mutations; API-key
	// callers are exempt. Issued here since only /me needs it.
	if user.FromCookie && h.deps.Authenticator != nil {
		resp.CSRFToken = h.deps.Authenticator.IssueCSRF(user.UserID)
	}

	if h.deps.PersonaResolver != nil {
		if info := h.deps.PersonaResolver(user.Roles); info != nil {
			resp.Persona = info.Name
			resp.Tools = info.Tools
			var claims resource.Claims
			claims.SetPersonas(persona.Names(info.Name))
			resp.WritePersonaFolders = claims.WritePersonas
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// --- Asset handlers ---

// paginatedResponse wraps paginated results.
type paginatedResponse struct {
	Data           any                     `json:"data"`
	Total          int                     `json:"total" example:"42"`
	Limit          int                     `json:"limit" example:"20"`
	Offset         int                     `json:"offset" example:"0"`
	ShareSummaries map[string]ShareSummary `json:"share_summaries,omitempty"`
	// Permissions is the caller's permission on each listed row they do not
	// own, keyed by id: viewer or editor, through a share of the row or of a
	// collection holding it (#2500).
	Permissions map[string]portaldomain.SharePermission `json:"permissions,omitempty"`
}

// listAssets handles GET /api/v1/portal/assets.
//
// @Summary      List assets
// @Description  Returns paginated assets the current user can open in the given scope: mine (owned, the default), shared (shared with them by user, address or persona, directly or through a shared collection) or all. A repeated tag requires every named tag, a repeated owner matches any named owner address, and each metadata.<key>=<value> requires that value in the asset's metadata (the metadata a script output's latest version recorded), all combined with AND. share_summaries covers the rows the caller owns; permissions gives the caller's permission on each row they do not. A row the caller only reads whose published version is older than its newest is described at the published version (#2510).
// @Tags         Assets
// @Produce      json
// @Param        scope         query  string   false  "mine, shared or all (default: mine)"  Enums(mine, shared, all)
// @Param        owner         query  []string false  "Filter by owner address; repeat it for several"  collectionFormat(multi)
// @Param        content_type  query  string   false  "Filter by content type"
// @Param        tag           query  []string false  "Filter by tag; repeat it to require every one"  collectionFormat(multi)
// @Param        metadata.key  query  string   false  "Filter by a metadata value, as metadata.<key>=<value>; several are ANDed"
// @Param        status        query  string   false  "Filter by status, or none for assets without one"  Enums(draft, published, deprecated, none)
// @Param        verified      query  boolean  false  "Only assets carrying an unexpired verification"
// @Param        starred       query  boolean  false  "Only the assets the caller starred"
// @Param        content_types      query  []string false  "Keep assets of any of these content types (#2505)"  collectionFormat(multi)
// @Param        collection         query  string   false  "Keep assets in this collection; a collection the caller cannot open matches nothing"
// @Param        created_from       query  string   false  "Created at or after (RFC 3339 or YYYY-MM-DD)"
// @Param        created_to         query  string   false  "Created before (RFC 3339 or YYYY-MM-DD)"
// @Param        updated_from       query  string   false  "Updated at or after (RFC 3339 or YYYY-MM-DD)"
// @Param        updated_to         query  string   false  "Updated before (RFC 3339 or YYYY-MM-DD)"
// @Param        source_connection  query  string   false  "Keep assets built from this connection"
// @Param        source_target      query  string   false  "Keep assets built from this table, API operation or path, or GraphQL field"
// @Param        limit         query  integer  false  "Results per page (default: 20)"
// @Param        offset        query  integer  false  "Offset for pagination (default: 0)"
// @Param        sort          query  string   false  "Sort column (default: updated_at)"  Enums(updated_at, created_at, name, size_bytes)
// @Param        dir           query  string   false  "Sort direction (default: desc)"     Enums(asc, desc)
// @Success      200  {object}  reachapi.AssetPage
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets [get]
func (h *Handler) listAssets(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	// The caller's reach, never an empty owner scope: on the store that
	// means every owner, which is the administrator's listing and not this
	// route's. A reach naming nobody matches nothing.
	reach := reachapi.Reach(r, user, portaldomain.ScopeMine)
	if !reach.Identified() {
		writeJSON(w, http.StatusOK, reachapi.NewAssetPage([]Asset{}, 0, defaultLimit, 0, reachapi.Rows{}))
		return
	}

	sortBy, sortDir := sortParams(r)
	status, verified := reachapi.Marks(r)
	filter := AssetFilter{
		Reach:       reach,
		Status:      status,
		Verified:    verified,
		StarredBy:   reachapi.StarredBy(r, user),
		Owners:      reachapi.Owners(r),
		ContentType: r.URL.Query().Get("content_type"),
		Tags:        r.URL.Query()["tag"],
		Metadata:    metadataFilter(r.URL.Query()),
		Narrow:      reachapi.Narrow(r),
		Limit:       intParam(r, paramLimit, defaultLimit),
		Offset:      intParam(r, paramOffset, 0),
		SortBy:      sortBy,
		SortDir:     sortDir,
	}

	assets, total, err := h.deps.AssetStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list assets")
		return
	}

	if assets == nil {
		assets = []Asset{}
	}

	rows := h.reach.DescribeAssets(r.Context(), assets, reach, user)
	writeJSON(w, http.StatusOK, reachapi.NewAssetPage(assets, total, filter.EffectiveLimit(), filter.Offset, rows))
}

// maxMetadataFilters bounds how many metadata.<key> values one listing names.
const maxMetadataFilters = 20

// metadataFilter reads the metadata.<key>=<value> parameters of a listing
// (#1848), nil when there are none.
func metadataFilter(q url.Values) map[string]string {
	var out map[string]string
	for param, values := range q {
		key, ok := strings.CutPrefix(param, "metadata.")
		if !ok || key == "" || len(values) == 0 || len(out) >= maxMetadataFilters {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = values[0]
	}
	return out
}

// assetResponse is the response for GET /api/v1/portal/assets/{id}.
// It extends the Asset with optional share context when the viewer is not the owner.
type assetResponse struct {
	Asset
	SharePermission portaldomain.SharePermission `json:"share_permission,omitempty" example:"viewer"`
	IsOwner         bool                         `json:"is_owner" example:"true"`
}

// getAsset handles GET /api/v1/portal/assets/{id}.
//
// @Summary      Get asset
// @Description  Returns a single asset by ID. Its owner, the people it is shared with, directly or through a collection, and administrators open it. share_permission is what a share gives the caller; it is left out for the owner and for an administrator without a share.
// @Tags         Assets
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  assetResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id} [get]
func (h *Handler) getAsset(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}

	resp := assetResponse{Asset: *asset, IsOwner: access.OwnsAsset(asset, user)}

	if !resp.IsOwner {
		// Resolve the highest permission across a direct share and the collection
		// cascade, so a user who holds only a collection share can open the
		// individual asset (issue #839) and a collection editor is reported as
		// editor even when a lesser direct share also exists.
		perm, permErr := h.access.ResolveAssetPermission(r.Context(), id, user)
		if permErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to check share access")
			return
		}
		// An administrator opens an asset nobody shared with them (#3626).
		if perm == "" && !h.access.IsAdmin(user) {
			writeError(w, http.StatusForbidden, errAccessDenied)
			return
		}
		resp.SharePermission = perm
	}
	// A reader of a published version is shown its record (#2510).
	newest, _ := h.access.VersionReach(r.Context(), asset, user)
	if err := portaldomain.ShowAt(r.Context(), h.deps.VersionStore, &resp.Asset, newest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read the published version")
		return
	}
	// The captures are bounded here rather than in the store, which every
	// internal reader shares: a copy and an export adapter carry the asset's
	// whole provenance forward, and only what goes over the wire is cut (#1623).
	resp.Provenance = portaldomain.BoundedProvenance(resp.Provenance, portaldomain.ProvenanceCapturesInline)

	writeJSON(w, http.StatusOK, resp)
}

// getAssetContent handles GET /api/v1/portal/assets/{id}/content.
//
// @Summary      Get asset content
// @Description  Downloads the asset's binary content from S3.
// @Tags         Assets
// @Produce      octet-stream
// @Param        id  path  string  true  "Asset ID"
// @Param        render  query  string  false  "svg: answer a D2 source (text/vnd.d2) with the SVG the platform renders from it instead of its text (#2302)"
// @Param        theme   query  string  false  "dark: with render=svg, the dark drawing"
// @Success      200  {file}  binary
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/content [get]
func (h *Handler) getAssetContent(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}

	if !h.canViewAsset(w, r, id, asset, user) {
		return
	}

	if h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}
	// A release's pin (#2411) is served to everyone, a published version
	// (#2510) to readers; the owner and editors read the newest.
	if asset, err = portaldomain.ServedFor(r.Context(), h.deps.VersionStore, asset, h.access.EditsAsset(r.Context(), asset, user)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve content")
		return
	}

	// Binary content is read by range (#1833, #2395).
	opts := blobserve.Options{Name: asset.Name, ContentType: asset.ContentType, ModTime: asset.UpdatedAt}
	if shareview.ServeRanged(w, r, opts, blobserve.Object{Store: h.deps.S3Client, Bucket: asset.S3Bucket, Key: asset.S3Key}) {
		return
	}

	data, contentType, err := h.deps.S3Client.GetObject(r.Context(), asset.S3Bucket, asset.S3Key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve content")
		return
	}

	served := cmp.Or(contentType, asset.ContentType)
	body := h.serveRefs(r, id, served, data)
	if d2render.Serve(w, r, asset.Name, served, body) {
		return
	}
	blobserve.Serve(w, r, blobserve.Options{
		Name:        asset.Name,
		ContentType: served,
		ModTime:     asset.UpdatedAt,
		Data:        body,
		Revalidate:  contenttype.IsTextual(served),
	})
}

// updateAssetContent handles PUT /api/v1/portal/assets/{id}/content.
//
// @Summary      Update asset content
// @Description  Uploads new binary content for the asset, creating a new version.
// @Tags         Assets
// @Accept       octet-stream
// @Produce      json
// @Param        id                path    string  true   "Asset ID"
// @Param        X-Change-Summary  header  string  false  "What changed, at most 500 characters; for letters beyond Latin-1, UTF-8” and the text percent-encoded"
// @Param        body              body    []byte  true   "Raw file content"
// @Success      200  {object}  statusResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      413  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/content [put]
func (h *Handler) updateAssetContent(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}

	if !h.canEditAsset(w, r, id, asset, user) {
		return
	}

	if !h.versionedStorageReady() {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	data, hErr := readContentBody(r)
	if hErr != nil {
		writeError(w, hErr.code, hErr.msg)
		return
	}

	// The asset's existing type is the declaration for the replacement. It
	// wins when specific, so editing a JSON asset keeps it JSON; when the
	// asset was stored under a generic type, the new content settles it.
	ct := ResolveContentType(asset.ContentType, data)
	if err := sourcecheck.Check(ct, string(data)); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	versionID := uuid.New().String()
	versionedKey := portaldomain.AssetContentKey(h.deps.S3Prefix, asset.OwnerID, id, versionID, ExtensionForContentType(ct))

	if err := h.deps.S3Client.PutObject(r.Context(), asset.S3Bucket, versionedKey, data, ct); err != nil {
		writeError(w, http.StatusServiceUnavailable, "failed to upload content")
		return
	}

	av := AssetVersion{
		ID:            versionID,
		AssetID:       id,
		S3Key:         versionedKey,
		S3Bucket:      asset.S3Bucket,
		ContentType:   ct,
		SizeBytes:     int64(len(data)),
		CreatedBy:     user.Email,
		ChangeSummary: changeSummaryFromHeader(r, "Content updated"),
	}

	version, err := h.deps.VersionStore.CreateVersion(r.Context(), av)
	if err != nil {
		h.cleanupOrphanedS3(r.Context(), asset.S3Bucket, versionedKey)
		writeError(w, http.StatusInternalServerError, "failed to create version")
		return
	}

	writeJSON(w, http.StatusOK, statusResponse{
		Status:       statusUpdated,
		TableChanges: h.followTables(r.Context(), id, version),
	})
}

// readContentBody reads a content update's body, refusing one past the
// upload limit.
func readContentBody(r *http.Request) ([]byte, *httpError) {
	data, err := io.ReadAll(io.LimitReader(r.Body, MaxContentUploadBytes+1))
	if err != nil {
		return nil, &httpError{http.StatusBadRequest, "failed to read request body"}
	}
	if int64(len(data)) > MaxContentUploadBytes {
		return nil, &httpError{http.StatusRequestEntityTooLarge, "content exceeds 10 MB limit"}
	}
	return data, nil
}

// followTables reports what a new version did to the tables registered over
// the asset. A deployment with no registrar has none to report.
func (h *Handler) followTables(ctx context.Context, id string, version int) []string {
	if h.deps.OnAssetRevised == nil {
		return nil
	}
	return h.deps.OnAssetRevised(ctx, id, version)
}

// clearThumbnail handles DELETE /api/v1/portal/assets/{id}/thumbnail.
//
// It is how a wrong picture is asked for again (#1497). The platform's renderer
// draws an asset whose row says a tile is missing or behind (#1787), so
// clearing the row's pointers is what has it drawn again, and clearing a
// recorded failure is what has a document the renderer gave up on tried again.
//
// Both variants go together. They are two views of one asset and a reader
// asking for the tile to be drawn again means the tile, not the half of it
// their color mode happens to be showing.
//
// @Summary      Clear asset thumbnail
// @Description  Discards the asset's stored thumbnails, and any failure recorded
// @Description  against them, so the platform's renderer draws the asset again.
// @Tags         Assets
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  statusResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/thumbnail [delete]
func (h *Handler) clearThumbnail(w http.ResponseWriter, r *http.Request) {
	asset, ok := h.requireManageableAsset(w, r)
	if !ok {
		return
	}

	// A recorded failure is cleared with the tile: asking for the tile again is
	// asking the renderer to try again, and a failure holds the asset off the
	// renderer's list until the document changes.
	cleared, zero := "", 0
	updates := AssetUpdate{
		ThumbnailS3Key: &cleared, ThumbnailVersion: &zero,
		ThumbnailDarkS3Key: &cleared, ThumbnailDarkVersion: &zero,
		ThumbnailFailure: &cleared, ThumbnailFailedVersion: &zero,
		// A request to draw it again starts its attempts over (#1868). The
		// lease is left alone: a worker may be drawing it now.
		ResetThumbnailAttempts: true,
	}
	if err := h.deps.AssetStore.Update(r.Context(), r.PathValue(pathKeyID), updates); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update asset metadata")
		return
	}

	// Ordered after the update for the reason removeSupersededThumbnail gives:
	// a failed delete leaves an unreferenced object, where the other order
	// would leave the row pointing at bytes that are gone.
	//
	// Each recorded key is judged against the key the NEXT capture will write,
	// so an object under an older version's directory or the pre-rename
	// filename is cleaned up and the deterministic current key is left alone.
	// Deleting that one would race a render already in flight: the renderer can
	// have written it and pointed the row back at it between the update above
	// and this loop, and the delete would then take away bytes the row names.
	for _, variant := range []string{thumbnailVariantLight, thumbnailVariantDark} {
		recorded := asset.ThumbnailS3Key
		if variant == thumbnailVariantDark {
			recorded = asset.ThumbnailDarkS3Key
		}
		next := DeriveThumbnailKeyVariant(asset.S3Key, variant)
		h.removeSupersededThumbnail(r.Context(), asset.S3Bucket, recorded, next)
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusUpdated})
}

// removeSupersededThumbnail deletes the thumbnail object the capture just
// recorded replaced, once the asset row points at the new key.
//
// Nothing but the asset row ever names a thumbnail -- a version row records
// only content -- so an object the pointer has moved off is unreferenced the
// moment the row is updated, whichever version's directory it sits in. The
// delete is ordered after the update so a failure leaves an unreferenced object
// rather than an asset with no thumbnail.
//
// Two cases reach here. One is the spelling used before the leading-dot rename:
// leaving it is not harmless, because Trino reads a non-hidden object beside a
// CSV as rows and the asset stays unregisterable until it is gone (#1327). The
// other arrived with #1431: a capture now outlives the version it was taken
// from, so a re-capture after several version writes supersedes an object in an
// older version's directory, and if that version's row has already been pruned
// nothing else would ever remove it. A re-capture that lands on the same key
// overwrites it in place and deletes nothing.
func (h *Handler) removeSupersededThumbnail(ctx context.Context, bucket, superseded, current string) {
	if superseded == "" || superseded == current {
		return
	}
	h.cleanupOrphanedS3(ctx, bucket, superseded)
}

// requireManageableAsset validates auth, fetches the asset, checks deletion, and
// checks that the caller may exercise owner authority over it (owner or admin).
// Returns the asset and true on success, or writes the error response and
// returns false.
func (h *Handler) requireManageableAsset(w http.ResponseWriter, r *http.Request) (*Asset, bool) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return nil, false
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return nil, false
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return nil, false
	}

	if !h.access.CanManageAsset(asset, user) {
		writeError(w, http.StatusForbidden, "only the owner can update this asset")
		return nil, false
	}

	return asset, true
}

// getThumbnail handles GET /api/v1/portal/assets/{id}/thumbnail.
//
// @Summary      Get asset thumbnail
// @Description  Downloads the asset's PNG thumbnail image. The dark variant
// @Description  falls back to the light/default thumbnail when none was drawn.
// @Tags         Assets
// @Produce      png,image/webp,jpeg,gif
// @Param        id       path   string  true   "Asset ID"
// @Param        variant  query  string  false  "Thumbnail variant"  Enums(light, dark)
// @Success      200  {file}  binary
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/thumbnail [get]
func (h *Handler) getThumbnail(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}

	if !h.canViewAsset(w, r, id, asset, user) {
		return
	}

	variant, ok := parseThumbnailVariant(w, r)
	if !ok {
		return
	}

	thumbKey := asset.StoredThumbnailKey(variant)
	if thumbKey == "" {
		writeError(w, http.StatusNotFound, "no thumbnail available")
		return
	}

	if h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	data, _, err := h.deps.S3Client.GetObject(r.Context(), asset.S3Bucket, thumbKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve thumbnail")
		return
	}

	// canViewAsset decided this on the caller, so the bytes may sit in that
	// caller's browser cache and nowhere a second caller can reach.
	blobserve.CachePrivate(w, time.Hour)
	blobserve.Serve(w, r, blobserve.Options{
		Name:        asset.ID + contenttype.Extension(contenttype.OfTile(data)),
		ContentType: contenttype.OfTile(data),
		ModTime:     asset.UpdatedAt,
		Data:        data,
	})
}

// Thumbnail variant identifiers and the S3 filenames they map to. Light is the
// default/shared variant (used by single-theme content and public shares); dark
// is captured only for content rendered on a forced background (markdown, CSV,
// JSON, NDJSON).
const (
	// The variant names are the domain's, so the request parser and the key
	// derivation cannot drift apart.
	thumbnailVariantLight = portaldomain.ThumbnailVariantLight
	thumbnailVariantDark  = portaldomain.ThumbnailVariantDark
)

// parseThumbnailVariant reads the optional ?variant= query parameter. An empty
// value defaults to light. Any value other than "light" or "dark" is rejected
// with 400. Returns the normalized variant and true on success; on failure it
// writes the error response and returns false.
func parseThumbnailVariant(w http.ResponseWriter, r *http.Request) (string, bool) {
	variant, ok := portaldomain.NormalizeThumbnailVariant(r.URL.Query().Get("variant"))
	if !ok {
		writeError(w, http.StatusBadRequest, portaldomain.ThumbnailVariantError)
		return "", false
	}
	return variant, true
}

// DeriveThumbnailKeyVariant replaces the filename in an S3 key with the
// thumbnail filename for the given variant ("dark" -> .thumbnail_dark.png,
// anything else -> .thumbnail.png).
func DeriveThumbnailKeyVariant(s3Key, variant string) string {
	return portaldomain.DeriveThumbnailKeyVariant(s3Key, variant)
}

// updateAssetRequest is the request body for updating an asset.
type updateAssetRequest struct {
	Name        *string  `json:"name,omitempty" example:"Q4 Revenue Report"`
	Description *string  `json:"description,omitempty" example:"Updated quarterly revenue analysis"`
	Tags        []string `json:"tags,omitempty" example:"finance,quarterly"`
	// MaxVersions caps how many versions this asset keeps. Omit to leave the
	// current setting alone, send null to go back to the deployment default,
	// 0 to keep every version, or N to keep the newest N.
	MaxVersions httpjson.OptionalInt `json:"max_versions" swaggertype:"integer" example:"100"`
}

// updateAsset handles PUT /api/v1/portal/assets/{id}.
//
// @Summary      Update asset metadata
// @Description  Updates the asset's name, description, or tags. The owner, an admin, or an asset Editor.
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Asset ID"
// @Param        body  body  updateAssetRequest  true  "Fields to update"
// @Success      200  {object}  savedAsset
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id} [put]
func (h *Handler) updateAsset(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}
	// Owner or an active editor share may update metadata, matching the content
	// update path (updateAssetContent): an editor can edit a shared asset.
	if !h.canEditAsset(w, r, id, asset, user) {
		return
	}

	var req updateAssetRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := AssetUpdate{
		Name:        req.Name,
		Description: req.Description,
		Tags:        req.Tags,
	}
	updates.MaxVersions, updates.ClearMaxVersions = req.MaxVersions.Resolve()

	// Retention is the one field on this route that destroys the owner's data:
	// lowering the cap deletes history and its stored content at the next
	// write, and nothing brings it back. An editor share is a license to change
	// the asset, not to decide how much of the owner's history survives, so
	// this field alone is owner-or-admin -- which is also what the manage_asset
	// update action allows.
	if updates.MaxVersions != nil || updates.ClearMaxVersions {
		if !h.access.CanManageAsset(asset, user) {
			writeError(w, http.StatusForbidden, "only the owner or an administrator can change version retention")
			return
		}
	}

	if err := validateUpdateRequest(updates); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.deps.AssetStore.Update(r.Context(), id, updates); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update asset")
		return
	}

	h.writeSavedAsset(w, r, id)
}

// savedAsset answers a change of what an asset is called: what is stored now,
// and the version the next change is based on (#3365).
type savedAsset struct {
	Status      string    `json:"status" example:"updated"`
	Name        string    `json:"name" example:"Weekly sales by store"`
	Description string    `json:"description"`
	Tags        []string  `json:"tags"`
	MaxVersions *int      `json:"max_versions"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// writeSavedAsset reads a changed asset back. The change is stored by then, so
// a failed read answers it without what is stored.
func (h *Handler) writeSavedAsset(w http.ResponseWriter, r *http.Request, id string) {
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil || asset == nil {
		writeJSON(w, http.StatusOK, statusResponse{Status: statusUpdated})
		return
	}
	writeJSON(w, http.StatusOK, savedAsset{
		Status: statusUpdated, Name: asset.Name, Description: asset.Description, Tags: asset.Tags, MaxVersions: asset.MaxVersions, UpdatedAt: asset.UpdatedAt,
	})
}

// deleteAsset handles DELETE /api/v1/portal/assets/{id}.
//
// @Summary      Delete asset
// @Description  Soft-deletes an asset. The owner or an admin.
// @Tags         Assets
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  statusResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id} [delete]
func (h *Handler) deleteAsset(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	if !h.access.CanManageAsset(asset, user) {
		writeError(w, http.StatusForbidden, "only the owner can delete this asset")
		return
	}

	if err := h.deps.AssetStore.SoftDelete(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete asset")
		return
	}
	if h.deps.OnAssetDeleted != nil {
		h.deps.OnAssetDeleted(r.Context(), id)
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusDeleted})
}

// versionedStorageReady returns true if both S3 and version tracking are configured.
func (h *Handler) versionedStorageReady() bool {
	return h.deps.S3Client != nil && h.deps.VersionStore != nil
}

// cleanupOrphanedS3 attempts to delete an S3 object that was uploaded but whose
// corresponding version record failed to persist. Errors are logged but not propagated.
func (h *Handler) cleanupOrphanedS3(ctx context.Context, bucket, key string) {
	if h.deps.S3Client == nil {
		return
	}
	if err := h.deps.S3Client.DeleteObject(ctx, bucket, key); err != nil {
		slog.WarnContext(ctx, "failed to clean up orphaned S3 object", // #nosec G706 -- structured log, not user-facing
			"bucket", bucket, "key", key, logKeyError, err)
	}
}

// --- Version handlers ---

// listVersions handles GET /api/v1/portal/assets/{id}/versions.
//
// @Summary      List asset versions
// @Description  Returns paginated version history for an asset. A caller whose access is viewer is refused with 403 unless their persona's Earlier versions setting (portal.history) is on: earlier versions are the owner's, an editor's and an administrator's (#2226, #2290).
// @Tags         Assets
// @Produce      json
// @Param        id      path   string   true   "Asset ID"
// @Param        limit   query  integer  false  "Results per page (default: 20)"
// @Param        offset  query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  paginatedResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/versions [get]
func (h *Handler) listVersions(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}
	if !h.canViewAsset(w, r, id, asset, user) {
		return
	}
	newest, history := h.access.VersionReach(r.Context(), asset, user)
	if !history {
		writeError(w, http.StatusForbidden, access.ErrHistoryNotShared)
		return
	}
	if h.deps.VersionStore == nil {
		writeJSON(w, http.StatusOK, paginatedResponse{Data: []AssetVersion{}, Total: 0})
		return
	}

	limit := intParam(r, paramLimit, defaultLimit)
	offset := intParam(r, paramOffset, 0)
	versions, total, err := portaldomain.ListUpTo(r.Context(), h.deps.VersionStore, asset, newest, portaldomain.VersionPage{Limit: limit, Offset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list versions")
		return
	}
	if versions == nil {
		versions = []AssetVersion{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse{Data: versions, Total: total, Limit: limit, Offset: offset})
}

// getVersionContent handles GET /api/v1/portal/assets/{id}/versions/{version}/content.
//
// @Summary      Get version content
// @Description  Downloads the binary content of a specific asset version. A caller whose access is viewer gets only the current version; any other answers 403 (#2226).
// @Tags         Assets
// @Produce      octet-stream
// @Param        id       path  string   true  "Asset ID"
// @Param        version  path  integer  true  "Version number"
// @Param        render   query  string  false  "svg: answer a D2 source with the SVG the platform renders from it (#2302)"
// @Param        theme    query  string  false  "dark: with render=svg, the dark drawing"
// @Success      200  {file}  binary
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/versions/{version}/content [get]
func (h *Handler) getVersionContent(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}
	if !h.canViewAsset(w, r, id, asset, user) {
		return
	}
	if !h.versionedStorageReady() {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	versionNum, err := strconv.Atoi(r.PathValue(keyVersion))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}
	if !h.access.MayReadVersion(r.Context(), asset, user, versionNum) {
		writeError(w, http.StatusForbidden, access.ErrHistoryNotShared)
		return
	}

	ver, err := h.deps.VersionStore.GetByVersion(r.Context(), id, versionNum)
	if err != nil {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}

	if h.serveVersionRange(w, r, asset.Name, ver) {
		return
	}
	data, contentType, err := h.deps.S3Client.GetObject(r.Context(), ver.S3Bucket, ver.S3Key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve version content")
		return
	}
	// A version is rewritten against the asset's CURRENT references, not
	// against whatever it declared when it was written: the references are the
	// asset's, not the version's, and history exists to be read. An old
	// version naming a resource the asset no longer references renders that
	// image missing, which is the same thing a deleted resource does.
	served := cmp.Or(contentType, ver.ContentType)
	body := h.serveRefs(r, id, served, data)
	if d2render.Serve(w, r, asset.Name, served, body) {
		return
	}
	blobserve.Serve(w, r, blobserve.Options{
		Name:        asset.Name,
		ContentType: served,
		ModTime:     ver.CreatedAt,
		Data:        body,
		Revalidate:  contenttype.IsTextual(served),
	})
}

// revertToVersion handles POST /api/v1/portal/assets/{id}/versions/{version}/revert.
//
// @Summary      Revert to version
// @Description  Reverts the asset content to a specific version by creating a new version with that content.
// @Tags         Assets
// @Produce      json
// @Param        id       path  string   true  "Asset ID"
// @Param        version  path  integer  true  "Version number to revert to"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/versions/{version}/revert [post]
func (h *Handler) revertToVersion(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}
	if !h.canEditAsset(w, r, id, asset, user) {
		return
	}
	if !h.versionedStorageReady() {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	versionNum, err := strconv.Atoi(r.PathValue(keyVersion))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}

	targetVer, err := h.deps.VersionStore.GetByVersion(r.Context(), id, versionNum)
	if err != nil {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}

	assignedVersion, revertErr := h.revertContentToVersion(r.Context(), asset, id, targetVer, user.Email)
	if revertErr != nil {
		writeError(w, revertErr.code, revertErr.msg)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":        statusReverted,
		keyVersion:      assignedVersion,
		"table_changes": h.followTables(r.Context(), id, assignedVersion),
	})
}

type httpError struct {
	code int
	msg  string
}

func (h *Handler) revertContentToVersion(ctx context.Context, asset *Asset, assetID string, targetVer *AssetVersion, createdBy string) (int, *httpError) {
	data, _, err := h.deps.S3Client.GetObject(ctx, targetVer.S3Bucket, targetVer.S3Key)
	if err != nil {
		return 0, &httpError{http.StatusInternalServerError, "failed to read version content"}
	}

	versionID := uuid.New().String()
	ext := ExtensionForContentType(targetVer.ContentType)
	newKey := portaldomain.AssetContentKey(h.deps.S3Prefix, asset.OwnerID, assetID, versionID, ext)

	if err := h.deps.S3Client.PutObject(ctx, asset.S3Bucket, newKey, data, targetVer.ContentType); err != nil {
		return 0, &httpError{http.StatusServiceUnavailable, "failed to upload reverted content"}
	}

	av := AssetVersion{
		ID:            versionID,
		AssetID:       assetID,
		S3Key:         newKey,
		S3Bucket:      asset.S3Bucket,
		ContentType:   targetVer.ContentType,
		SizeBytes:     int64(len(data)),
		CreatedBy:     createdBy,
		ChangeSummary: fmt.Sprintf("Reverted from v%d", targetVer.Version),
		// The content comes back, so whether its export was cut comes with it
		// (#2057).
		Metadata: exporttrunc.Carry(targetVer.Metadata),
	}
	assignedVersion, err := h.deps.VersionStore.CreateVersion(ctx, av)
	if err != nil {
		h.cleanupOrphanedS3(ctx, asset.S3Bucket, newKey)
		return 0, &httpError{http.StatusInternalServerError, "failed to create revert version"}
	}
	return assignedVersion, nil
}

// --- Share handlers ---

// createShareRequest is the request body for creating a share.
type createShareRequest struct {
	// ExpiresIn is a duration string ("24h") bounding a public link's life.
	// The access mode alone decides whether it applies: required for
	// "public", rejected for "authenticated" and "restricted", which resolve
	// against who the viewer is and end on revocation rather than a clock.
	// Naming a recipient does not exempt a share the caller also asked to
	// make public -- such a link opens for anyone holding it, whoever it was
	// announced to, so it is bounded like any other public link.
	ExpiresIn        string `json:"expires_in,omitempty" example:"24h"`
	SharedWithUserID string `json:"shared_with_user_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	SharedWithEmail  string `json:"shared_with_email,omitempty" example:"colleague@example.com"`
	// SharedWithPersona addresses the share to a persona (#2089): everyone
	// whose roles resolve to it when they open the item. Exclusive with the
	// user and email recipients. The caller's own persona, or any persona for
	// an administrator (GET /api/v1/portal/share-personas).
	SharedWithPersona string  `json:"shared_with_persona,omitempty" example:"finance"`
	HideExpiration    bool    `json:"hide_expiration,omitempty" example:"false"`
	NoticeText        *string `json:"notice_text,omitempty" example:"Confidential"` // nil = default, "" = hidden, custom = as-is
	Permission        string  `json:"permission,omitempty" example:"viewer"`        // "viewer" (default) or "editor"
	// AccessMode is "restricted", "authenticated", or "public". Empty means
	// the default for the share's shape: restricted when a recipient is
	// named, authenticated otherwise. "public" is never implied.
	AccessMode string `json:"access_mode,omitempty" example:"restricted"`
	// Notify controls whether a named recipient gets a "shared with you"
	// email. nil (omitted) means notify -- the default a share carries when
	// nobody says otherwise. false shares quietly. The recipient's own
	// notification preferences still apply when it is true; this only removes
	// the sharer's ability to force one.
	Notify *bool `json:"notify,omitempty" example:"true"`
	// Message is an optional plain-text note from the sharer, delivered in the
	// notification email and stored nowhere. Markup and links are rejected
	// (ValidateShareMessage) whatever the share's shape, so a malformed note
	// is reported rather than silently dropped; a note on a share that sends
	// no email is accepted and then goes nowhere.
	Message string `json:"message,omitempty" example:"Here's the Q3 revenue breakdown you asked about"`
}

// wantsNotify reports whether a share created from this request should notify
// its recipient. Omitted means yes.
func (req createShareRequest) wantsNotify() bool {
	return req.Notify == nil || *req.Notify
}

// normalizeRecipient reduces the request's recipient to the bare address it
// names, so every later comparison (self-share checks, view-time matching,
// the notification recipient) sees one spelling. An empty recipient stays
// empty: that is a link share, not an invalid address.
func (req *createShareRequest) normalizeRecipient() error {
	if strings.TrimSpace(req.SharedWithEmail) == "" {
		req.SharedWithEmail = ""
		return nil
	}
	addr, err := portaldomain.ParseEmail(req.SharedWithEmail)
	if err != nil {
		return err
	}
	req.SharedWithEmail = addr
	return nil
}

// shareResponse is the response for a created share.
type shareResponse struct {
	Share    Share  `json:"share"`
	ShareURL string `json:"share_url,omitempty" example:"https://platform.example.com/portal/view/abc123"`
	// Outcome is created, changed or unchanged, and Was the permission the
	// recipient held before, for a share of an asset (#2947) or a collection
	// (#3187).
	Outcome string          `json:"outcome,omitempty" example:"created"`
	Was     SharePermission `json:"was,omitempty" example:"viewer"`
}

// shares is who may share an asset and what sharing one does.
func (h *Handler) shares() *assetshare.Service {
	return assetshare.New(assetshare.Config{
		Shares: h.deps.ShareStore, Assets: h.deps.AssetStore, Collections: h.deps.CollectionStore,
		Access: h.access, Settings: h.deps.EditorSharing, Person: h.deps.KnownPerson,
	})
}

// createShare handles POST /api/v1/portal/assets/{id}/shares.
//
// @Summary      Create asset share
// @Description  Creates a share link or user-targeted share for an asset. A person or persona already holding a share has its permission changed instead (200, outcome changed, or unchanged when there was nothing to change, #2947). The owner or an admin; an editor may add people and personas who can view it, unless the owner turns that off (#2940).
// @Tags         Shares
// @Accept       json
// @Produce      json
// @Param        id    path  string              true  "Asset ID"
// @Param        body  body  createShareRequest  true  "Share configuration"
// @Success      200  {object}  shareResponse
// @Success      201  {object}  shareResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/shares [post]
func (h *Handler) createShare(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	assetID := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), assetID)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}
	grants := h.shares()
	role := grants.Role(r.Context(), asset, user)
	if role == assetshare.RoleNone {
		writeError(w, http.StatusForbidden, assetshare.ErrNotSharer)
		return
	}
	if !h.sharingAllowed(user) {
		writeError(w, http.StatusForbidden, access.ErrSharingNotAllowed)
		return
	}

	var req createShareRequest
	if err := httpjson.DecodeBody(w, r, &req, httpjson.MaxBody); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if !h.allowedSharePersona(w, user, req) {
		return
	}
	share, buildErr := h.buildGrant(r.Context(), shareTarget{AssetID: assetID}, user.Email, req)
	if buildErr != nil {
		writeError(w, http.StatusBadRequest, buildErr.Error())
		return
	}

	granted, err := grants.Grant(r.Context(), role, &share, req.Permission != "")
	if errors.Is(err, assetshare.ErrEditorGrant) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create share")
		return
	}

	if req.wantsNotify() && granted.Tells(share) {
		h.notifyShareRecipients(r.Context(), &share, ShareEvent{
			Kind: "asset", ItemID: asset.ID, ItemTitle: asset.Name, Message: req.Message,
		})
	}

	h.writeGranted(w, share, granted)
}

// writeGranted answers a grant of an asset or a collection: the share that
// stands, what granting it did, and 201 only when one was made.
func (h *Handler) writeGranted(w http.ResponseWriter, share Share, granted assetshare.Result) {
	resp := shareResponse{Share: share, Outcome: granted.Outcome, Was: granted.Was}
	if h.deps.PublicBaseURL != "" && share.Token != "" {
		resp.ShareURL = fmt.Sprintf("%s/portal/view/%s", h.deps.PublicBaseURL, share.Token)
	}
	status := http.StatusOK
	if granted.Outcome == assetshare.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, resp)
}

// shareTarget identifies what a share is for: an asset, a collection, or a prompt.
type shareTarget = portaldomain.ShareTarget

// buildShare validates the request and constructs a Share, returning an error
// for invalid input.
//
// The request-shaped concerns are settled here -- the recipient is reduced to
// a bare address for the checks the callers run against it, and the personal
// note is validated even though it never reaches the Share -- and the share
// itself is built by portaldomain.BuildShare, which is also what the asset
// toolkit's share action calls (#1280). Permission, access mode and lifetime
// therefore mean one thing whichever door asked.
func buildShare(target shareTarget, createdBy string, req createShareRequest) (Share, error) {
	if err := req.normalizeRecipient(); err != nil {
		return Share{}, err
	}
	if err := ValidateShareMessage(req.Message); err != nil {
		return Share{}, err
	}

	share, err := portaldomain.BuildShare(target, createdBy, portaldomain.ShareSpec{
		RecipientEmail:   req.SharedWithEmail,
		RecipientUserID:  req.SharedWithUserID,
		RecipientPersona: req.SharedWithPersona,
		Permission:       req.Permission,
		AccessMode:       req.AccessMode,
		ExpiresIn:        req.ExpiresIn,
		NoticeText:       req.NoticeText,
		HideExpiration:   req.HideExpiration,
	})
	if err != nil {
		return Share{}, err
	}
	return share, nil
}

// buildGrant is buildShare with the rule that an address the directory does
// not hold can only view (#2291), which the share dialog's permission change
// applies too.
func (h *Handler) buildGrant(ctx context.Context, target shareTarget, createdBy string, req createShareRequest) (Share, error) {
	share, err := buildShare(target, createdBy, req)
	if err != nil {
		return Share{}, err
	}
	if err := portaldomain.GuestCheck(ctx, share.SharedWithEmail, share.Permission, h.deps.HasAccount); err != nil {
		return Share{}, err
	}
	return share, nil
}

// revokeShare handles DELETE /api/v1/portal/shares/{id}.
//
// @Summary      Revoke share
// @Description  Revokes a share by its ID. The owner of the shared item, an admin, or an editor of an asset for a share they added (#2940). For an asset or a collection, still_opens is what still lets the recipient open it (#2947, #3187).
// @Tags         Shares
// @Produce      json
// @Param        id  path  string  true  "Share ID"
// @Success      200  {object}  assetshare.Removed
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/shares/{id} [delete]
func (h *Handler) revokeShare(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	shareID := r.PathValue(pathKeyID)
	share, err := h.deps.ShareStore.GetByID(r.Context(), shareID)
	if err != nil {
		writeError(w, http.StatusNotFound, "share not found")
		return
	}

	switch {
	case share.PromptID != "":
		if h.deps.PromptStore == nil {
			writeError(w, http.StatusNotFound, "associated prompt not found")
			return
		}
		pr, err := h.deps.PromptStore.GetByID(r.Context(), share.PromptID)
		if err != nil || pr == nil {
			writeError(w, http.StatusNotFound, "associated prompt not found")
			return
		}
		if !h.access.CanManageEmail(pr.OwnerEmail, user) {
			writeError(w, http.StatusForbidden, "only the owner can revoke this share")
			return
		}
	case share.CollectionID != "":
		if err := h.verifyCollectionManager(r.Context(), share.CollectionID, user); err != nil {
			writeError(w, err.code, err.message)
			return
		}
	default:
		asset, err := h.deps.AssetStore.Get(r.Context(), share.AssetID)
		if err != nil {
			writeError(w, http.StatusNotFound, "associated asset not found")
			return
		}
		if !h.shares().MayRevoke(r.Context(), asset, *share, user) {
			writeError(w, http.StatusForbidden, "only the owner can revoke this share")
			return
		}
	}

	if err := h.deps.ShareStore.Revoke(r.Context(), shareID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to revoke share")
		return
	}

	if share.PromptID == "" {
		writeJSON(w, http.StatusOK, h.shares().After(r.Context(), *share, user))
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: statusRevoked})
}

type ownerError struct {
	code    int
	message string
}

func (e *ownerError) Error() string { return e.message }

// verifyCollectionManager reports that the caller may exercise owner authority
// over the collection a share targets. Revoking a share is a share-management
// right, so an Editor on the collection is deliberately not admitted.
func (h *Handler) verifyCollectionManager(ctx context.Context, collectionID string, user *User) *ownerError {
	if h.deps.CollectionStore == nil {
		return &ownerError{http.StatusNotFound, "collections not available"}
	}
	coll, err := h.deps.CollectionStore.Get(ctx, collectionID)
	if err != nil {
		return &ownerError{http.StatusNotFound, "associated collection not found"}
	}
	if !h.access.CanManage(coll.OwnerID, user) {
		return &ownerError{http.StatusForbidden, "only the owner can revoke this share"}
	}
	return nil
}

// listSharedWithMe handles GET /api/v1/portal/shared-with-me.
//
// @Summary      List assets shared with me
// @Description  Returns paginated assets that other users have shared with the current user.
// @Tags         Shares
// @Produce      json
// @Param        limit   query  integer  false  "Results per page (default: 20)"
// @Param        offset  query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  paginatedResponse
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/shared-with-me [get]
func (h *Handler) listSharedWithMe(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	limit := intParam(r, paramLimit, defaultLimit)
	offset := intParam(r, paramOffset, 0)

	shared, total, err := h.deps.ShareStore.ListSharedWithUser(r.Context(), user.UserID, strings.ToLower(user.Email), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list shared assets")
		return
	}

	if shared == nil {
		shared = []SharedAsset{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data: shared, Total: total, Limit: limit, Offset: offset,
	})
}

// --- Activity handlers ---

// getActivityOverview handles GET /api/v1/portal/activity/overview.
//
// @Summary      Get activity overview
// @Description  Returns aggregate activity metrics for the current user within an optional time range.
// @Tags         Activity
// @Produce      json
// @Param        start_time  query  string  false  "Start time (RFC 3339)"
// @Param        end_time    query  string  false  "End time (RFC 3339)"
// @Success      200  {object}  audit.Overview
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/activity/overview [get]
func (h *Handler) getActivityOverview(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	q := r.URL.Query()
	overview, err := h.deps.AuditMetrics.Overview(r.Context(), audit.MetricsFilter{
		StartTime: parseTimeParam(q, "start_time"),
		EndTime:   parseTimeParam(q, "end_time"),
		UserID:    user.UserID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query activity overview")
		return
	}

	writeJSON(w, http.StatusOK, overview)
}

// getActivityTimeseries handles GET /api/v1/portal/activity/timeseries.
//
// @Summary      Get activity timeseries
// @Description  Returns time-bucketed activity data for the current user.
// @Tags         Activity
// @Produce      json
// @Param        resolution  query  string  false  "Bucket resolution: minute, hour, day (default: hour)"
// @Param        start_time  query  string  false  "Start time (RFC 3339)"
// @Param        end_time    query  string  false  "End time (RFC 3339)"
// @Success      200  {array}   audit.TimeseriesBucket
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/activity/timeseries [get]
func (h *Handler) getActivityTimeseries(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	q := r.URL.Query()
	resolution := audit.Resolution(q.Get("resolution"))
	if resolution == "" {
		resolution = audit.ResolutionHour
	}
	if !audit.ValidResolutions[resolution] {
		writeError(w, http.StatusBadRequest, "invalid resolution: must be minute, hour, or day")
		return
	}

	buckets, err := h.deps.AuditMetrics.Timeseries(r.Context(), audit.TimeseriesFilter{
		Resolution: resolution,
		StartTime:  parseTimeParam(q, "start_time"),
		EndTime:    parseTimeParam(q, "end_time"),
		UserID:     user.UserID,
	})
	if errors.Is(err, audit.ErrTimeseriesRange) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query activity timeseries")
		return
	}

	writeJSON(w, http.StatusOK, buckets)
}

// getActivityBreakdown handles GET /api/v1/portal/activity/breakdown.
//
// @Summary      Get activity breakdown
// @Description  Returns activity breakdown grouped by a dimension (tool_name, user_id, persona, toolkit_kind, or connection).
// @Tags         Activity
// @Produce      json
// @Param        group_by    query  string   false  "Grouping dimension (default: tool_name)"
// @Param        limit       query  integer  false  "Maximum entries to return"
// @Param        start_time  query  string   false  "Start time (RFC 3339)"
// @Param        end_time    query  string   false  "End time (RFC 3339)"
// @Success      200  {array}   audit.BreakdownEntry
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/activity/breakdown [get]
func (h *Handler) getActivityBreakdown(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	q := r.URL.Query()
	groupBy := audit.BreakdownDimension(q.Get("group_by"))
	if groupBy == "" {
		groupBy = audit.BreakdownByToolName
	}
	if !audit.ValidBreakdownDimensions[groupBy] {
		writeError(w, http.StatusBadRequest, "invalid group_by: must be one of "+audit.BreakdownDimensionNames())
		return
	}

	var limit int
	if v := q.Get(paramLimit); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}

	entries, err := h.deps.AuditMetrics.Breakdown(r.Context(), audit.BreakdownFilter{
		GroupBy:   groupBy,
		Limit:     limit,
		StartTime: parseTimeParam(q, "start_time"),
		EndTime:   parseTimeParam(q, "end_time"),
		UserID:    user.UserID,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query activity breakdown")
		return
	}

	writeJSON(w, http.StatusOK, entries)
}

// parseTimeParam parses an RFC 3339 time parameter from query values.
func parseTimeParam(q url.Values, key string) *time.Time {
	v := q.Get(key)
	if v == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil
	}
	return &t
}

// --- Knowledge handlers ---

// ownAddress is the address that the caller's own records are kept under, or
// answers why there is none: without it a list would be everybody's.
func ownAddress(w http.ResponseWriter, r *http.Request) (string, bool) {
	user := GetUser(r.Context())
	switch {
	case user == nil:
		writeError(w, http.StatusUnauthorized, errAuthRequired)
	case user.Email == "":
		writeError(w, http.StatusForbidden, errOwnAddressRequired)
	default:
		return user.Email, true
	}
	return "", false
}

// listMyInsights handles GET /api/v1/portal/knowledge/insights.
//
// @Summary      List my insights
// @Description  Returns paginated insights captured by the current user.
// @Tags         Knowledge
// @Produce      json
// @Param        status    query  string   false  "Filter by status"
// @Param        category  query  string   false  "Filter by category"
// @Param        limit     query  integer  false  "Results per page (default: 20)"
// @Param        offset    query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  paginatedResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights [get]
func (h *Handler) listMyInsights(w http.ResponseWriter, r *http.Request) {
	email, ok := ownAddress(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	filter := knowledge.InsightFilter{
		// Insights are owned by email (see capture_insight and the 000031
		// migration), matching how memories are scoped below.
		CapturedBy: email,
		Status:     q.Get("status"),
		Category:   q.Get("category"),
		Limit:      intParam(r, paramLimit, knowledge.DefaultLimit),
		Offset:     intParam(r, paramOffset, 0),
	}

	insights, total, err := h.deps.InsightStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list insights")
		return
	}

	if insights == nil {
		insights = []knowledge.Insight{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data: insights, Total: total,
		Limit: filter.EffectiveLimit(), Offset: filter.Offset,
	})
}

// getMyInsightStats handles GET /api/v1/portal/knowledge/insights/stats.
//
// @Summary      Get my insight stats
// @Description  Returns aggregate statistics for the current user's insights.
// @Tags         Knowledge
// @Produce      json
// @Success      200  {object}  knowledge.InsightStats
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/stats [get]
func (h *Handler) getMyInsightStats(w http.ResponseWriter, r *http.Request) {
	email, ok := ownAddress(w, r)
	if !ok {
		return
	}

	stats, err := h.deps.InsightStore.Stats(r.Context(), knowledge.InsightFilter{
		// Owned by email, consistent with listMyInsights and capture_insight.
		CapturedBy: email,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query insight stats")
		return
	}

	writeJSON(w, http.StatusOK, stats)
}

// --- Memory handlers ---

// memoryStatsResponse holds aggregated memory statistics for a user.
type memoryStatsResponse struct {
	Total       int            `json:"total" example:"150"`
	ByDimension map[string]int `json:"by_dimension"`
	ByCategory  map[string]int `json:"by_category"`
	ByStatus    map[string]int `json:"by_status"`
}

// listMyMemories handles GET /api/v1/portal/memory/records.
//
// @Summary      List my memory records
// @Description  Returns paginated memory records for the current user with optional filtering.
// @Tags         Memory
// @Produce      json
// @Param        dimension  query  string   false  "Filter by dimension"
// @Param        category   query  string   false  "Filter by category"
// @Param        status     query  string   false  "Filter by status"
// @Param        source     query  string   false  "Filter by source"
// @Param        limit      query  integer  false  "Results per page (default: 20)"
// @Param        offset     query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  paginatedResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records [get]
func (h *Handler) listMyMemories(w http.ResponseWriter, r *http.Request) {
	email, ok := ownAddress(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	filter := memory.Filter{
		CreatedBy: email,
		Dimension: q.Get("dimension"),
		SinkClass: q.Get("sink_class"),
		Category:  q.Get("category"),
		Status:    q.Get("status"),
		Source:    q.Get("source"),
		Limit:     intParam(r, paramLimit, memory.DefaultLimit),
		Offset:    intParam(r, paramOffset, 0),
	}

	records, total, err := h.deps.MemoryStore.List(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list memory records")
		return
	}

	if records == nil {
		records = []memory.Record{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data: records, Total: total,
		Limit: filter.EffectiveLimit(), Offset: filter.Offset,
	})
}

// getMyMemoryStats handles GET /api/v1/portal/memory/records/stats.
//
// @Summary      Get my memory stats
// @Description  Returns aggregated memory statistics grouped by dimension, category, and status.
// @Tags         Memory
// @Produce      json
// @Success      200  {object}  memoryStatsResponse
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/stats [get]
func (h *Handler) getMyMemoryStats(w http.ResponseWriter, r *http.Request) {
	email, ok := ownAddress(w, r)
	if !ok {
		return
	}

	// Fetch all records for the user across all pages to build accurate stats.
	filter := memory.Filter{
		CreatedBy: email,
		Limit:     memory.MaxLimit,
	}

	stats := memoryStatsResponse{
		ByDimension: make(map[string]int),
		ByCategory:  make(map[string]int),
		ByStatus:    make(map[string]int),
	}

	for {
		records, total, err := h.deps.MemoryStore.List(r.Context(), filter)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to query memory stats")
			return
		}
		if stats.Total == 0 {
			stats.Total = total
		}
		for _, rec := range records {
			stats.ByDimension[rec.Dimension]++
			stats.ByCategory[rec.Category]++
			stats.ByStatus[rec.Status]++
		}
		if len(records) < memory.MaxLimit {
			break
		}
		filter.Offset += memory.MaxLimit
	}

	writeJSON(w, http.StatusOK, stats)
}

// scoredMemoryRecord is a memory record plus its search relevance score.
// The embedded record preserves the same JSON shape as the list endpoint,
// so the only addition the client sees is the "score" field.
type scoredMemoryRecord struct {
	memory.Record
	Score float64 `json:"score"`
}

// scoredInsightRecord is an insight plus its search relevance score,
// embedding the insight to preserve the list endpoint's JSON shape.
type scoredInsightRecord struct {
	knowledge.Insight
	Score float64 `json:"score"`
}

// searchMyMemories handles GET /api/v1/portal/memory/records/search.
//
// @Summary      Search my memory records
// @Description  Ranks the current user's memory records by relevance to q. Uses hybrid (semantic + lexical) ranking when an embedding provider is configured, falling back to lexical-only otherwise. Always scoped server-side to the requesting user.
// @Tags         Memory
// @Produce      json
// @Param        q          query  string   true   "Search query"
// @Param        dimension  query  string   false  "Filter by dimension"
// @Param        status     query  string   false  "Filter by status"
// @Param        limit      query  integer  false  "Max results (default: 20)"
// @Success      200  {object}  paginatedResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/memory/records/search [get]
func (h *Handler) searchMyMemories(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	// Email is the sole server-side scoping key. An empty email would make
	// scopeFilters omit the created_by predicate and return every user's
	// records, so fail closed rather than run an unscoped search (#516).
	if user.Email == "" {
		writeError(w, http.StatusForbidden, errSearchScopeRequired)
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get(paramQuery))
	if query == "" {
		writeError(w, http.StatusBadRequest, "query parameter 'q' is required")
		return
	}

	limit := intParam(r, paramLimit, memory.DefaultLimit)
	emb := h.embedSearchQuery(r.Context(), query)

	var (
		scored []memory.ScoredRecord
		err    error
	)
	if len(emb) > 0 {
		scored, err = h.deps.MemoryStore.HybridSearch(r.Context(), memory.HybridQuery{
			Embedding: emb,
			QueryText: query,
			CreatedBy: user.Email,
			Dimension: r.URL.Query().Get("dimension"),
			Status:    r.URL.Query().Get("status"),
			Limit:     limit,
		})
	} else {
		scored, err = h.deps.MemoryStore.LexicalSearch(r.Context(), memory.LexicalQuery{
			QueryText: query,
			CreatedBy: user.Email,
			Dimension: r.URL.Query().Get("dimension"),
			Status:    r.URL.Query().Get("status"),
			Limit:     limit,
		})
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to search memory records")
		return
	}

	scored = embedding.Results(query, scored, func(m *memory.ScoredRecord) (bool, float64) { return m.MeaningOnly, m.Score })
	results := make([]scoredMemoryRecord, 0, len(scored))
	for i := range scored {
		results = append(results, scoredMemoryRecord{Record: scored[i].Record, Score: scored[i].Score})
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data: results, Total: len(results), Limit: limit, Offset: 0,
	})
}

// searchMyInsights handles GET /api/v1/portal/knowledge/insights/search.
//
// @Summary      Search my knowledge insights
// @Description  Ranks the current user's knowledge insights by relevance to q. Uses hybrid (semantic + lexical) ranking when an embedding provider is configured, falling back to lexical-only otherwise. Always scoped server-side to the requesting user.
// @Tags         Knowledge
// @Produce      json
// @Param        q       query  string   true   "Search query"
// @Param        status  query  string   false  "Filter by insight status"
// @Param        limit   query  integer  false  "Max results (default: 20)"
// @Success      200  {object}  paginatedResponse
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge/insights/search [get]
func (h *Handler) searchMyInsights(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	// The route is only registered when the store implements InsightSearcher,
	// so this assertion holds; guard defensively regardless.
	if user.Email == "" {
		writeError(w, http.StatusForbidden, errSearchScopeRequired)
		return
	}

	searcher, ok := h.deps.InsightStore.(InsightSearcher)
	if !ok {
		writeError(w, http.StatusNotFound, "knowledge search not available")
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get(paramQuery))
	if query == "" {
		writeError(w, http.StatusBadRequest, "query parameter 'q' is required")
		return
	}

	limit := intParam(r, paramLimit, knowledge.DefaultLimit)
	scored, err := searcher.Search(r.Context(), knowledge.InsightSearchQuery{
		QueryText:  query,
		Embedding:  h.embedSearchQuery(r.Context(), query),
		CapturedBy: user.Email,
		Status:     r.URL.Query().Get("status"),
		Limit:      limit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to search insights")
		return
	}

	scored = embedding.Results(query, scored, func(i *knowledge.ScoredInsight) (bool, float64) { return i.MeaningOnly, i.Score })
	results := make([]scoredInsightRecord, 0, len(scored))
	for i := range scored {
		results = append(results, scoredInsightRecord{Insight: scored[i].Insight, Score: scored[i].Score})
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data: results, Total: len(results), Limit: limit, Offset: 0,
	})
}

// embedSearchQuery returns the query embedding for the portal's memory,
// knowledge, and asset relevance search, or nil to signal the lexical-only
// fallback. It delegates to embedding.EmbedForSearch so the portal and the
// agent surfaces (memory_recall, recall_insight) make one shared hybrid-vs-
// lexical decision and cannot drift.
func (h *Handler) embedSearchQuery(ctx context.Context, query string) []float32 {
	return embedding.EmbedForSearch(ctx, h.deps.EmbeddingProvider, query)
}

// --- Helpers ---

// statusResponse is a generic status response.
type statusResponse struct {
	Status string `json:"status" example:"updated"`
	// TableChanges is what a content write did to the tables registered over
	// the asset's file (#1536), one sentence per table, absent when there are
	// none. It is a change report rather than the `tables` a caller queries,
	// and is named apart from them for that reason (#1666).
	TableChanges []string `json:"table_changes,omitempty"`
}

// validateUpdateRequest validates the fields in an update request.
func validateUpdateRequest(updates AssetUpdate) error {
	if updates.MaxVersions != nil {
		if err := ValidateMaxVersions(*updates.MaxVersions); err != nil {
			return err
		}
	}
	if updates.Name != nil {
		if err := ValidateAssetName(*updates.Name); err != nil {
			return err
		}
	}
	if updates.Description != nil {
		if err := ValidateDescription(*updates.Description); err != nil {
			return err
		}
	}
	if updates.Tags != nil {
		if err := ValidateTags(updates.Tags); err != nil {
			return err
		}
	}
	return nil
}

func intParam(r *http.Request, name string, fallback int) int {
	v := r.URL.Query().Get(name)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

// sortParams reads the shared `sort` and `dir` listing parameters. The
// direction is upper-cased here so the wire vocabulary can stay lowercase
// (`dir=asc`) while the store compares against SortAsc/SortDesc; neither value
// is trusted past this point, because the store resolves both against its own
// allowlist before either reaches an ORDER BY clause.
func sortParams(r *http.Request) (sortBy, sortDir string) {
	q := r.URL.Query()
	return q.Get(paramSort), strings.ToUpper(q.Get(paramDir))
}

// changeSummaryFromHeader is what the request says about its change.
func changeSummaryFromHeader(r *http.Request, fallback string) string {
	return portaldomain.ChangeSummaryOf(r.Header.Get("X-Change-Summary"), fallback)
}

// GenerateShareToken generates a cryptographically random hex token for share
// links. Exported so out-of-package share creators (e.g. the export adapters)
// mint tokens with the same length and encoding as portal-issued shares.
func GenerateShareToken() (string, error) {
	return portaldomain.GenerateShareToken()
}

// canViewAsset checks owner, admin or any share access, writing an HTTP error on failure.
func (h *Handler) canViewAsset(w http.ResponseWriter, r *http.Request, assetID string, asset *Asset, user *User) bool {
	granted, err := h.access.AssetViewGrant(r.Context(), assetID, asset, user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check share access")
		return false
	}
	if !granted {
		writeError(w, http.StatusForbidden, errAccessDenied)
	}
	return granted
}

// userCanViewAsset reports whether the user may view the asset without writing
// an HTTP response — the pure form of canViewAsset, for callers that resolve
// many entities in a loop.
func (h *Handler) userCanViewAsset(r *http.Request, assetID string, asset *Asset, user *User) bool {
	return h.access.CanViewAsset(r.Context(), assetID, asset, user)
}

// canEditAsset checks owner, admin, or editor share access, writing an HTTP
// error on failure.
func (h *Handler) canEditAsset(w http.ResponseWriter, r *http.Request, assetID string, asset *Asset, user *User) bool {
	if h.access.CanManageAsset(asset, user) {
		return true
	}
	perm, err := h.access.ResolveAssetPermission(r.Context(), assetID, user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check share access")
		return false
	}
	if access.GrantsEdit(perm) {
		return true
	}
	writeError(w, http.StatusForbidden, "only the owner or an editor can update this asset")
	return false
}

// copyAsset handles POST /api/v1/portal/assets/{id}/copy.
//
// @Summary      Copy asset
// @Description  Creates an independent copy of a shared asset in the current user's My Assets. The body is optional and names the copy; without one it has the name of the asset and "(copy)".
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        id    path  string       true   "Asset ID to copy"
// @Param        body  body  copyRequest  false  "What the copy is called"
// @Success      201  {object}  Asset
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      403  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      410  {object}  problemDetail
// @Failure      413  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/copy [post]
func (h *Handler) copyAsset(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	id := r.PathValue(pathKeyID)
	asset, err := h.deps.AssetStore.Get(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errAssetNotFound)
		return
	}

	if asset.DeletedAt != nil {
		writeError(w, http.StatusGone, errAssetDeleted)
		return
	}

	if !h.canViewAsset(w, r, id, asset, user) {
		return
	}

	if asset.SizeBytes > MaxContentUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "asset too large to copy")
		return
	}

	if h.deps.S3Client == nil {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	// A reader copies the version they are served, never a newer one (#2510).
	if asset, err = portaldomain.ServedFor(r.Context(), h.deps.VersionStore, asset, h.access.EditsAsset(r.Context(), asset, user)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read source content")
		return
	}
	name, ok := copyName(w, r, asset.Name)
	if !ok {
		return
	}
	newAsset, copyErr := h.performAssetCopy(r.Context(), asset, user, name)
	if copyErr != nil {
		writeError(w, copyErr.code, copyErr.msg)
		return
	}
	h.copyRefs(r.Context(), asset.ID, newAsset.ID, user)

	// The copy carries the source's whole provenance into its own row, which is
	// the point -- what the content was built from did not change. What goes
	// back over the wire is bounded like every other single asset read (#1623).
	newAsset.Provenance = portaldomain.BoundedProvenance(newAsset.Provenance, portaldomain.ProvenanceCapturesInline)

	writeJSON(w, http.StatusCreated, newAsset)
}

// copyRequest is the body of a copy, which may be left out.
type copyRequest struct {
	// Name is what the copy is called; without one, the name and "(copy)".
	Name string `json:"name,omitempty" example:"Weekly sales, my notes"`
}

// copyName is the name the request gives the copy of an asset called of. It
// writes the refusal of one that cannot be used.
func copyName(w http.ResponseWriter, r *http.Request, of string) (string, bool) {
	const mark = " (copy)"
	var req copyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCopyBody)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return "", false
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		letters := []rune(of)
		return string(letters[:min(len(letters), portaldomain.MaxNameLength-len(mark))]) + mark, true
	}
	if err := ValidateAssetName(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return name, true
}

// maxCopyBody bounds the body of a copy.
const maxCopyBody = 16 << 10

func (h *Handler) performAssetCopy(ctx context.Context, asset *Asset, user *User, name string) (*Asset, *httpError) {
	data, contentType, err := h.deps.S3Client.GetObject(ctx, asset.S3Bucket, asset.S3Key)
	if err != nil {
		return nil, &httpError{http.StatusInternalServerError, "failed to read source content"}
	}

	newID := uuid.New().String()
	newS3Key := portaldomain.AssetContentKey(h.deps.S3Prefix, user.UserID, newID, "", "")

	if err := h.deps.S3Client.PutObject(ctx, h.deps.S3Bucket, newS3Key, data, contentType); err != nil {
		return nil, &httpError{http.StatusServiceUnavailable, "failed to copy content"}
	}

	newAsset := Asset{
		ID:          newID,
		OwnerID:     user.UserID,
		OwnerEmail:  user.Email,
		Name:        name,
		Description: asset.Description,
		ContentType: asset.ContentType,
		S3Bucket:    h.deps.S3Bucket,
		S3Key:       newS3Key,
		SizeBytes:   int64(len(data)),
		Tags:        asset.Tags,
		Provenance:  asset.Provenance,
	}

	if err := h.deps.AssetStore.Insert(ctx, newAsset); err != nil {
		return nil, &httpError{http.StatusInternalServerError, "failed to create asset copy"}
	}

	if h.deps.VersionStore != nil {
		v1 := AssetVersion{
			ID:            uuid.New().String(),
			AssetID:       newID,
			S3Key:         newS3Key,
			S3Bucket:      h.deps.S3Bucket,
			ContentType:   contentType,
			SizeBytes:     int64(len(data)),
			CreatedBy:     user.Email,
			ChangeSummary: "Copied from " + asset.ID,
		}
		if _, err := h.deps.VersionStore.CreateVersion(ctx, v1); err != nil {
			slog.WarnContext(ctx, "failed to create initial version for copied asset", // #nosec G706 -- structured log, not user-facing
				"asset_id", newID, logKeyError, err)
		}
	}

	return &newAsset, nil
}

// createAssetRequest is the request body for creating an asset from inline content.
type createAssetRequest struct {
	Name        string   `json:"name" example:"My Prompt" validate:"required"`
	Description string   `json:"description,omitempty" example:"Saved from prompt library"`
	ContentType string   `json:"content_type" example:"text/markdown" validate:"required"`
	Content     string   `json:"content" example:"# Prompt content" validate:"required"`
	Tags        []string `json:"tags,omitempty"`
}

// validateCreateAssetRequest validates the request body and returns the
// normalized name and content type, or an httpError with the appropriate
// status code. Extracted from createAsset to keep its cyclomatic complexity
// within the project's ≤10 limit.
func validateCreateAssetRequest(req createAssetRequest) (name, contentType string, err *httpError) {
	name = strings.TrimSpace(req.Name)
	if vErr := ValidateAssetName(name); vErr != nil {
		return "", "", &httpError{http.StatusBadRequest, vErr.Error()}
	}
	if strings.TrimSpace(req.ContentType) == "" {
		return "", "", &httpError{http.StatusBadRequest, "content_type is required"}
	}
	if req.Content == "" {
		return "", "", &httpError{http.StatusBadRequest, "content is required"}
	}
	// Detection runs before the allowlist check, so a caller that declared a
	// generic type is admitted or refused on what the content actually is —
	// the same type the asset will be stored and rendered under. The check
	// itself is ValidateContentType, shared with the tool paths.
	contentType = ResolveContentType(req.ContentType, []byte(req.Content))
	if vErr := ValidateContentType(contentType); vErr != nil {
		return "", "", &httpError{http.StatusUnsupportedMediaType, vErr.Error()}
	}
	if int64(len(req.Content)) > MaxContentUploadBytes {
		return "", "", &httpError{http.StatusRequestEntityTooLarge, "content exceeds 10 MB limit"}
	}
	if vErr := sourcecheck.Check(contentType, req.Content); vErr != nil {
		return "", "", &httpError{http.StatusUnprocessableEntity, vErr.Error()}
	}
	if vErr := ValidateDescription(strings.TrimSpace(req.Description)); vErr != nil {
		return "", "", &httpError{http.StatusBadRequest, vErr.Error()}
	}
	if vErr := ValidateTags(req.Tags); vErr != nil {
		return "", "", &httpError{http.StatusBadRequest, vErr.Error()}
	}
	return name, contentType, nil
}

// createAsset handles POST /api/v1/portal/assets.
//
// @Summary      Create asset from inline content
// @Description  Creates a new asset by uploading inline text content (markdown, HTML, SVG, JSON, etc.). Use this to snapshot generated content into the asset portal without going through the MCP save_asset tool.
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        body  body  createAssetRequest  true  "Asset content and metadata"
// @Success      201  {object}  Asset
// @Failure      400  {object}  problemDetail
// @Failure      401  {object}  problemDetail
// @Failure      413  {object}  problemDetail
// @Failure      415  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Failure      503  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets [post]
func (h *Handler) createAsset(w http.ResponseWriter, r *http.Request) {
	user := GetUser(r.Context())
	if user == nil {
		writeError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	var req createAssetRequest
	// LimitReader cap = content cap + 64 KB headroom for JSON wrapper and metadata
	// (name 255 + description 2000 + 20×100 tags + JSON keys/quotes ≈ ~5 KB worst-case).
	// Without sufficient headroom, a legitimate near-cap content with max metadata
	// would be truncated mid-JSON and return 400 instead of either 201 or 413.
	if err := json.NewDecoder(io.LimitReader(r.Body, MaxContentUploadBytes+64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	name, ct, verr := validateCreateAssetRequest(req)
	if verr != nil {
		writeError(w, verr.code, verr.msg)
		return
	}

	if !h.versionedStorageReady() {
		writeError(w, http.StatusServiceUnavailable, errStorageNotReady)
		return
	}

	ctx := r.Context()
	newID := uuid.New().String()
	s3Key := portaldomain.AssetContentKey(h.deps.S3Prefix, user.UserID, newID, "", ExtensionForContentType(ct))
	data := []byte(req.Content)

	if err := h.deps.S3Client.PutObject(ctx, h.deps.S3Bucket, s3Key, data, ct); err != nil {
		writeError(w, http.StatusServiceUnavailable, "failed to upload content")
		return
	}

	tags := append([]string(nil), req.Tags...)
	newAsset := Asset{
		ID:          newID,
		OwnerID:     user.UserID,
		OwnerEmail:  user.Email,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		ContentType: ct,
		S3Bucket:    h.deps.S3Bucket,
		S3Key:       s3Key,
		SizeBytes:   int64(len(data)),
		Tags:        tags,
	}

	if err := h.deps.AssetStore.Insert(ctx, newAsset); err != nil {
		h.cleanupOrphanedS3(ctx, h.deps.S3Bucket, s3Key)
		writeError(w, http.StatusInternalServerError, "failed to create asset")
		return
	}

	v1 := AssetVersion{
		ID:            uuid.New().String(),
		AssetID:       newID,
		S3Key:         s3Key,
		S3Bucket:      h.deps.S3Bucket,
		ContentType:   ct,
		SizeBytes:     int64(len(data)),
		CreatedBy:     user.Email,
		ChangeSummary: "Initial version",
	}
	if _, err := h.deps.VersionStore.CreateVersion(ctx, v1); err != nil {
		slog.Warn("failed to create initial version for new asset", // #nosec G706 -- structured log, not user-facing
			"asset_id", newID, logKeyError, err)
	}

	writeJSON(w, http.StatusCreated, newAsset)
}

// sharingAllowed reports whether user may create a share: an administrator
// always, anyone else unless their persona withholds it (#2241).
func (h *Handler) sharingAllowed(user *User) bool {
	if user == nil {
		return false
	}
	if h.access.IsAdmin(user) || h.deps.PersonaResolver == nil {
		return true
	}
	info := h.deps.PersonaResolver(user.Roles)
	return info == nil || !info.SharingDenied
}
