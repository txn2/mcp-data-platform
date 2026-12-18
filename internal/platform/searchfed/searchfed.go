// Package searchfed assembles the universal, topology-free search federation
// behind one Handle: the knowledge.Router that federates every searchable
// source a caller can access, and the search toolkit that exposes it as the one
// discovery entry point (#645).
//
// Unlike the store-owning layers, this layer is a reader/aggregator: it owns no
// store. Its constructor takes explicit inputs — the searchable source
// handles/stores (memory store, knowledge insight store, portal
// knowledge-page/asset/thread stores, prompt store, managed resource store,
// managed script store), the semantic.Provider plus
// a catalog-enabled flag, the *registry.Registry, the shared embedding.Provider,
// the resolved search-timeout values, the persona connection boundary discovery
// enforces, and the toolkit instance name — performs
// the per-source provider selection (each source gated on existing and
// implementing the relevant searcher interface), builds the catalog
// LineageExpander and the knowledge.Router, and constructs the search toolkit.
// It imports pkg/knowledge, pkg/knowledge/federation, pkg/toolkits/search,
// pkg/toolkits/knowledge, pkg/semantic, pkg/memory, pkg/portal,
// pkg/portal/knowledgepage, pkg/prompt, pkg/script, pkg/registry, and
// pkg/embedding — never
// pkg/platform. Every federated store is owned by another subsystem and is
// passed in; the registry, embedding provider, and semantic provider are shared
// foundations passed in the same way.
//
// The provider count governs registration: with zero providers New returns a
// nil Handle, so the caller registers no search toolkit and a store-less
// deployment with no catalog, endpoints, or connections gets no search tool. The
// layer owns no background goroutine, so it needs no Stop/Close. Toolkit
// registration stays a caller/registry concern: New builds the toolkit and
// exposes it via Toolkit() for the caller to register into the shared toolkit
// registry; consumers read the router through Router().
package searchfed

import (
	"context"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/docread"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/tableavail"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/knowledge/federation"
	"github.com/txn2/mcp-data-platform/pkg/memory"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
	searchkit "github.com/txn2/mcp-data-platform/pkg/toolkits/search"
)

