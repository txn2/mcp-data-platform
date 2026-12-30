package portalstore

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/bucketsource"
	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceholds"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcelimits"
	"github.com/txn2/mcp-data-platform/internal/platform/resourceupload"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// ResourceWriteDeps is what the portal layer's resource writes are assembled
// from once the managed-resource layer exists: its store and blob client, the
// resources.managed settings they honor, the platform's MCP re-registration
// callbacks, and the prompt attachments a delete counts.
type ResourceWriteDeps struct {
	Store       resource.Store
	Blobs       resource.S3Client
	Bucket      string
	URIScheme   string
	MaxVersions int
	// Limits are the upload and extract limits in force, read on each use
	// (#3572); nil is the defaults.
	Limits *resourcelimits.Limits
	// Buckets reads a bucket prefix as the caller, for an extract from one
	// (#2593); nil refuses it.
	Buckets *bucketsource.Access
	// Registered re-announces a written resource so resources/list_changed
	// reaches a client that already listed it; Unregistered takes a deleted
	// one out of that list.
	Registered   func(*resource.Resource)
	Unregistered func(uri string)
	Attachments  resourceholds.Attachments
	// Moves records a file manage_resource refiled (#2946).
	Moves resource.MoveRecorder
	// Deletes records each file manage_resource deleted (#3081).
	Deletes resourcewrite.DeleteRecorder
	// Trash keeps a deleted file for 30 days (#3349); nil deletes it for good.
	Trash resourcewrite.Trash
	// IndexPolicy decides how a written file is indexed for search (#2111).
	IndexPolicy *indexpolicy.Resolver
	// AdmitRevision judges each new version of a file before it is recorded
	// (#3595); nil judges none.
	AdmitRevision func(ctx context.Context, res *resource.Resource) error
}

// BindResourceWrites builds and binds everything that writes a managed resource
// on the portal layer's behalf: the writer behind manage_resource (#1487), the
// lander every export's resource destination uses (#1663), the extractor
// behind manage_resource extract (#1879), and the holds a delete is refused by
// (#1665).
//
// A deployment with no blob client gets no writer and binds nothing, and
// manage_resource says so. A blob client that cannot read by range gets no
// extractor, and extract says so.
func (h *Handle) BindResourceWrites(d ResourceWriteDeps) {
	// What a managed script reads from the library: a source named by
	// reference and the text a res: load names (#2113, #2114).
	if h != nil {
		h.sources = scriptsrc.New(d.Store, d.Blobs, d.Bucket, d.URIScheme)
		h.bindContentFiles()
	}
	deps := resourcewrite.Deps{
		Store: d.Store, Blobs: d.Blobs, Bucket: d.Bucket, URIScheme: d.URIScheme, MaxVersions: d.MaxVersions,
		Registered: d.Registered, Unregistered: d.Unregistered, IndexPolicy: d.IndexPolicy, Moves: d.Moves, Deletes: d.Deletes,
		Trash: d.Trash, AdmitRevision: d.AdmitRevision,
		// The same record the asset write funnels fill, so an agent's resource
		// write and its asset write name the same producer (#1569).
		Producers: h.Producers(),
	}
	w := resourcewrite.New(deps)
	if w == nil {
		return
	}
	h.BindResourceWriter(w)
	h.bindUploadLinks(w, d)
	lander := resourcewrite.NewLander(resourcewrite.LanderDeps{Writer: w, MaxUploadBytes: d.Limits.MaxUploadBytes})
	// The follower reaches the registrar the composition root binds onto the
	// asset toolkit later.
	lander.SetTableFollower(h.FollowResourceTables)
	h.BindResourceLander(lander)
	ranges, _ := d.Blobs.(resourcewrite.RangeReader)
	if x := resourcewrite.NewExtractor(resourcewrite.ExtractorDeps{
		Lander: lander, Ranges: ranges, Limits: d.Limits.Extract, Buckets: d.Buckets,
	}); x != nil && h != nil && h.toolkit != nil {
		h.toolkit.SetResourceExtractor(extractorAdapter{x: x})
		if d.Buckets != nil {
			h.toolkit.SetPrefixExtractor(prefixAdapter{x: x})
		}
	}
	sites, _ := d.Store.(resourceholds.SiteMounts)
	h.BindResourceHolds(d.Attachments, sites)
}

// extractorAdapter carries an extraction across between the asset toolkit's
// types and the writer's. The two are the same fields, kept apart so the
// toolkit depends on no writer and the writer on no toolkit, the way
// holdReader keeps the delete's holds apart.
type extractorAdapter struct {
	x interface {
		ExtractArchive(ctx context.Context, req resourcewrite.Extraction, claims resource.Claims) (*resourcewrite.Extracted, error)
		MeasureArchive(ctx context.Context, req resourcewrite.Extraction, claims resource.Claims) (resourcewrite.Measure, error)
	}
}

// extraction is the writer's copy of the toolkit's request.
func extraction(req portalkit.ArchiveExtraction) resourcewrite.Extraction {
	return resourcewrite.Extraction{
		ArchiveID: req.ArchiveID, Scope: req.Scope, ScopeID: req.ScopeID, Path: req.Path,
		Members: req.Members, Filename: req.Filename, Replace: req.Replace,
		Description: req.Description, Tags: req.Tags, ChangeSummary: req.ChangeSummary, Index: req.Index,
		Types: req.Types,
	}
}

