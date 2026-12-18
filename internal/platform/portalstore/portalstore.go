// Package portalstore assembles the asset-portal store layer behind one Handle:
// the five Postgres stores (asset, share, version, collection, thread), the
// knowledge-page store, the S3 blob backend, and the save/manage-asset
// toolkit built on top of them.
//
// Construction takes explicit inputs — a *sql.DB, the resolved portal.S3Client
// (or nil for database-only mode), the embedding.Provider that powers ranked
// asset search, and the toolkit's Config knobs — so the subsystem is
// constructible and testable without a Platform. It imports pkg/portal,
// pkg/portal/knowledgepage, and pkg/toolkits/portal, never pkg/platform. The
// *sql.DB and embedding.Provider back many other subsystems, so they stay owned
// by Platform and are passed in rather than owned here.
//
// Toolkit registration stays a Platform/registry concern: New builds the
// toolkit and exposes it via Toolkit() for Platform to register into the shared
// toolkit registry. The only resource this package owns for shutdown is the S3
// client, closed via Close.
package portalstore

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/platform/assetindex"
	"github.com/txn2/mcp-data-platform/internal/platform/collectionindex"
	"github.com/txn2/mcp-data-platform/internal/platform/exportadapters"
	"github.com/txn2/mcp-data-platform/internal/platform/knowledgepageindex"
	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceholds"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceupload"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlinks"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefstore"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/assettags"
	"github.com/txn2/mcp-data-platform/internal/portal/assetverify"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// Config carries the portal-toolkit knobs the owner needs to build the
// save/manage-asset toolkit. The stores themselves need only the *sql.DB;
// these values shape the toolkit's blob addressing and asset limits.
type Config struct {
	// Name is the toolkit instance name (the platform passes its default).
	Name string

	// CaptureProvenance resolves which calls an asset write was built from,
	// passed straight through to the asset toolkit (#1320). Nil in a
	// deployment with no audit log to read.
	CaptureProvenance portal.ProvenanceCapturer
	// S3Bucket / S3Prefix address the portal's blob backend; empty in
	// database-only mode (no S3 client).
	S3Bucket string
	S3Prefix string
	// BaseURL is the portal's public base URL used to render share links.
	BaseURL string
	// MaxContentSize caps asset content size in bytes (0 = no limit).
	MaxContentSize int
	// MaxVersions is the deployment's asset version-retention default, applying
	// to every asset that carries no override of its own. Nil selects the
	// platform default (100); 0 keeps every version.
	MaxVersions *int
	// MaxRefs is the per-asset reference cap the declaration path enforces
	// and the asset tools advertise (#2021). Zero selects the default.
	MaxRefs int
	// Directory is the known-users directory the toolkit's share action
	// resolves a recipient's name against (#1280). Nil leaves sharing working
	// by email address only.
	Directory portalkit.DirectoryReader
	// Personas answers whether a persona lets its people share (#2241) and
	// read an asset's earlier versions (#2290), for the asset toolkit.
	Personas *persona.Registry
	// Background is the runner a long extract runs on (#3141).
	Background func() exportasync.Runner
}