// Config carries the resolved inputs the owner needs to assemble the search
// federation. The caller translates its own config and source handles into this
// shape so this package stays free of the platform's config types.
type Config struct {
	// ToolkitName is the search toolkit instance name (the caller passes its
	// default).
	ToolkitName string

	// ProviderTimeout / EmbedTimeout are passed through to the router; 0 keeps
	// the router's built-in defaults.
	ProviderTimeout time.Duration
	EmbedTimeout    time.Duration

	// CatalogEnabled gates the catalog dataset search and the lineage
	// expander: they are added only when the platform catalog is the semantic
	// layer (a noop fallback would add an always-empty provider). Combined with
	// a non-nil SemanticProvider.
	CatalogEnabled bool
	// SemanticProvider backs the catalog dataset search and the lineage
	// expander; nil when no catalog is configured, leaving a plain entity
	// lookup.
	SemanticProvider semantic.Provider

	// CatalogIndex ranks the platform's own index of catalog dataset text on the
	// catalog provider's text path (#1131), so a fact applied to a description is
	// reachable from a topical query naming no entity. Nil (no database, or the
	// index disabled) leaves the catalog ranked by its own word search alone.
	CatalogIndex knowledge.CatalogIndexSearcher

	// PortalBaseURL is the deployment's public portal address, for the
	// portal_url a knowledge page hit and fetch carry (#3143).
	PortalBaseURL string

	// Source stores federated into the corpus. Each is gated on being non-nil and
	// implementing the relevant searcher interface, so a source that is absent (or
	// whose implementation is not searchable) contributes no provider.
	MemoryStore        memory.Store
	InsightStore       knowledgekit.InsightStore
	KnowledgePageStore knowledgepage.Store
	AssetStore         portal.AssetStore
	ThreadStore        portal.ThreadStore
	PromptStore        prompt.Store
	ResourceStore      resource.Store

	// ScriptStore federates managed scripts into the corpus (#1302). A script is
	// the platform's most reusable artifact — a solved process, reviewed and
	// often scheduled — and under the search-first gate an agent that cannot find
	// one through search cannot find it at all. Only the PostgreSQL store ranks,
	// so a store that cannot contributes no provider.
	ScriptStore script.Store

	// Producers, ShareStore and CollectionStore let a fetched script list what
	// it produced, naming only the files the caller can open (#2027). A nil
	// Producers lists nothing.
	Producers       producedby.Store
	ShareStore      portal.ShareStore
	CollectionStore portal.CollectionStore

	// CallCatalog federates the caller's own recorded data-access calls into
	// the corpus (#1321): the queries and API invocations they already ran,
	// with what each was for and what came of it. nil (no database) leaves the
	// source out entirely.
	CallCatalog knowledge.CallSearcher

	// Sessions federates the caller's own sessions into the corpus (#1322):
	// the units of work they ran, found by what their calls said they were
	// for. nil (no database, and so no audit history to derive a session from)
	// leaves the source out entirely.
	Sessions knowledge.SessionReader

	// Catalog dereferences the platform catalog's own references
	// (mcp:dataset:, mcp:column:, and the glossary, tag, domain and data
	// product forms, #1917), and searches its definitions. A dataset names its connection by instance; the
	// name a persona's connection rules match is resolved through Registry.
	// Nil (no database) leaves the source out.
	Catalog catalog.Store

	// CatalogCopies answers a fetch of a retired catalog entry with the
	// table's live one (#3039). Nil returns the entry as stored.
	CatalogCopies knowledge.CopyFollower

	// ResourceBlobs and ResourceBucket let the resources provider return a
	// resource's contents from `fetch`. Nil leaves fetch returning metadata
	// plus the canonical URI; it does not affect searchability.
	ResourceBlobs  knowledge.ResourceContentReader
	ResourceBucket string

	// ResourceDocs renders a fetched file into what a reader can use: text
	// drawn out of a PDF or an Office document, a picture handed over as it
	// is (#1657). Nil falls back to a reader with no PDF extractor bound,
	// which serves a PDF as its bytes.
	ResourceDocs *docread.Reader

	// ResourceReads audits resources dereferenced through fetch (#1014). Nil
	// when audit is disabled, which leaves fetch serving the same content
	// unrecorded.
	ResourceReads resource.ReadRecorder

	// PersonasForRoles resolves a caller's roles to every persona they BELONG TO.
	// The resources provider scopes persona-visible material on that membership
	// set rather than on the single resolved persona, which falls back to the
	// configured default persona for a caller whose roles match none. Nil leaves
	// the caller carrying only the resolved persona.
	PersonasForRoles func(roles []string) []string

	// VerifiableInsights marks a delivered insight as checkable (#1220): a search
	// hit or fetched record whose entity resolves through QueryProvider to an
	// available table names the table and connection one query would settle its
	// claim against. False (the operator opted out) leaves both payloads
	// unchanged, as does a QueryProvider that cannot resolve anything.
	VerifiableInsights bool
	// QueryProvider backs that resolution. Nil, or the noop fallback, leaves the
	// insights payloads unchanged; it is used for nothing else here.
	QueryProvider query.Provider

	// ConnectionScope is the persona connection boundary the topology sources
	// (catalog, connections, endpoints) apply to discovery, so a caller never sees
	// material belonging to a connection their persona could not reach (#1108).
	// Nil leaves those sources unfiltered, which is what a deployment with no
	// persona registry gets.
	ConnectionScope knowledge.ConnectionScope

	// Registry backs the registry-federated sources (API endpoints +
	// connections). Required: New walks it for endpoint searchers and connections
	// even when no store-backed source is present.
	Registry *registry.Registry
	// Embedding powers the router's intent embedding.
	Embedding embedding.Provider

	// Tools ranks the platform's own tools for the tools source (#2809); nil
	// leaves tools out of search.
	Tools knowledge.ToolRanker
}

// Handle owns the assembled search federation: the knowledge.Router and the
// search toolkit that exposes it. Router() backs both the search tool and any
// REST consumer; Toolkit() is registered by the caller into the shared toolkit
// registry. Both are nil on a nil Handle, which New returns when no source is
// searchable — so a store-less deployment registers no search tool. The layer
// owns no background goroutine, so there is no Stop/Close.
type Handle struct {
	router  *knowledge.Router
	toolkit *searchkit.Toolkit
}