// MeasureArchive reads how large the extraction would be (#3141).
func (a extractorAdapter) MeasureArchive(
	ctx context.Context, req portalkit.ArchiveExtraction, claims resource.Claims,
) (portalkit.ArchiveMeasure, error) {
	m, err := a.x.MeasureArchive(ctx, extraction(req), claims)
	return portalkit.ArchiveMeasure{Members: m.Members, Bytes: m.Bytes}, err
}

// ExtractArchive runs the extraction and reports what it wrote, including on a
// failure part way through.
func (a extractorAdapter) ExtractArchive(
	ctx context.Context, req portalkit.ArchiveExtraction, claims resource.Claims,
) (*portalkit.ExtractedArchive, error) {
	out, err := a.x.ExtractArchive(ctx, extraction(req), claims)
	if out == nil {
		return nil, err
	}
	result := &portalkit.ExtractedArchive{
		Format: out.Format, Members: make([]portalkit.ExtractedMember, 0, len(out.Members)), Skipped: out.Skipped,
	}
	for _, m := range out.Members {
		result.Members = append(result.Members, portalkit.ExtractedMember{Member: m.Member, ResourceLanding: m.Landing})
	}
	return result, err
}

// prefixAdapter carries an extraction from a bucket prefix (#2593) across
// between the asset toolkit's types and the writer's, as extractorAdapter
// carries an archive's.
type prefixAdapter struct {
	x interface {
		ExtractPrefix(ctx context.Context, req resourcewrite.PrefixExtraction, claims resource.Claims) (*resourcewrite.Extracted, error)
		MeasurePrefix(ctx context.Context, req resourcewrite.PrefixExtraction) (resourcewrite.Measure, error)
	}
}

// MeasurePrefix lists the prefix and answers its size (#3141).
func (a prefixAdapter) MeasurePrefix(ctx context.Context, req portalkit.PrefixExtraction) (portalkit.ArchiveMeasure, error) {
	m, err := a.x.MeasurePrefix(ctx, prefixExtraction(req))
	return portalkit.ArchiveMeasure{Members: m.Members, Bytes: m.Bytes}, err
}

// prefixExtraction is the writer's form of an extraction from a bucket prefix.
func prefixExtraction(req portalkit.PrefixExtraction) resourcewrite.PrefixExtraction {
	return resourcewrite.PrefixExtraction{
		Source: bucketsource.Source{Connection: req.Source.Connection, Bucket: req.Source.Bucket, Prefix: req.Source.Prefix},
		Scope:  req.Scope, ScopeID: req.ScopeID, Path: req.Path, Replace: req.Replace,
		Description: req.Description, Tags: req.Tags, ChangeSummary: req.ChangeSummary, Index: req.Index,
	}
}

// ExtractPrefix runs the extraction and reports what it wrote, including on a
// failure part way through.
func (a prefixAdapter) ExtractPrefix(
	ctx context.Context, req portalkit.PrefixExtraction, claims resource.Claims,
) (*portalkit.ExtractedArchive, error) {
	out, err := a.x.ExtractPrefix(ctx, prefixExtraction(req), claims)
	if out == nil {
		return nil, err
	}
	result := &portalkit.ExtractedArchive{Format: out.Format, Members: make([]portalkit.ExtractedMember, 0, len(out.Members)), Skipped: out.Skipped}
	for _, m := range out.Members {
		result.Members = append(result.Members, portalkit.ExtractedMember{Member: m.Member, ResourceLanding: m.Landing})
	}
	return result, err
}

// ResourceSources reads the managed-resource text a managed script is made
// from, or nil before the library is bound or on a deployment with none.
func (h *Handle) ResourceSources() *scriptsrc.Reader {
	if h == nil {
		return nil
	}
	return h.sources
}

// bindContentFiles lets save_asset and manage_asset read content_ref (#2962).
func (h *Handle) bindContentFiles() {
	if h.toolkit == nil || h.sources == nil {
		return
	}
	h.toolkit.SetContentFiles(func(ctx context.Context, ref string, limit int64) (string, error) {
		return h.sources.Source(ctx, ref, resourcewrite.CallerClaims(ctx), limit)
	})
	// manage_asset's content actions on a resource read its text here (#3088).
	h.toolkit.SetResourceTexts(h.sources)
}

// bindUploadLinks gives manage_resource action=upload_link its issuer and the
// upload route its service (#2639), over the writer manage_resource writes
// through, so a link's write is checked as a create is.
func (h *Handle) bindUploadLinks(w *resourcewrite.Writer, d ResourceWriteDeps) {
	store := resourceupload.NewStore(h.dbOrNil())
	if store == nil || h.toolkit == nil {
		return
	}
	base := h.baseURL
	h.uploadLinks = &resourceupload.Service{Store: store, Writer: w, BaseURL: func() string { return base }, MaxUploadBytes: d.Limits.MaxUploadBytes}
	h.toolkit.SetUploadLinks(h.uploadLinks)
}

func (h *Handle) dbOrNil() *sql.DB {
	if h == nil {
		return nil
	}
	return h.db
}