// Handle owns the assembled portal store layer: the six stores, the S3 blob
// backend, and the asset toolkit. The read accessors expose the stores +
// S3 client that Platform surfaces through its Portal* accessors (the admin
// REST handler and portal REST wiring) and that the cross-toolkit export wiring
// and search/enrichment provider assembly consume; Toolkit() exposes the
// asset toolkit for registration and as the memory thread linker. Close is
// the shutdown seam Platform wires into its own lifecycle (only the S3 client
// needs closing — the stores share Platform's *sql.DB, which Platform closes).
type Handle struct {
	// sources reads managed-resource text for managed scripts (#2113, #2114),
	// and db counts the scripts loading a file before it is deleted.
	sources *scriptsrc.Reader
	db      *sql.DB
	// uploadLinks issues and files upload links (#2639), naming baseURL,
	// the portal's public origin.
	uploadLinks *resourceupload.Service
	baseURL     string
	assetStore  portal.AssetStore
	shareStore  portal.ShareStore
	// sharingAllowed is the persona permission an export's share link is
	// held to (#2241).
	sharingAllowed     func(persona string) bool
	versionStore       portal.VersionStore
	collectionStore    portal.CollectionStore
	threadStore        portal.ThreadStore
	knowledgePageStore knowledgepage.Store
	s3Client           portal.S3Client
	contentRefs        assetrefs.Store
	// producers is the record of what wrote each asset and each managed
	// resource (#1569), written by the asset and version stores above and read
	// by the portal's producer surfaces from both ends. Nil on a Handle with
	// no database, where nothing is recorded and every surface reports none.
	producers producedby.Store
	declarer  *assetrefs.Declarer
	toolkit   *portalkit.Toolkit
	// notices assembles a caller's session-start digest from the asset, share
	// and thread stores above plus its own watermark table (#1278). Set only by
	// New, which has the *sql.DB the watermark needs; a Handle assembled from
	// injected stores carries none and reports no notices.
	notices *notices.Handle
	// indexProducers are the write-path index-job producers the Postgres
	// stores were built with, exposed for the index-jobs queue to bind once it
	// exists. Empty when the Handle was assembled from injected stores
	// (NewFromStores), which own their own indexing arrangements.
	indexProducers []*indexjobs.Producer
	// landing is the managed-resource destination the export tools write
	// through when a call names one (#1663). It is held here, and not by the
	// caller, for the reason BindResourceWriter is: the export tools are
	// assembled with this layer and the managed-resource layer is built after
	// it, so what they are given has to be a holder that is bound later.
	landing *resourcewrite.Ref
}

// Stores bundles the six store implementations and the S3 blob client the
// Handle owns. New builds these from a *sql.DB; NewFromStores assembles a Handle
// from already-built implementations — the path New itself delegates to after
// constructing the Postgres stores, and the seam that lets callers (and tests)
// inject their own store implementations without a database.
type Stores struct {
	Asset         portal.AssetStore
	Share         portal.ShareStore
	Version       portal.VersionStore
	Collection    portal.CollectionStore
	Thread        portal.ThreadStore
	KnowledgePage knowledgepage.Store
	S3Client      portal.S3Client
	// ContentRefs records the managed resources an asset's content
	// references (#1474). Nil on a Handle assembled without a database, which
	// leaves every surface that would declare a reference refusing to.
	ContentRefs assetrefs.Store
	// Producers records what wrote each asset and each managed resource
	// (#1569). It is handed to the asset and version stores as well, so the
	// same record the surfaces read is the one those write funnels fill. Nil
	// on a Handle assembled without a database.
	Producers producedby.Store
}

// New assembles the six Postgres-backed stores and the asset toolkit from an
// explicit *sql.DB, the resolved S3 client (nil for database-only mode), the
// embedding provider, and the toolkit Config. It returns nil when db is nil:
// the portal is a no-op without a database, matching the platform precondition.
func New(db *sql.DB, s3Client portal.S3Client, embedder embedding.Provider, cfg Config) *Handle {
	if db == nil {
		return nil
	}
	// One write-path index-job producer per indexed kind, handed to the store
	// that writes that kind and left unbound until the index-jobs queue is
	// assembled (it is built after this layer, from it). Until then — and on a
	// deployment with no queue at all — the stores' notify calls are no-ops and
	// the reconciler remains the only path to the index (#1256).
	assets := indexjobs.NewProducer(assetindex.SourceKind)
	collections := indexjobs.NewProducer(collectionindex.SourceKind)
	pages := indexjobs.NewProducer(knowledgepageindex.SourceKind)

	// One producer record, written by the asset, version and collection write
	// funnels and read by the surfaces that ask what produced a file and what a
	// script has written.
	producers := producedby.NewPostgres(db)

	h := NewFromStores(Stores{
		Asset: portal.NewPostgresAssetStore(db, producers, indexjobs.WithProducer(assets)),
		Share: portal.NewPostgresShareStore(db),
		// Every version written records the assets its content links to
		// (#2432), whichever path wrote it.
		Version: assetlinks.NewIndexed(
			portal.NewPostgresVersionStore(db, s3Client, cfg.MaxVersions, producers), assetlinks.New(db), s3Client),
		Collection:    portal.NewPostgresCollectionStore(db, producers, indexjobs.WithProducer(collections)),
		Thread:        portal.NewPostgresThreadStore(db),
		KnowledgePage: knowledgepage.NewPostgresStore(db, indexjobs.WithProducer(pages)),
		S3Client:      s3Client,
		ContentRefs:   assetrefstore.New(db),
		Producers:     producers,
	}, embedder, cfg)
	h.indexProducers = []*indexjobs.Producer{assets, collections, pages}
	// What save_asset reports beside a save (#2508): the existing tags a new
	// one is a variant of, and the assets that look like the same work.
	h.toolkit.SetSaveHints(assettags.New(db), assetsimilar.New(db))
	// The briefing names the caller's failing automations (#1934), read
	// straight from the script tables: a store over the pool, as the HTTP
	// mounts build their own.
	h.notices = notices.New(db, h.assetStore, h.shareStore, h.threadStore, scriptstore.New(db))
	h.db = db
	// An asset's status and Verified badge (#2502, #2503), written by
	// save_asset and manage_asset through the same stores the portal uses.
	h.toolkit.SetMarks(portalkit.Marks{
		Status: assetstatus.New(db), Verify: assetverify.New(db), VerifyAllowed: cfg.Personas.VerifyAllowed,
	})
	return h
}