// New assembles the router over every searchable source in cfg and builds the
// search toolkit. It returns nil when no provider is available: with zero
// providers there is no router and no toolkit to register, preserving the
// store-less no-op. Otherwise it wires the two search timeouts and logs "search
// enabled" with the provider count.
func New(cfg Config) *Handle {
	providers := storeProviders(cfg)
	providers = appendFederationProviders(cfg, providers)

	if len(providers) == 0 {
		return nil
	}

	// The lineage expander widens the entity path along catalog lineage (the old
	// memory_recall graph strategy) once per search, shared across every
	// entity-keyed provider; nil when no real catalog is configured, leaving a
	// plain entity lookup.
	var lineage knowledge.LineageExpander
	if cfg.CatalogEnabled && cfg.SemanticProvider != nil {
		lineage = knowledge.NewLineageExpander(cfg.SemanticProvider)
	}

	router := knowledge.NewRouter(cfg.Embedding, lineage, providers...)
	router.SetProviderTimeout(cfg.ProviderTimeout) // 0 keeps the default
	router.SetEmbedTimeout(cfg.EmbedTimeout)       // 0 keeps the default
	router.SetConnectionScope(cfg.ConnectionScope) // nil leaves discovery unfiltered

	tk := searchkit.New(cfg.ToolkitName, router)
	tk.SetPersonasForRoles(cfg.PersonasForRoles)
	h := &Handle{router: router, toolkit: tk}
	slog.Info("search enabled", "providers", len(providers))
	return h
}

// storeProviders builds the store-backed search providers (memory, insights,
// technical catalog, context documents, knowledge pages, prompts, assets,
// managed resources, feedback threads, and managed scripts), each added only
// when its backing source exists and
// implements the relevant searcher interface, so a no-database deployment adds
// none of them.
func storeProviders(cfg Config) []knowledge.Provider {
	var providers []knowledge.Provider

	if cfg.MemoryStore != nil {
		// Lineage expansion of the entity path is the router's job (it runs once
		// for every entity-keyed provider), so the memory provider takes the URN
		// set as given.
		providers = append(providers, knowledge.NewMemoryProvider(cfg.MemoryStore))
	}
	// Insights are searchable only through the memory-backed adapter; the legacy
	// SQL store and the noop store do not implement InsightSearcher (and so are
	// not SearchableInsightStores).
	if s, ok := cfg.InsightStore.(knowledgekit.SearchableInsightStore); ok {
		insights := knowledge.NewInsightsProvider(s)
		// A cache is wired only when it can actually resolve; the nil check is on
		// the concrete type because a nil *Cache in the interface would not read
		// as absent and would leave every search calling a resolver that can only
		// answer nothing.
		if c := tableavail.NewWithOptions(cfg.QueryProvider,
			tableavail.Options{Timeout: tableavail.DeliveryTimeout, SkipRowEstimate: true}); cfg.VerifiableInsights && c != nil {
			insights.SetVerifier(c)
		}
		providers = append(providers, insights)
	}
	// The catalog's datasets are searched only when the platform catalog is the
	// semantic layer (the noop fallback would add an always-empty provider).
	if cfg.CatalogEnabled && cfg.SemanticProvider != nil {
		datasets := knowledge.NewCatalogProvider(cfg.SemanticProvider)
		// The platform's own index of dataset text, when one is wired, leads the
		// catalog text path; the catalog's word search stays behind it.
		datasets.SetIndexSearcher(cfg.CatalogIndex)
		providers = append(providers, datasets)
	}
	return appendPortalStoreProviders(cfg, providers)
}