// NewFromStores assembles the Handle and its asset toolkit from already-built
// store implementations. New delegates here after constructing the Postgres
// stores; it is also the entry point for assembling a Handle over injected store
// implementations (fakes or alternative backends) without a *sql.DB.
func NewFromStores(s Stores, embedder embedding.Provider, cfg Config) *Handle {
	h := &Handle{
		baseURL:            cfg.BaseURL,
		assetStore:         s.Asset,
		shareStore:         s.Share,
		versionStore:       s.Version,
		collectionStore:    s.Collection,
		threadStore:        s.Thread,
		knowledgePageStore: s.KnowledgePage,
		s3Client:           s.S3Client,
		contentRefs:        s.ContentRefs,
		producers:          s.Producers,
		landing:            &resourcewrite.Ref{},
	}
	// The declaration path is built here, over the two stores it checks
	// against, so an asset reference works on a deployment with no
	// managed-resource layer at all; BindResources adds that layer when there
	// is one (#1488).
	h.sharingAllowed = cfg.Personas.SharingAllowed
	h.declarer = assetrefs.NewDeclarer(h.contentRefs, h.assetStore).WithMax(cfg.MaxRefs)
	h.toolkit = portalkit.New(portalkit.Config{
		Name:            cfg.Name,
		AssetStore:      h.assetStore,
		ShareStore:      h.shareStore,
		VersionStore:    h.versionStore,
		CollectionStore: h.collectionStore,
		ThreadStore:     h.threadStore,
		S3Client:        h.s3Client,
		S3Bucket:        cfg.S3Bucket,
		S3Prefix:        cfg.S3Prefix,
		BaseURL:         cfg.BaseURL,
		MaxContentSize:  cfg.MaxContentSize,
		Embedder:        embedder,

		CaptureProvenance: cfg.CaptureProvenance,
		Directory:         cfg.Directory,
		SharingAllowed:    cfg.Personas.SharingAllowed,
		HistoryAllowed:    cfg.Personas.HistoryAllowed,
		ExternalRoles:     cfg.Personas.IsExternalRoles,
		Background:        cfg.Background,
	})
	h.toolkit.SetContentRefs(h.declarer)
	// manage_asset export files through the same lander the export tools
	// write through (#3001), bound once the resource layer exists.
	h.toolkit.SetExportLander(h.landing)
	return h
}

// BindSiteContent lets manage_asset read and edit a site's files (#2588).
func (h *Handle) BindSiteContent(c portalkit.SiteContent) {
	if h == nil || h.toolkit == nil {
		return
	}
	h.toolkit.SetSiteContent(c)
}

// Producers returns the record of what wrote each asset and each managed
// resource, or nil on a nil Handle. The portal's producer surfaces read it;
// the asset and version stores write it.
func (h *Handle) Producers() producedby.Store {
	if h == nil {
		return nil
	}
	return h.producers
}

// ContentRefs returns the store of the things assets reference, or nil on a
// nil Handle. The REST surfaces read it to rewrite served content; the asset
// toolkit writes it through the declarer built in NewFromStores.
func (h *Handle) ContentRefs() assetrefs.Store {
	if h == nil {
		return nil
	}
	return h.contentRefs
}

// BindResources gives the declaration path the managed-resource layer, which
// is what admits an mcp:// URI in a save (#1474).
//
// It is a setter rather than a Config field because that layer is assembled
// after this one: it needs the resource store, which does not exist when the
// portal toolkit is built. A Handle that is never bound still declares asset
// references (#1488) and refuses a resource URI rather than dropping it, which
// is the right answer for a deployment with no managed resources at all.
func (h *Handle) BindResources(resources assetrefs.Resources, scheme string) {
	if h == nil {
		return
	}
	h.declarer.BindResources(resources, scheme)
}

// BindForms gives the declaration path the endpoints, which is what admits
// an mcp:form:<endpoint> reference in a save (#2177). Like the resource
// layer, the endpoints are assembled after this one.
func (h *Handle) BindForms(forms assetrefs.Forms) {
	if h == nil || forms == nil {
		return
	}
	h.declarer.BindForms(forms)
}

// BindResourceWriter gives the asset toolkit the ability to write a managed
// resource, which is what puts manage_resource behind an agent and a scheduled
// script (#1487).
//
// It is a setter for the same reason BindResources is: the managed-resource
// layer is assembled after this one. A Handle that is never bound leaves
// manage_resource reporting that the deployment has no resource library rather
// than accepting a write that would go nowhere.
//
// The writer is an interface here and is built by the caller, which is what
// keeps a deployment with no resource layer from binding a nil one: the caller
// has a concrete writer to test for nil, and an untyped nil never reaches the
// toolkit.
func (h *Handle) BindResourceWriter(w portalkit.ResourceWriter) {
	if h == nil || h.toolkit == nil || w == nil {
		return
	}
	h.toolkit.SetResourceWriter(w)
}

// BindResourceHolds gives manage_resource's delete the answer to "what still
// points at this file?" (#1665).
//
// The two reverse lookups it is built from live in two layers: the asset
// references are this Handle's own store, and the prompt attachments are the
// prompt layer's, which is why that half arrives as an argument. A Handle that
// is never bound leaves a delete saying it cannot establish what depends on the
// file, which is the honest answer and not the same as "nothing does".
func (h *Handle) BindResourceHolds(attachments resourceholds.Attachments, sites resourceholds.SiteMounts) {
	if h == nil || h.toolkit == nil {
		return
	}
	h.toolkit.SetResourceHolds(holdReader{checker: resourceholds.New(resourceholds.Deps{
		Refs:        h.contentRefs,
		Attachments: attachments,
		Scripts:     resourceholds.ScriptPins{DB: h.db},
		Sites:       sites,
	})})
}

// holdReader adapts the checker's counts to the shape the asset toolkit
// publishes. The two types are the same three fields, kept apart so the checker
// depends on no toolkit and the toolkit depends on no reverse lookup.
type holdReader struct {
	checker *resourceholds.Checker
}

// ResourceHolds carries the checker's counts across into the toolkit's type.
func (h holdReader) ResourceHolds(ctx context.Context, resourceID string) (portalkit.ResourceHolds, error) {
	holds, err := h.checker.ResourceHolds(ctx, resourceID)
	if err != nil {
		return portalkit.ResourceHolds{}, err //nolint:wrapcheck // the checker's sentence names the lookup
	}
	return portalkit.ResourceHolds{
		Assets: holds.Assets, Prompts: holds.Prompts, Scripts: holds.Scripts, Sites: holds.Sites, More: holds.More,
	}, nil
}

// ResourceLanding is the managed-resource destination to hand an export tool at
// wiring time. It is the same holder for the life of the Handle, so a tool wired
// before the library exists lands in the library once it does.
//
// A nil Handle answers a nil holder, and a nil holder answers every landing with
// the reason there is no library, which is what a deployment with no portal and
// no resource layer has.
func (h *Handle) ResourceLanding() *resourcewrite.Ref {
	if h == nil {
		return nil
	}
	return h.landing
}

// BindResourceLander publishes the lander behind the holder above, once the
// managed-resource layer exists. Binding nothing leaves every resource
// destination answering that this deployment has no library.
func (h *Handle) BindResourceLander(l *resourcewrite.Lander) {
	if h == nil || h.landing == nil {
		return
	}
	h.landing.Bind(l)
}

// FollowAssetTables reports what a new version of an asset did to the tables
// registered over its file (#1536), through the registrar the asset toolkit
// was bound to. It is how a writer assembled before the registrar exists --
// the script runner -- reaches it: the toolkit is the one holder every write
// path can be given at construction, and the registrar is bound onto it by the
// composition root the way BindResourceWriter binds the resource writer. A
// Handle with no toolkit, or a toolkit never bound, reports nothing.
func (h *Handle) FollowAssetTables(ctx context.Context, assetID string, version int) []string {
	if h == nil || h.toolkit == nil {
		return nil
	}
	return h.toolkit.FollowAssetTables(ctx, assetID, version)
}