// appendPortalStoreProviders adds the providers whose backing store is a
// portal-owned corpus (knowledge pages, prompts, assets, managed resources,
// feedback threads). Each is gated the same way: the store must exist and
// implement the relevant searcher capability, so a store that cannot rank
// contributes nothing rather than an always-empty provider. Split from
// storeProviders to keep each within the cyclomatic budget.
func appendPortalStoreProviders(cfg Config, providers []knowledge.Provider) []knowledge.Provider {
	// Canonical knowledge pages (the internal-knowledge home for business
	// ontology) are shared and searchable over their full content.
	if s, ok := cfg.KnowledgePageStore.(knowledge.PageSearcher); ok {
		pages := knowledge.NewKnowledgePagesProvider(s)
		pages.SetReferenceOpener(pageReferenceOpener(cfg))
		pages.SetPortalBase(cfg.PortalBaseURL)
		providers = append(providers, pages)
	}
	// Prompts are searchable and fetchable through the postgres prompt store
	// (search + read-by-id, the two halves of search/fetch).
	if s, ok := cfg.PromptStore.(knowledge.PromptSearcher); ok {
		providers = append(providers, knowledge.NewPromptsProvider(s))
	}
	// Assets are searchable and fetchable only through the postgres asset store.
	if s, ok := cfg.AssetStore.(knowledge.AssetSearcher); ok {
		ap := knowledge.NewAssetsProvider(s)
		ap.SetProducerLookup(scriptProducedAsset(cfg.AssetStore))
		ap.SetShareLookup(sharedAsset(cfg.ShareStore))
		providers = append(providers, ap)
	}
	// Managed resources (human-uploaded reference material) join the corpus
	// through the postgres resource store, which is the only implementation that
	// can rank (#1012). Uploading one is publishing into a void unless search can
	// find it.
	if s, ok := cfg.ResourceStore.(knowledge.ResourceSearcher); ok {
		rp := knowledge.NewResourcesProvider(s, cfg.ResourceBlobs, cfg.ResourceBucket, cfg.ResourceDocs)
		rp.SetReadRecorder(cfg.ResourceReads)
		providers = append(providers, rp)
	}
	// Feedback threads complete the search corpus (#686): a caller's own feedback
	// becomes discoverable knowledge. Lexical and per-user (threads carry no
	// embedding).
	if s, ok := cfg.ThreadStore.(knowledge.ThreadSearcher); ok {
		providers = append(providers, knowledge.NewThreadsProvider(s))
	}
	return appendScriptProvider(cfg, providers)
}

// appendScriptProvider adds managed scripts to the corpus (#1302), gated the
// same way every store-backed source is: only a store that can rank and resolve
// a contract contributes a provider, so a deployment whose script store cannot
// (or that has none) adds nothing rather than an always-empty source.
func appendScriptProvider(cfg Config, providers []knowledge.Provider) []knowledge.Provider {
	if s, ok := cfg.ScriptStore.(knowledge.ScriptSearcher); ok {
		sp := knowledge.NewScriptsProvider(s)
		if o := newScriptOutputs(cfg); o != nil {
			sp.SetOutputs(o)
		}
		providers = append(providers, sp)
	}
	// Recorded calls (#1321). A query worth running again is knowledge, and
	// the search-first workflow only pays off if the last person's working
	// statement is among what search reaches.
	if cfg.CallCatalog != nil {
		providers = append(providers, knowledge.NewCallsProvider(cfg.CallCatalog))
	}
	if cfg.Catalog != nil {
		native := knowledge.NewNativeCatalogProvider(cfg.Catalog, catalogBound(cfg.Registry))
		native.SetCopyFollower(cfg.CatalogCopies)
		// A fetched table says whether and where it can be queried, through the
		// query provider's own read: the record keeps the row estimate a query is
		// sized by, and it keeps a negative answer with its reason.
		if cfg.QueryProvider != nil {
			native.SetAvailabilityResolver(cfg.QueryProvider)
		}
		// Glossary terms, glossary nodes, tags, domains and data products are
		// searched and fetched as entities in their own right (#1160). The
		// governance source is a sibling of the catalog rather than an arm of it,
		// so a definition is never crowded out of the display budget by a broad
		// dataset match.
		providers = append(providers, native,
			knowledge.NewGovernanceProvider(cfg.Catalog, catalogBound(cfg.Registry)))
	}
	return appendSessionProvider(cfg, providers)
}

// appendSessionProvider adds the caller's own sessions to the corpus (#1322).
// The call catalog is wired into it when one exists, so a recalled session's
// timeline says what each call was and what came of it; the type assertion is
// how the same catalog handle serves both sources without the owner passing it
// twice, and a catalog that cannot list leaves the timeline unannotated rather
// than absent.
func appendSessionProvider(cfg Config, providers []knowledge.Provider) []knowledge.Provider {
	if cfg.Sessions == nil {
		return providers
	}
	sp := knowledge.NewSessionsProvider(cfg.Sessions)
	if calls, ok := cfg.CallCatalog.(knowledge.SessionCallReader); ok {
		sp.SetCalls(calls)
	}
	return append(providers, sp)
}

// appendFederationProviders adds the registry-federated search sources (API
// endpoints and connections) to the store-backed providers. Both are in the
// default corpus (#645): an agent should discover a relevant endpoint or
// connection from one query without first knowing a gateway exists.
func appendFederationProviders(cfg Config, providers []knowledge.Provider) []knowledge.Provider {
	// API endpoints aggregate the per-connection semantic ranking of every API
	// gateway toolkit.
	if searchers := federation.EndpointSearchers(cfg.Registry); len(searchers) > 0 {
		providers = append(providers, knowledge.NewEndpointsProvider(searchers...))
	}
	// Connections are the same set list_connections enumerates, surfaced by
	// relevance. Added whenever search will exist at all — when any other source
	// is present, or when at least one connection exists at startup — but never on
	// its own on a bare deployment with no other source and no connection, so such
	// a deployment still registers no search tool. The lister stays live, so once
	// registered, connections added later through the admin API are searchable.
	connLister := federation.NewConnectionLister(cfg.Registry)
	if len(providers) > 0 || len(connLister.Connections()) > 0 {
		conns := knowledge.NewConnectionsProvider(connLister)
		if cfg.Catalog != nil {
			conns.SetCatalogBrowser(cfg.Catalog)
		}
		providers = append(providers, conns)
	}
	// The platform's own tools answer capability questions ("publish a static
	// site") where agents already ask (#2809). Like connections, they do not
	// register search on their own.
	if cfg.Tools != nil && len(providers) > 0 {
		providers = append(providers, knowledge.NewToolsProvider(cfg.Tools))
	}
	return providers
}

// Router returns the unified search federation router, or nil on a nil Handle
// (no searchable source configured). Consumers read it to serve the same
// grouped, scope-enforced results as the search tool.
func (h *Handle) Router() *knowledge.Router {
	if h == nil {
		return nil
	}
	return h.router
}

// Toolkit returns the search toolkit for the caller to register into the shared
// toolkit registry, or nil on a nil Handle (no searchable source → no search
// tool).
func (h *Handle) Toolkit() *searchkit.Toolkit {
	if h == nil {
		return nil
	}
	return h.toolkit
}

// scriptProducedAsset builds the lookup the assets provider dereferences a
// run's own output through: whether this asset carries a producer row naming
// this script.
//
// The capability is asserted off the asset store rather than wired as another
// dependency, the same way the searcher itself is: the PostgreSQL store already
// holds the producer record it writes on every insert, and a store that does not
// implement the read leaves the provider serving what it always did.
//
// A store that cannot answer is treated as "no", the same way every other
// producer read on a serving path is: the relation is a record of what wrote a
// file, not an authority to be granted on a failed read.
func scriptProducedAsset(store portal.AssetStore) knowledge.ScriptProducerLookup {
	reader, ok := store.(knowledge.AssetProducerReader)
	if !ok {
		return nil
	}
	return func(ctx context.Context, assetID, scriptID string) bool {
		has, err := reader.AssetHasProducer(ctx, assetID, producedby.KindScript, scriptID)
		return err == nil && has
	}
}

// catalogBound resolves the connection a catalog reference names by instance
// to the name persona rules match, through the live registry. With no registry
// the instance name is used as it stands.
func catalogBound(reg *registry.Registry) knowledge.BoundName {
	if reg == nil {
		return nil
	}
	return connid.BoundByInstance(func() *connid.Resolver { return connid.NewResolver(reg.All(), nil) })
}