// FollowResourceTables is FollowAssetTables for a managed resource whose content
// was just replaced, reached the same way and for the same reason: an export
// landing in a managed resource (#1663) is assembled before the registrar
// exists. A Handle with no toolkit, or a toolkit never bound, reports nothing.
func (h *Handle) FollowResourceTables(ctx context.Context, resourceID string, version int) []string {
	if h == nil || h.toolkit == nil {
		return nil
	}
	return h.toolkit.FollowResourceTables(ctx, resourceID, version)
}

// AssetStore returns the portal asset store, or nil on a nil Handle (portal
// disabled or no database).
func (h *Handle) AssetStore() portal.AssetStore {
	if h == nil {
		return nil
	}
	return h.assetStore
}

// ShareStore returns the portal share store, or nil on a nil Handle.
func (h *Handle) ShareStore() portal.ShareStore {
	if h == nil {
		return nil
	}
	return h.shareStore
}

// ExportShareStore is the share store an export's create_public_link writes
// through: a share is created only for an administrator or a persona that
// allows sharing (#2241).
func (h *Handle) ExportShareStore() portal.ShareStore {
	if h == nil {
		return nil
	}
	return exportadapters.GatedShares(h.shareStore, h.sharingAllowed)
}

// VersionStore returns the portal version store, or nil on a nil Handle.
func (h *Handle) VersionStore() portal.VersionStore {
	if h == nil {
		return nil
	}
	return h.versionStore
}

// CollectionStore returns the portal collection store, or nil on a nil Handle.
func (h *Handle) CollectionStore() portal.CollectionStore {
	if h == nil {
		return nil
	}
	return h.collectionStore
}

// Notices returns the session-start notice digest assembler, or nil on a nil
// Handle or one assembled without a database. A nil assembler builds no digest,
// so callers need no guard of their own.
func (h *Handle) Notices() *notices.Handle {
	if h == nil {
		return nil
	}
	return h.notices
}

// ThreadStore returns the portal feedback-thread store, or nil on a nil Handle.
func (h *Handle) ThreadStore() portal.ThreadStore {
	if h == nil {
		return nil
	}
	return h.threadStore
}

// KnowledgePageStore returns the canonical knowledge-page store, or nil on a
// nil Handle.
func (h *Handle) KnowledgePageStore() knowledgepage.Store {
	if h == nil {
		return nil
	}
	return h.knowledgePageStore
}

// IndexProducers returns the write-path index-job producers for the asset,
// collection and knowledge-page stores this Handle built, for the index-jobs
// queue to bind. Nil on a nil Handle or one assembled from injected stores; the
// result is a fresh slice, so a caller may append to it.
func (h *Handle) IndexProducers() []*indexjobs.Producer {
	if h == nil {
		return nil
	}
	return append([]*indexjobs.Producer(nil), h.indexProducers...)
}

// S3Client returns the portal S3 blob backend, or nil on a nil Handle or in
// database-only mode (no s3_connection configured).
func (h *Handle) S3Client() portal.S3Client {
	if h == nil {
		return nil
	}
	return h.s3Client
}

// SaveToolName re-exports the portal toolkit's save-tool name so Platform can
// configure provenance harvesting without importing pkg/toolkits/portal.
const SaveToolName = portalkit.SaveToolName

// Toolkit returns the save/manage-asset toolkit for Platform to register
// into the shared toolkit registry and to wire as the memory thread linker, or
// nil on a nil Handle.
func (h *Handle) Toolkit() *portalkit.Toolkit {
	if h == nil {
		return nil
	}
	return h.toolkit
}

// Close closes the S3 blob backend. No-op on a nil Handle or in database-only
// mode (no S3 client). The stores share Platform's *sql.DB, which Platform
// closes, so they are not closed here.
func (h *Handle) Close() error {
	if h == nil || h.s3Client == nil {
		return nil
	}
	slog.Debug("portalstore: closing portal S3 client")
	if err := h.s3Client.Close(); err != nil {
		return fmt.Errorf("portalstore: close S3 client: %w", err)
	}
	return nil
}
