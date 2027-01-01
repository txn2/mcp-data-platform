// Package portal provides the MCP toolkit for saving and managing
// AI-generated assets (JSX dashboards, HTML reports, SVG charts).
package portal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/exportasync"
	"github.com/txn2/mcp-data-platform/internal/exporttrunc"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/assettags"
	"github.com/txn2/mcp-data-platform/internal/portal/contentrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/internal/portal/toolschema"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/retiredcall"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/toolhelp"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Tool names registered by the portal toolkit. Exported because pkg/platform
// needs the save tool's name to configure provenance harvesting.
const (
	// SaveToolName is the name of the asset-save tool.
	SaveToolName = "save_asset"
	// ManageToolName is the name of the asset-management tool.
	ManageToolName = "manage_asset"
	// ManageTableToolName is the name of the table-registration tool. It is
	// not asset-keyed: it acts on any stored file a reference names, which is
	// why it is its own tool rather than a set of manage_asset actions.
	ManageTableToolName = "manage_table"
	// ManageResourceToolName is the name of the managed-resource write tool
	// (#1487). Like manage_table it is not asset-keyed: a managed resource is
	// its own kind of record, with its own scopes and its own version trail.
	ManageResourceToolName = "manage_resource"
)

const (
	feedbackToolName = "manage_feedback"

	// Prompt names registered by the portal toolkit.
	saveAssetPromptName  = "save-this-as-an-asset"
	showAssetsPromptName = "show-my-saved-assets"

	// idLength is the number of random bytes for asset IDs (32 hex chars).
	idLength = 16

	// defaultVersionListLimit is the default page size for version listing.
	defaultVersionListLimit = 50

	// validationFmt is the format string for wrapping validation errors.
	validationFmt = "validation: %w"

	// manage_asset action names. These are the values of the "action"
	// input field that select which sub-handler runs. Defined as
	// constants because the same string is referenced from the dispatch
	// table, error messages, and (potentially) tests.
	actionList             = "list"
	actionGet              = "get"
	actionUpdate           = "update"
	actionDelete           = "delete"
	actionListVersions     = "list_versions"
	actionRevert           = "revert"
	actionCreateCollection = "create_collection"
	actionListCollections  = "list_collections"
	actionGetCollection    = "get_collection"
	actionUpdateCollection = "update_collection"
	actionDeleteCollection = "delete_collection"
	actionSetSections      = "set_sections"
	actionSearch           = "search"
	// actionProvenance pages the captures a get leaves out (#1623).
	actionProvenance = "provenance"

	// Sharing actions (#1280). Sharing is owner authority, so all three are
	// refused for anyone but the asset's owner (and an admin).
	actionShare       = "share"
	actionListShares  = "list_shares"
	actionRevokeShare = "revoke_share"

	// manage_table action names (#1327, #1428). Registering puts a stored
	// CSV in a schema everyone granted the connection can read, so like
	// sharing it is owner authority.
	tableActionRegister   = "register"
	tableActionUnregister = "unregister"
	tableActionList       = "list"
	tableActionCheck      = "check"

	// manage_resource action names (#1487). Creating a managed resource is
	// scope authority, and replacing one's content is the authority to change
	// that file; neither is the authority to read it.
	resourceActionCreate  = "create"
	resourceActionReplace = "replace_content"
	// Reading an address and deleting what is at it round out the lifecycle
	// (#1665): without them a file can be written and never found by the path
	// it was written to, and never removed.
	resourceActionGet    = "get"
	resourceActionList   = "list"
	resourceActionDelete = "delete"
	// Extracting an archive's members is the way a delivered zip becomes
	// files a table can be registered over (#1879).
	resourceActionExtract = "extract"
	// Updating a file's name, description, tags and index policy is the
	// authority to change it, like a replacement (#2111).
	resourceActionUpdate = "update"

	// Content editing and navigation actions (#1033). These make the cost of
	// an edit proportional to the size of the edit rather than the size of
	// the document; the grammar is shared with manage_prompt via
	// pkg/textpatch.
	actionPatch      = "patch"
	actionLocate     = "locate"
	actionGetContent = "get_content"
	actionOutline    = "outline"
	actionStats      = "stats"
	actionDiff       = "diff"

	// manage_feedback action names (#618). Feedback is its own tool so agents can
	// discover it by name; these are the values of its "action" field.
	fbActionList              = "list"
	fbActionCreate            = "create"
	fbActionGet               = "get"
	fbActionReply             = "reply"
	fbActionResolve           = "resolve"
	fbActionRequestValidation = "request_validation"
	fbActionRespondValidation = "respond_validation"
	// fbActionEdit and fbActionDelete change one message (#2514).
	fbActionEdit   = "edit"
	fbActionDelete = "delete"
	// fbActionUpdate changes a topic of a project (#3597).
	fbActionUpdate = "update"
	// fbActionReport files a report to the platform's operator (#2891).
	fbActionReport = "report"

	// JSON field names used in MCP tool result payloads.
	fieldAssetID      = "asset_id"
	fieldCollectionID = "collection_id"
	fieldMessage      = "message"
	fieldTotal        = "total"
	fieldLimit        = "limit"
	fieldOffset       = "offset"

	// defaultChangeSummary labels a content version whose author supplied no
	// change_summary.
	defaultChangeSummary = "Content updated via MCP"

	// assetNotFoundHint is the corrective hint on an asset-not-found error.
	assetNotFoundHint = "Verify the asset_id; call manage_asset action=list to see your assets."

	// anonymousUserName is the fallback owner identifier when the request has
	// no authenticated user (no PlatformContext or empty user/email).
	anonymousUserName = "anonymous"
)

// saveAssetInput defines the input for save_asset.
type saveAssetInput struct {
	Name        string   `json:"name"`
	Content     string   `json:"content"`
	ContentType string   `json:"content_type"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Sources are the calls the agent says this asset was built from, cited
	// by call id or mcp:call: reference (#1320). Empty means the platform
	// takes the session's data calls since its previous capture.
	Sources []string `json:"sources,omitempty"`
	// References are the things this asset's content names (#1474, #1488): a
	// managed resource by its mcp:// URI, another asset by its mcp:asset:<id>
	// reference. Absent declares none.
	References []string `json:"references,omitempty"`
	// Status and StatusNote give the new asset a status (#2502); without them
	// it has none.
	statusArgs

	// ContentRef is a managed resource whose text is the content (#2962).
	ContentRef string `json:"content_ref,omitempty"`

	// contentStructured reports that content arrived as a JSON object or
	// array rather than a string (#2296); see decodeContent.
	contentStructured bool
}

// manageAssetInput defines the input for manage_asset.
type manageAssetInput struct {
	Action string `json:"action"`
	// Filter narrows list and list_collections to a project (#2990).
	linkfilter.Filter
	AssetID string `json:"asset_id,omitempty"`
	// AssetIDs applies update, delete or share to several assets at once
	// (#2507), each authorized as its own call is; AddTags and RemoveTags
	// change tags on update without replacing them.
	AssetIDs   []string `json:"asset_ids,omitempty"`
	Permanent  bool     `json:"permanent,omitempty"` // delete for good, not into Trash (#3357)
	AddTags    []string `json:"add_tags,omitempty"`
	RemoveTags []string `json:"remove_tags,omitempty"`
	Content    string   `json:"content,omitempty"`
	// ContentRef is a managed resource whose text is the content (#2962).
	ContentRef  string   `json:"content_ref,omitempty"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Scope and Owners narrow list and search to what the caller can open
	// (#2500): mine, shared or all, and the owner addresses an asset must
	// have one of.
	Scope  string   `json:"scope,omitempty"`
	Owners []string `json:"owners,omitempty"`
	// Starred narrows list and search to the assets the caller starred
	// (#3073), read from the caller's own stars only.
	Starred bool `json:"starred,omitempty"`
	// MaxVersions caps how many versions the asset keeps (update action).
	// Absent leaves the setting alone, null returns the asset to the
	// deployment default, 0 keeps every version, N keeps the newest N.
	MaxVersions  httpjson.OptionalInt `json:"max_versions"`
	ContentType  string               `json:"content_type,omitempty"`
	Limit        int                  `json:"limit,omitempty"`
	Version      int                  `json:"version,omitempty"`
	CollectionID string               `json:"collection_id,omitempty"`
	ViewID       string               `json:"view_id,omitempty"`
	Sections     []sectionInput       `json:"sections,omitempty"`
	Search       string               `json:"search,omitempty"`
	Offset       int                  `json:"offset,omitempty"`

	// Sources are the calls behind a content edit, cited by call id or
	// mcp:call: reference (#1320). Applies to the update and patch actions.
	Sources []string `json:"sources,omitempty"`

	// References declares what the asset's content names (#1474, #1488),
	// replacing whatever it referenced before. Applies to the update and patch
	// actions. Absent leaves the existing references alone; an empty list
	// removes every one of them.
	References []string `json:"references,omitempty"`

	// Query (search action) ranks the caller's assets by relevance to a
	// free-text query instead of the substring Search filter.
	Query string `json:"query,omitempty"`

	// Sharing arguments (#1280). Recipient names the person a share is
	// addressed to, by email or by a name resolved through the user
	// directory; leaving it empty asks for a link instead, whose audience is
	// AccessMode. ShareID selects the share revoke_share ends.
	Recipient string `json:"recipient,omitempty"`
	// Persona addresses a share to a persona instead of a person (#2906):
	// everyone whose roles resolve to it.
	Persona string `json:"persona,omitempty"`
	// Notify tells a share's recipients, as the portal's share dialog does:
	// nil (absent) and true tell them, false shares quietly (#2906).
	Notify     *bool  `json:"notify,omitempty"`
	Permission string `json:"permission,omitempty"`
	AccessMode string `json:"access_mode,omitempty"`
	ExpiresIn  string `json:"expires_in,omitempty"`
	ShareID    string `json:"share_id,omitempty"`

	// Content editing and navigation arguments (#1033). Edits carries the
	// ordered patch; the rest select what to read or search.
	Edits         []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion   int              `json:"base_version,omitempty"`
	DryRun        bool             `json:"dry_run,omitempty"`
	Verbose       bool             `json:"verbose,omitempty"`
	ChangeSummary string           `json:"change_summary,omitempty"`
	Find          string           `json:"find,omitempty"`
	Pattern       string           `json:"pattern,omitempty"`
	Section       string           `json:"section,omitempty"`
	Selector      string           `json:"selector,omitempty"`
	Occurrence    string           `json:"occurrence,omitempty"`
	LineStart     int              `json:"line_start,omitempty"`
	LineEnd       int              `json:"line_end,omitempty"`
	ContextBytes  int              `json:"context_bytes,omitempty"`
	ContextLines  *int             `json:"context_lines,omitempty"`
	FromVersion   int              `json:"from_version,omitempty"`
	ToVersion     int              `json:"to_version,omitempty"`

	// Status and StatusNote set the asset's status (update action, #2502).
	statusArgs
	// Size and Slide say what capture draws (#2980).
	captureArgs
	// Note and ExpiresAt describe a verification (verify action, #2503).
	Note      string `json:"note,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`

	// contentStructured reports that content arrived as a JSON object or
	// array rather than a string (#2296); see decodeContent.
	contentStructured bool
}

// manageFeedbackInput defines the input for manage_feedback (#618).
type manageFeedbackInput struct {
	Action       string `json:"action"`
	AssetID      string `json:"asset_id,omitempty"`
	CollectionID string `json:"collection_id,omitempty"`
	PromptID     string `json:"prompt_id,omitempty"`
	TargetType   string `json:"target_type,omitempty"`
	ThreadID     string `json:"thread_id,omitempty"`
	Body         string `json:"body,omitempty"`
	// EventID names the message edit and delete change (#2514).
	EventID string `json:"event_id,omitempty"`
	// Attachments are the files of the message create and reply write (#3595):
	// ids or references of managed resources the caller can open.
	Attachments []string `json:"attachments,omitempty"`

	// create (#2371): the knowledge page a thread may hang off, and the
	// thread's own fields as POST /api/v1/portal/threads takes them. Anchor
	// is a JSON object or a string holding one. A thread takes no title
	// (#2513), but for a topic of a project: it is its messages, and is listed by
	// its first one.
	KnowledgePageID string `json:"knowledge_page_id,omitempty"`
	// The topics of a project (#3597).
	ProjectID     string    `json:"project_id,omitempty"`
	Title         *string   `json:"title,omitempty"`
	Tags          *[]string `json:"tags,omitempty"`
	Query         string    `json:"query,omitempty"`
	Show          string    `json:"show,omitempty"`
	Pinned        *bool     `json:"pinned,omitempty"`
	Closed        *bool     `json:"closed,omitempty"`
	AnswerEventID *string   `json:"answer_event_id,omitempty"`
	WorkRef       string    `json:"work_ref,omitempty"`
	News          string    `json:"news,omitempty"`
	Kind          string    `json:"kind,omitempty"`
	Visibility    string    `json:"visibility,omitempty"`
	Anchor        any       `json:"anchor,omitempty"`
	TargetVersion int       `json:"target_version,omitempty"`

	// Filters for a targeted list.
	Status             string `json:"status,omitempty"`
	ValidationState    string `json:"validation_state,omitempty"`
	RequiresResolution *bool  `json:"requires_resolution,omitempty"`
	// Messages answers a targeted list with each thread's events (#3745).
	Messages bool `json:"messages,omitempty"`

	// respond_validation outcome.
	ValidationResult string `json:"validation_result,omitempty"`
	ValidationReason string `json:"validation_reason,omitempty"`

	Limit  int `json:"limit,omitempty"`
	Offset int `json:"offset,omitempty"`

	// action=report (#2820, #2891): a report to the platform's operator, in
	// structured fields rather than a body.
	TryingTo   string   `json:"trying_to,omitempty"`
	BlockedBy  string   `json:"blocked_by,omitempty"`
	Tool       string   `json:"tool,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
	Calls      []string `json:"calls,omitempty"`
	// action=report kind=improvement (#2885).
	Observed    string `json:"observed,omitempty"`
	Proposal    string `json:"proposal,omitempty"`
	Benefit     string `json:"benefit,omitempty"`
	BenefitKind string `json:"benefit_kind,omitempty"`
}

// sectionInput defines a collection section in MCP tool input.
type sectionInput struct {
	Title       string      `json:"title"`
	Description string      `json:"description,omitempty"`
	Items       []itemInput `json:"items"`
}

// itemInput defines a collection item in MCP tool input.
type itemInput struct {
	AssetID string `json:"asset_id"`
}

// saveAssetOutput is the success response for save_asset.
type saveAssetOutput struct {
	AssetID            string `json:"asset_id"`
	PortalURL          string `json:"portal_url,omitempty"`
	Message            string `json:"message"`
	ProvenanceCaptured bool   `json:"provenance_captured"`
	CallsRecorded      int    `json:"calls_recorded"`
	// ReferencesDeclared and ReferenceGrant report a declaration the save made
	// (#1474, #1488): how many things the content now references, and what
	// declaring them gave away. Both are omitted when the save declared none,
	// so a save that referenced nothing reads exactly as it did before.
	ReferencesDeclared int    `json:"references_declared,omitempty"`
	ReferenceGrant     string `json:"reference_grant,omitempty"`
	// UndeclaredReferences are the references the content names that the
	// save did not declare (#1875), each served as written and resolving to
	// nothing. Omitted when there are none.
	UndeclaredReferences []string `json:"undeclared_references,omitempty"`
	// UnnamedReferences are the declared references the content does not
	// name as written, which nothing in it is rewritten to serve (#2974).
	UnnamedReferences []string `json:"unnamed_references,omitempty"`
	// ExistingTags and SimilarAssets are what the save found already there
	// (#2508): tags on assets the caller can open that are a case or spelling
	// variant of one given, and assets the caller can open that look like the
	// same work. Omitted when there are none.
	ExistingTags  []assettags.Variant  `json:"existing_tags,omitempty"`
	SimilarAssets []assetsimilar.Match `json:"similar_assets,omitempty"`
}

// Config holds configuration for creating a portal toolkit.
type Config struct {
	Name            string
	AssetStore      portal.AssetStore
	ShareStore      portal.ShareStore
	VersionStore    portal.VersionStore
	CollectionStore portal.CollectionStore
	ThreadStore     portal.ThreadStore
	S3Client        portal.S3Client
	S3Bucket        string
	S3Prefix        string
	BaseURL         string
	MaxContentSize  int // max asset content size in bytes (0 = no limit)

	// Embedder embeds search queries for the ranked `search` action. When nil
	// or the noop placeholder, search degrades to lexical-only ranking (the
	// store decides via embedding.EmbedForSearch).
	Embedder embedding.Provider

	// CaptureProvenance resolves which calls an asset write was built from
	// (#1320). Injected by the platform, which owns the audit log the capture
	// is read from. Nil leaves an asset recording its session and owner but no
	// calls — what a deployment without audit gets.
	CaptureProvenance portal.ProvenanceCapturer

	// Directory resolves a person's name to their address for the share
	// action (#1280). Nil (no database, so no directory) leaves sharing
	// working by email address only.
	Directory DirectoryReader

	// SharingAllowed reports whether a persona lets its people share what
	// they own (#2241); the share action refuses a persona it denies. Nil
	// allows every persona.
	SharingAllowed func(persona string) bool

	// HistoryAllowed reports whether a persona lets its people read an
	// asset's earlier versions (#2290). Nil refuses every persona: only the
	// owner and an administrator read them.
	HistoryAllowed func(persona string) bool

	// ExternalRoles reports whether roles resolve to an external persona,
	// whose people an editor share holds to viewer, as in the portal (#2092,
	// #2975). Nil treats no one as external.
	ExternalRoles func(roles []string) bool

	// PersonasForRoles is every persona a caller's roles grant, the
	// memberships manage_resource reads a persona's library by, as
	// resources/list and fetch do (#3191). Nil reads by the persona the call
	// was authorized under alone.
	PersonasForRoles func(roles []string) []string

	// Background is the runner a long extract runs on (#3141), read when a
	// call needs it. Nil, or one answering nil, runs every extract in its call.
	Background func() exportasync.Runner
}

// DirectoryReader looks people up in the known-users directory. The share
// action only reads it, so this is the whole surface it takes, the same view
// the portal's share picker takes over the same store; pkg/user.Store
// implements it.
type DirectoryReader interface {
	List(ctx context.Context, filter user.Filter) ([]user.User, int, error)
}

// Toolkit implements the portal asset toolkit.
type Toolkit struct {
	name            string
	assetStore      portal.AssetStore
	shareStore      portal.ShareStore
	versionStore    portal.VersionStore
	collectionStore portal.CollectionStore
	threadStore     portal.ThreadStore
	s3Client        portal.S3Client
	s3Bucket        string
	s3Prefix        string
	baseURL         string
	maxContentSize  int
	embedder        embedding.Provider
	hints           *saveHints
	// notifier is installed by SetFeedbackNotifications, which the
	// composition root calls once the notification substrate exists; nil
	// (stdio deployments, no database) sends no share email. A thread's
	// notifications are the portal routes' own, which manage_feedback goes
	// through (#2908).
	notifier portal.Notifier
	// self is the platform's own HTTP handler, through which manage_feedback
	// opens a thread as its caller (#2371); see SetSelfHandler.
	self selfcall.Handler
	// platformFeedback is the service manage_feedback action=report posts
	// to (#2820), bound by the server once channels are assembled.
	platformFeedback atomic.Pointer[PlatformFeedback]
	actions          map[string]manageActionHandler
	feedbackActions  map[string]feedbackActionHandler
	// library is a person's recents, favorites and trash (#2504, #2509);
	// nil until SetLibrary, which leaves those actions unknown.
	library *libraryAccess
	// purger deletes assets and collections in Trash for good.
	purger Purger
	// views lists and runs saved views (#2505); nil until SetViews, which
	// leaves list_views and run_view unknown.
	views Views
	// publisher publishes an asset's versions to its readers (#2510); nil
	// leaves publish_version and unpublish unregistered.
	publisher Publisher
	// marks writes an asset's status and Verified badge (#2502, #2503).
	marks Marks

	captureProvenance portal.ProvenanceCapturer
	directory         DirectoryReader
	sharingAllowed    func(persona string) bool
	historyAllowed    func(persona string) bool
	personasForRoles  func(roles []string) []string
	externalRoles     func(roles []string) bool
	contentFiles      ContentFiles
	// contentRefs declares the managed resources an asset's content names.
	// Nil-safe: every method it is called through checks Available first.
	contentRefs *assetrefs.Declarer
	// tables registers a stored CSV as a query-engine table. Nil on a
	// deployment with no Trino connection carrying a scratch target, which
	// leaves manage_table reporting that rather than failing.
	tables TableRegistrar
	// resourceWriter creates managed resources and replaces their content
	// (#1487). Nil on a deployment with no managed-resource layer, which
	// leaves manage_resource reporting that rather than accepting a write
	// that would go nowhere.
	resourceWriter ResourceWriter
	// downloadLinks mints manage_resource action=download_link's links (#2847).
	downloadLinks DownloadLinks
	// resourceTexts reads a file's text for manage_resource's content
	// actions on it (#3088).
	resourceTexts ResourceTexts
	// exportLander files manage_asset action=export's file as a managed
	// resource (#3001): the one lander every export tool writes through.
	exportLander toolkit.ResourceLander
	// uploadLinks issues manage_resource action=upload_link's links (#2639).
	uploadLinks UploadLinks
	// resourceHolds answers what still points at a managed resource, which is
	// what a delete puts to its caller before it breaks anything (#1665). Nil
	// leaves a delete saying it cannot establish that rather than reporting
	// that nothing depends on the file.
	resourceHolds ResourceHoldReader
	folderSites   resourcebatch.FolderSites // names the sites a folder's move affects (#3570)
	// resourceExtractor writes an archive's members out as managed resources
	// (#1879). Nil leaves extract reporting that the deployment cannot.
	resourceExtractor ResourceExtractor
	// prefixExtractor writes a bucket prefix out as managed resources (#2593).
	prefixExtractor PrefixExtractor
	background      func() exportasync.Runner

	semanticProvider semantic.Provider
	queryProvider    query.Provider
}

// New creates a new portal toolkit.
func New(cfg Config) *Toolkit {
	assetStore := cfg.AssetStore
	if assetStore == nil {
		assetStore = portal.NewNoopAssetStore()
	}
	shareStore := cfg.ShareStore
	if shareStore == nil {
		shareStore = portal.NewNoopShareStore()
	}
	versionStore := cfg.VersionStore
	if versionStore == nil {
		versionStore = portal.NewNoopVersionStore()
	}
	collectionStore := cfg.CollectionStore
	if collectionStore == nil {
		collectionStore = portal.NewNoopCollectionStore()
	}
	tk := &Toolkit{
		name:            cfg.Name,
		assetStore:      assetStore,
		shareStore:      shareStore,
		versionStore:    versionStore,
		collectionStore: collectionStore,
		threadStore:     cfg.ThreadStore,
		s3Client:        cfg.S3Client,
		s3Bucket:        cfg.S3Bucket,
		s3Prefix:        cfg.S3Prefix,
		baseURL:         cfg.BaseURL,
		maxContentSize:  cfg.MaxContentSize,
		embedder:        cfg.Embedder,

		captureProvenance: cfg.CaptureProvenance,
		directory:         cfg.Directory,
		sharingAllowed:    cfg.SharingAllowed,
		historyAllowed:    cfg.HistoryAllowed,
		personasForRoles:  cfg.PersonasForRoles,
		externalRoles:     cfg.ExternalRoles,
		background:        cfg.Background,
	}
	tk.actions = tk.buildActions()
	tk.feedbackActions = tk.buildFeedbackActions()
	return tk
}

// Kind returns the toolkit kind.
func (*Toolkit) Kind() string { return "portal" }

// Name returns the toolkit instance name.
func (t *Toolkit) Name() string { return t.name }

// Connection returns the connection name for audit logging.
func (*Toolkit) Connection() string { return "" }

// saveToolDescription is the advertised description of the canonical
// save_asset tool.
const saveToolDescription = "Saves AI-generated content (JSX dashboard, HTML report, SVG chart, etc.) " +
	"to the asset portal as a versioned, viewable, shareable asset. " +
	"Save it here even when your own client offers an artifact, canvas or similar feature: nothing kept in " +
	"one vendor's chat can be found, shared, versioned or refreshed by the organization's other agents and " +
	"people (see mcp:knowledge_page:platform-why-assets-live-in-the-platform). " +
	"An HTML, JSX or SVG asset must fit a phone-width screen (375 CSS pixels) as well as a laptop: no fixed " +
	"page widths, wide tables in their own scrolling box, charts sized to their container (see " +
	"mcp:knowledge_page:platform-documents-that-fit-any-screen). " +
	"This is how every document is produced, whatever the user calls it: a PowerPoint, deck or slides is an " +
	"HTML presentation on the served slide runtime (see mcp:knowledge_page:platform-presentations), which " +
	"its page exports to PDF; a report, one pager, memo or markdown report is text/markdown or text/html; a " +
	"spreadsheet is text/csv. A chart, flow, mind map, roadmap, network or animation in a document is drawn " +
	"with a CDN library, not hand-drawn SVG (see mcp:knowledge_page:platform-visual-libraries). There is no local file system to build a file in and nothing to install, and " +
	"object storage is not where a document goes. When the user's word names a format this does not " +
	"produce (a .pptx, an .xlsx), say what you are making instead, then make it. " +
	"In an HTML, JSX or Markdown asset, a link to a website (http:, https:) or an email address (mailto:) " +
	"opens in a new tab when the reader clicks it, as does window.open with one; write ordinary links. " +
	"Other schemes do not open. " +
	"To link another saved asset, write mcp:asset:<id> as the link target (<a href=\"mcp:asset:<id>\">, " +
	"[text](mcp:asset:<id>)): the portal opens that asset's page when the reader clicks. A link grants the " +
	"reader no access; a reader who cannot open the target sees the request-access page. " +
	"An optional status tells readers how far along the asset is: draft, published, or deprecated with a " +
	"status_note saying what replaced it. A status is informational and changes no access. " +
	"Reuse the tags the library already has: the result's existing_tags names any existing tag close to one " +
	"you gave (Finance for finance, finance-report for finance-reports); correct yours with manage_asset " +
	"update unless it is meant to differ. Check similar_assets before leaving a near-duplicate: it names " +
	"assets the person can open that look like the same work; tell them, and offer to save a new version " +
	"of that asset instead. " +
	"IMPORTANT: When creating content that should be saved, call this tool directly with the content " +
	"rather than first outputting it to the conversation and then saving separately - " +
	"this avoids regenerating the whole asset. " +
	"Automatically captures provenance (which tool calls produced this asset)."

// manageToolDescription is the advertised description of the canonical
// manage_asset tool.
const manageToolDescription = "Manages saved assets and collections. " +
	"Asset actions: list, get, update, delete, list_versions, revert, search, provenance. " +
	"Content actions: patch, locate, get_content, outline, stats, diff. " +
	"Sharing actions: share, list_shares, revoke_share. " +
	"Collection actions: create_collection, list_collections, get_collection, " +
	"update_collection, delete_collection, set_sections. " +
	"Library actions: list_recents (what you opened in the portal, newest first), " +
	"list_favorites (what you starred), list_trash (what you deleted, with the day each is purged) " +
	"and restore (asset_id or collection_id back out of the trash with its shares and collection places); a delete with permanent=true deletes for good. " +
	"Views: list_views (your saved views and the ones shared with you) and run_view (view_id, limit, offset) " +
	"return the assets a view's filters match that you can open, with counts per status and per tag, " +
	"the same rows the portal shows you for it. " +
	"Bulk: update, delete, share and revoke_share take asset_ids (up to 500) in place of asset_id, each asset checked as " +
	"its own call would be; the result lists applied and skipped with why. add_tags and remove_tags change " +
	"tags on update without replacing them. " +
	"Status: update with status draft, published or deprecated (status_note says why), or none to clear " +
	"it; get and list return it. A status is informational and changes no access. " +
	"Verified badge: verify (asset_id, optional note and expires_at) marks an asset you can open as checked " +
	"at its current version, and needs the Can verify assets permission (verify_assets) or an administrator; " +
	"unverify removes it. A verified asset ranks above an unverified one in search, a newer version reads " +
	"changed_since_verified, and the badge grants nothing. " +
	"Published version: publish_version (asset_id, optional version, the newest when omitted) makes that " +
	"version the one readers (viewer shares, persona shares, share links) are served from every content " +
	"action and portal route, while the owner and editors keep reading and saving newer versions; get " +
	"reports published_version and newer_than_published, and unpublish serves the newest to everyone " +
	"again. Publishing an asset with no status, or a draft, marks it published. An asset in a released " +
	"application is served its release's version and cannot be published. " +
	"Use 'share' to give a person access to an asset or a collection you own (asset_id or collection_id; " +
	"a collection opens every asset in it) — name them with " +
	"'recipient' (their email, or a name resolved against the user directory), or several with 'recipients', " +
	"and they get an email with the link; sharing again with someone changes the share they have. " +
	"Omit 'recipient' for a link instead, " +
	"which any signed-in user can open (access_mode public makes it open to " +
	"anyone holding it and requires expires_in). " +
	"'revoke_share' takes a share_id, or a recipient or persona with asset_id, asset_ids or collection_id, " +
	"and says what still lets them in. " +
	"To make a CSV asset queryable, use the separate manage_table tool. " +
	"Note: 'list' and 'search' carry a 'provenance_summary' per asset (how many captures and calls it " +
	"records, when the first and last were taken, and who took the last) rather than the captures " +
	"themselves, which grow by one per write and are unbounded. " +
	"Use 'get' with a specific asset_id for the metadata row and 'get_content' for the body; 'get' carries " +
	"the newest 20 captures with 'captures_total' saying how many the asset holds, and 'provenance' " +
	"(with 'offset' and 'limit', default 20, max 100) pages the rest, newest first. " +
	"Use 'search' with a 'query' to rank your assets by relevance (semantic + " +
	"keyword) instead of paging the whole list. " +
	textpatch.VerbsDescription + " " +
	"Human feedback on assets is handled by the separate manage_feedback tool."

// manageTableToolDescription is the advertised description of manage_table.
const manageTableToolDescription = "Makes a stored CSV, JSON-lines or Parquet file queryable as a table, so " +
	"trino_query can join it to warehouse tables. Actions: register, list, unregister. " +
	"Name the file with the 'reference' a search hit or fetch document carries -- mcp:resource:<id> for " +
	"reference material somebody uploaded, mcp:asset:<id> for a saved asset. One action serves both: what " +
	"kind of file it is travels inside the reference. " +
	"Nothing is copied or ingested: 'register' creates an external table over the file where it already " +
	"sits, on the scratch schema of the Trino connection you name (call list_connections to see which ones " +
	"you can reach). The format is decided by the file, and it decides the column types. " +
	"A CSV's columns all come back as VARCHAR, which is the Hive CSV reader's rule, so a join to a typed " +
	"warehouse column needs a CAST -- the response carries a sample statement showing it. A CSV returns a " +
	"null as an empty string and cannot carry a line break inside a value: such a file is refused unless " +
	"repair is set, and repair rewrites such a value onto one line, joining its lines with single spaces " +
	"after trimming each and dropping blank ones. Every other character, a leading =, +, - or @ and a " +
	"backslash included, comes back as written. " +
	"A JSON-lines file (.jsonl, one object per line, keys as columns) is typed from every record: all " +
	"booleans BOOLEAN, all integers BIGINT, any number with a fraction or exponent DOUBLE, anything else " +
	"(strings, a mix of kinds, all nulls) VARCHAR, an object a ROW over the union of its keys, a list an " +
	"ARRAY. It returns every string exactly, line breaks and backslashes included, and a null as NULL; it " +
	"is the format to use when values must survive, and platform.export and trino_export write it as " +
	"format=jsonl. It is refused, naming the line, when a line is blank, holds anything but one object, " +
	"repeats a key (keys match columns without regard to case), or holds two of an object, a list and a " +
	"scalar in different lines under the same key; a key must be ASCII, with no comma and no leading or " +
	"trailing space, and a key inside an object only letters, digits, '_', '.', '$' and spaces. " +
	"A Parquet file (.parquet) declares its own columns and types, which are read from its footer alone, so " +
	"a file of any size registers; a column of a type no declaration reads back exactly (TIME, UUID, " +
	"FLOAT16, INTERVAL) or two columns one apart by case are refused, " +
	"naming them, and one storing unsigned 32- or 64-bit integers is read through a converted copy holding " +
	"them as BIGINT or DECIMAL(20,0). trino_export and " +
	"platform.export write it as format=parquet. repair has nothing to correct in a JSON-lines or Parquet " +
	"file and does nothing there. " +
	"A table follows its file by default: each revision or version written moves it onto the new contents, " +
	"and a change to the columns is reported in the write's table_changes. Register with follow=false for a " +
	"table pinned to one version, which is reported as stale once the file moves on. Overwriting the same " +
	"file in place needs no re-registration. " +
	"Registering the same name on the same connection replaces that registration, which is how a stale " +
	"one is moved forward; a different name, or another connection, adds a second table over the same " +
	"file rather than replacing anything. " +
	"'list' answers with 'table_registrations': one row per registration over the file, carrying the " +
	"registration_id 'unregister' takes, the query_table, its columns and their declared column_types, the " +
	"sample statement, and the follow, repair and follow_error state. Check for an existing registration " +
	"there rather than registering blind, because registering the same name again replaces the row and " +
	"changes its id. The same registrations appear as 'tables' on a search hit and a fetched document, " +
	"projected for the caller who only wants to write the query. " +
	"'unregister' drops the table and leaves the file untouched. " +
	"Registering is the authority to change the file, not the authority to read it: an asset's owner or an " +
	"administrator, a resource's uploader or an administrator of its scope. The scratch schema is shared, " +
	"so everyone granted the connection can read what you register."

// manageResourceToolDescription is the advertised description of
// manage_resource.
const manageResourceToolDescription = "Manages files in the managed resource library, so an agent or a " +
	"scheduled script can put data where an asset can reference it, find it again by the path it wrote it " +
	"to, refresh it, and remove it. A file is in a folder (path) or, without one, at the top level of a library. " +
	"Actions: create, replace_content, update, copy, move, get, list, delete, extract, upload_link, download_link, and on a file's text outline, locate, get_content, stats, diff, patch. " +
	"File names are normalized: lowercase, spaces become hyphens, other punctuation is dropped (Team Photo.JPG is " +
	"filed as team-photo.jpg), from an upload link too. " +
	"'copy' files a copy of a stored file in another folder or library, inside the platform and at any size, and " +
	"'move' refiles it there keeping its id, history and references; the answer says when a site serves that folder. " +
	"Both take several files with references, or filenames in a folder, up to 500, and list applied and skipped. " +
	"'download_link' with references or filenames (up to 1,000) or a whole folder (any count, bounded by size) hands back one link to a zip of them. " +
	"'create' files new content and reports the mcp:// uri to hand to save_asset's 'references' argument, " +
	"plus the mcp:resource:<id> reference every other tool takes. Pass if_exists=replace to make the call " +
	"idempotent: it records the next version of whatever is already at that path instead of refusing, so " +
	"landing one rolling file per source needs no memory of the id it wrote last time. " +
	"'get' answers what is filed at a path (scope + path + filename), or what a mcp:resource:<id> reference " +
	"names, without the bytes. It is a lookup, which 'search' is not: search is relevance-ranked and " +
	"capped, so a file it does not return is not a file that is not there. " +
	"'list' reports the files under a folder path, newest first. " +
	"visible_from and visible_until, on create and update, set when sites show a file, so a post written today appears on its date. " +
	"'delete' moves a file to Trash with its versions; a person can restore it there in the portal for a time (30 days by default). It refuses while an asset references it, a prompt " +
	"attaches it, or a table is registered over it, naming what would break; pass force=true to delete " +
	"anyway. Pass permanent=true to delete for good at once, the content removed from storage, also a file already in Trash. " +
	"'replace_content' writes new bytes over an existing file, keeping its id, its uri and its filename, so " +
	"every asset referencing it serves the new content without being re-saved and every citation and prompt " +
	"attachment pointing at it keeps resolving. The replacement is recorded in the file's version history " +
	"with you as its author and the version before it stays restorable. " +
	"To change part of a text file (a script's source, a CSV, a page), patch it by reference with anchored edits " +
	"in place of resending it; 'locate' finds the text to anchor on (find or pattern), 'outline' lists its headings, 'get_content' reads all " +
	"or part of it, 'stats' its size and 'diff' two of its versions. A patch records the file's next version, and the tables over the file follow. " +
	"Pass the file as text in 'content', or base64-encoded in 'content_base64' for a binary file such as an " +
	"image or a PDF. 'content_type' is required for create and is not detected for you: SVG, HTML, JSX and " +
	"Markdown all read as plain text to a byte sniffer. A replacement keeps the type the resource already " +
	"carries unless you declare a new one; a file stored under a generic type (text/plain or " +
	"application/octet-stream) is re-detected from its bytes. " +
	"A create defaults to your own user scope; naming a persona scope or the global scope needs " +
	"administrator authority over it, and a refusal names the scope rather than the file. " +
	"'extract' writes the files inside a stored archive (zip, gzip, or gzipped tar) out as managed resources, " +
	"streaming, so a delivery far larger than a tool call can carry becomes files a table can be registered " +
	"over: name the archive's reference, a path, optionally a members glob such as *.csv, and for one member a " +
	"filename with if_exists=replace to keep one rolling file whose tables follow each new delivery. Names " +
	"that climb out of their folder, encrypted members, and archives past the extraction limits are refused " +
	"before anything is written. " +
	"Reading a file's contents is 'fetch' on its reference, and making a CSV in it queryable is the " +
	"separate manage_table tool."

// RegisterTools registers save_asset, manage_asset, manage_table,
// manage_resource and manage_feedback with the MCP server.
func (t *Toolkit) RegisterTools(s *mcp.Server) {
	toolkit.AddTool(s, &mcp.Tool{
		Name:        SaveToolName,
		Title:       "Save Asset",
		Description: saveToolDescription,
		InputSchema: toolschema.WithRefCap(toolschema.SaveAsset, t.contentRefs.Max()),
		// A save lands a new asset, or a new version of one with the
		// earlier versions kept, so it only adds.
		Annotations: toolkit.WriteAnnotations(false),
	}, t.saveAssetFrom)

	toolkit.AddTool(s, &mcp.Tool{
		Name:        ManageToolName,
		Title:       "Manage Asset",
		Description: manageToolDescription,
		InputSchema: toolschema.WithRefCap(toolschema.ManageAsset, t.contentRefs.Max()),
		// delete, delete_collection and the content verbs overwrite.
		Annotations: toolkit.WriteAnnotations(true),
	}, t.handleManageAsset)

	toolkit.AddTool(s, &mcp.Tool{
		Name:        ManageTableToolName,
		Title:       "Manage Table",
		Description: manageTableToolDescription,
		InputSchema: toolschema.ManageTable,
		// unregister removes a registration.
		Annotations: toolkit.WriteAnnotations(true),
	}, t.handleManageTable)

	toolkit.AddTool(s, &mcp.Tool{
		Name:        ManageResourceToolName,
		Title:       "Manage Resource",
		Description: manageResourceToolDescription,
		InputSchema: toolschema.ManageResource,
		// delete removes a file, and replace_content overwrites one.
		Annotations: toolkit.WriteAnnotations(true),
	}, t.handleManageResource)

	toolkit.AddTool(s, &mcp.Tool{
		Name:  feedbackToolName,
		Title: "Manage Feedback",
		Description: "Reviews and responds to human feedback on your work, and reports to the platform's operator what the " +
			"platform could not do for you or could do better: action=report, " +
			"kind=blocked (the first time a refusal you cannot fix, a missing tool or parameter, or a gate forces a " +
			"workaround; trying_to and blocked_by) or kind=improvement (a specific change that would have saved you calls, tokens " +
			"or a workaround; observed, proposal and benefit). A report takes no body or target, and is never a thread. " +
			"Call action=list with NO target to get the feedback waiting on you, as your portal Worklist shows it: open " +
			"threads needing resolution on the assets and collections you own or can edit, General threads when the " +
			"General feedback list reaches you, and threads awaiting your validation — use this to 'review and act on " +
			"any pending feedback'. Call action=list with an asset_id/collection_id/prompt_id/knowledge_page_id (or " +
			"target_type=standalone) to scope to one target. Every thread action is the portal's own route served as " +
			"you, so you may read, write and resolve exactly what you could in the portal. " +
			"action=create opens a new thread with its first comment (body) on exactly one of asset_id, collection_id, " +
			"prompt_id, knowledge_page_id, or target_type=standalone, on the terms the portal sets: anyone who can view " +
			"the target may comment on it, and the thread is authored by you; kind is comment (default), question, " +
			"correction, rating, approval, rejection or suggestion; visibility is internal (default, your organization's " +
			"people) or shared (everyone who can open the target, external people included). " +
			"Other actions: get (a thread, what you may do with it, and its timeline), reply (post a comment), resolve " +
			"(mark resolved; the people in the thread are told once the 10-minute undo window closes), " +
			"request_validation (ask the thread's author to confirm it was resolved correctly), respond_validation " +
			"(the thread author records validated/disputed via validation_result), " +
			"edit (replace the text of a message you wrote: thread_id, event_id, body) and delete (remove a message: yours, or " +
			"any on a target you own; thread_id, event_id). " +
			"The Discussions of a project are its topics, each a thread with a title: with project_id, list finds them, create starts " +
			"one (title, body, tags), and update changes one (title, tags, closed, answer_event_id, pinned) or links a work item " +
			"to it; get and reply take its thread_id. Everyone who can open the project reads and writes them. Only comments and replies can be edited or deleted, never an " +
			"approval, rejection, rating, status change or validation result. " +
			"memory_capture thread_ids=[...] folds a thread into the knowledge loop and resolves it.",
		InputSchema: toolschema.ManageFeedback,
		// delete removes a message's text from the thread (#2514).
		Annotations: toolkit.WriteAnnotations(true),
	}, t.handleManageFeedback)
	// topic=platform was how a report was filed before action=report (#2891).
	toolhelp.RetireParameter(feedbackToolName, "topic",
		"a report to the platform's operator is filed with action=report, which takes the same fields and no target")

	t.registerPrompts(s)
}

// registerPrompts registers user-facing prompts for the portal toolkit.
func (*Toolkit) registerPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name:        saveAssetPromptName,
		Description: "Save output from this conversation as a viewable, shareable asset",
	}, func(_ context.Context, _ *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{
			Messages: []*mcp.PromptMessage{
				{
					Role: "user",
					Content: &mcp.TextContent{
						Text: saveAssetPromptContent,
					},
				},
			},
		}, nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        showAssetsPromptName,
		Description: "Browse your saved assets",
	}, func(_ context.Context, _ *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{
			Messages: []*mcp.PromptMessage{
				{
					Role: "user",
					Content: &mcp.TextContent{
						Text: showAssetsPromptContent,
					},
				},
			},
		}, nil
	})
}

// PromptInfos returns metadata for prompts registered by the portal toolkit.
func (*Toolkit) PromptInfos() []registry.PromptInfo {
	return []registry.PromptInfo{
		{
			Name:        saveAssetPromptName,
			Description: "Save output from this conversation as a viewable, shareable asset",
			Category:    "toolkit",
			Content:     saveAssetPromptContent,
		},
		{
			Name:        showAssetsPromptName,
			Description: "Browse your saved assets",
			Category:    "toolkit",
			Content:     showAssetsPromptContent,
		},
	}
}

const saveAssetPromptContent = `Save the most recent output or analysis from this conversation as a shareable asset.

1. Identify the key output from our conversation (dashboard, report, presentation, chart, or analysis)
2. Package it with an appropriate name, description, and tags
3. Save it as an asset so it can be viewed and shared
4. Return the link to the saved asset`

const showAssetsPromptContent = `List my saved assets.

1. Retrieve all assets I have saved
2. Present them with names, descriptions, tags, and creation dates
3. Highlight the most recent items`

// Tools returns the list of tool names provided by this toolkit.
func (*Toolkit) Tools() []string {
	return []string{SaveToolName, ManageToolName, ManageTableToolName, ManageResourceToolName, feedbackToolName}
}

// SetContentRefs binds the path that declares what an asset's content
// references (#1474, #1488).
//
// It is installed after construction, like the feedback notifier below,
// because the reference store and the asset store are assembled with the
// portal layer. Left unbound, the `references` argument is refused with that
// explanation rather than accepted and silently dropped.
func (t *Toolkit) SetContentRefs(d *assetrefs.Declarer) { t.contentRefs = d }

// SetFeedbackNotifications installs the notification trigger a share made
// through the tool tells its recipient through. The composition root calls it
// once the notification substrate exists, which is later than toolkit
// construction; like the provider setters it must be called during
// composition, before the server starts serving.
//
// That substrate (queue, send worker, SMTP) is owned by the HTTP composition
// root, so a stdio deployment leaves it nil and nothing is mailed. The send
// worker belongs to a long-lived server rather than to a per-client stdio
// process, where every concurrent client would run its own.
func (t *Toolkit) SetFeedbackNotifications(notifier portal.Notifier) {
	t.notifier = notifier
}

// SetSemanticProvider sets the semantic metadata provider.
func (t *Toolkit) SetSemanticProvider(provider semantic.Provider) {
	t.semanticProvider = provider
}

// SetQueryProvider sets the query execution provider.
func (t *Toolkit) SetQueryProvider(provider query.Provider) {
	t.queryProvider = provider
}

// Close releases resources.
func (*Toolkit) Close() error { return nil }

// handleSaveAsset persists an asset to S3 and records metadata.
func (t *Toolkit) handleSaveAsset(ctx context.Context, _ *mcp.CallToolRequest, input saveAssetInput) (*mcp.CallToolResult, any, error) {
	if err := t.validateAndCheckSize(input); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if refusal := checkStatus(input.Status, false); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}

	// The declaration is checked before anything is created: a save naming a
	// resource its author cannot read must leave no asset behind. The asset id
	// is empty because there is none yet, so a save cannot name itself.
	declaredRefs, hasRefs, refResult := t.resolveRefs(ctx, input.References, "")
	if refResult != nil {
		return refResult, nil, nil
	}

	userID := resolveOwnerID(ctx)
	userEmail := resolveOwnerEmail(ctx)
	sessionID := resolveSessionID(ctx)

	assetID, err := generateID()
	if err != nil {
		return toolkit.ErrorResult("internal error generating asset ID"), nil, nil
	}

	// A generic declaration (text/plain, application/octet-stream) is replaced
	// by the type detected from the content itself, so an agent that saved a
	// JSON payload under a catch-all type still lands in the JSON viewer. The
	// resolved type is checked as well as the declared one: detection over
	// caller bytes is the other way a type reaches the store.
	contentType := portal.ResolveContentType(input.ContentType, []byte(input.Content))
	if err := portal.ValidateContentType(contentType); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if refused := contentRefusal(input.Content, contentType); refused != nil {
		return refused, nil, nil
	}
	s3Key := t.buildS3Key(userID, assetID, contentType)

	if t.s3Client == nil {
		return toolkit.ErrorResult("content storage not configured"), nil, nil
	}
	if err := t.s3Client.PutObject(ctx, t.s3Bucket, s3Key, []byte(input.Content), contentType); err != nil {
		return toolkit.ErrorResult("failed to upload content: " + err.Error()), nil, nil
	}

	prov := t.buildProvenance(ctx, userID, sessionID, input.Sources)
	if contentType != input.ContentType {
		prov.DeclaredContentType = input.ContentType
	}
	slog.Info("save_asset.provenance",
		"session_id", sessionID,
		"user_id", userID,
		"calls", capturedCalls(prov),
	)

	tags := input.Tags
	if tags == nil {
		tags = []string{}
	}

	asset := portal.Asset{
		ID:          assetID,
		OwnerID:     userID,
		OwnerEmail:  userEmail,
		Name:        input.Name,
		Description: input.Description,
		ContentType: contentType,
		S3Bucket:    t.s3Bucket,
		S3Key:       s3Key,
		SizeBytes:   int64(len(input.Content)),
		Tags:        tags,
		Provenance:  prov,
		SessionID:   sessionID,
	}

	if err := t.assetStore.Insert(ctx, asset); err != nil {
		return toolkit.ErrorResult("failed to save asset metadata: " + err.Error()), nil, nil
	}

	// The references are recorded before the first version, because the
	// version is what makes the asset owed a tile: recorded after it, the tile
	// worker could draw the page before its referenced files were granted, and
	// store a tile drawn without them (#2218). The content is already stored.
	refCount, refResult := t.applyRefs(ctx, assetID, declaredRefs, hasRefs)
	if refResult != nil {
		return refResult, nil, nil
	}

	// Create initial v1 version record.
	versionID, err := generateID()
	if err != nil {
		return toolkit.ErrorResult("failed to generate version ID: " + err.Error()), nil, nil
	}
	v1 := portal.AssetVersion{
		ID:            versionID,
		AssetID:       assetID,
		S3Key:         s3Key,
		S3Bucket:      t.s3Bucket,
		ContentType:   contentType,
		SizeBytes:     int64(len(input.Content)),
		CreatedBy:     userEmail,
		ChangeSummary: "Initial version",
	}
	if _, err := t.versionStore.CreateVersion(ctx, v1); err != nil {
		return toolkit.ErrorResult("failed to create initial version record: " + err.Error()), nil, nil
	}
	if refused := t.applyStatus(ctx, assetID, input.statusArgs); refused != nil {
		return refused, nil, nil
	}

	out := t.buildSaveOutput(assetID, prov, len(input.Sources))
	if refCount > 0 {
		out.ReferencesDeclared = refCount
		out.ReferenceGrant = assetrefs.GrantNotice
	}
	if undeclared := contentrefs.Undeclared(input.Content, input.References); len(undeclared) > 0 {
		out.UndeclaredReferences = undeclared
		out.Message += undeclaredNotice(undeclared)
	}
	if unnamed := unnamedRefs(input.Content, contentType, input.References); len(unnamed) > 0 {
		out.UnnamedReferences = unnamed
		out.Message += unnamedNotice(unnamed)
	}
	t.addSaveHints(ctx, &asset, &out) // existing_tags, similar_assets (#2508)
	return toolkit.JSONResultTyped(out)
}

// manageActionHandler is a function that handles a manage_asset action.
type manageActionHandler func(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error)

// feedbackActionHandler is a function that handles a manage_feedback action.
type feedbackActionHandler func(ctx context.Context, input manageFeedbackInput) (*mcp.CallToolResult, any, error)

// handleManageFeedback dispatches to the appropriate manage_feedback action.
func (t *Toolkit) handleManageFeedback(ctx context.Context, _ *mcp.CallToolRequest, input manageFeedbackInput) (*mcp.CallToolResult, any, error) {
	handler, ok := t.feedbackActions[input.Action]
	if !ok {
		return toolkit.ErrorResult(fmt.Sprintf(
			"invalid action %q: must be one of: list, create, get, reply, resolve, request_validation, respond_validation, edit, delete, update, report",
			input.Action)), nil, nil
	}
	return handler(ctx, input)
}

// buildActions constructs the action dispatch table, called once during New().
func (t *Toolkit) buildActions() map[string]manageActionHandler {
	return map[string]manageActionHandler{
		actionList:             t.handleList,
		actionGet:              t.handleGet,
		actionUpdate:           t.updateFrom,
		actionDelete:           t.handleDelete,
		actionListVersions:     t.handleListVersions,
		actionRevert:           t.handleRevert,
		actionCreateCollection: t.handleCreateCollection,
		actionListCollections:  t.handleListCollections,
		actionGetCollection:    t.handleGetCollection,
		actionUpdateCollection: t.handleUpdateCollection,
		actionDeleteCollection: t.handleDeleteCollection,
		actionSetSections:      t.handleSetSections,
		// #3017: file assets into one section, or take them out, without
		// resending the collection's sections.
		actionSearch:      t.handleSearch,
		actionProvenance:  t.handleProvenance,
		actionPatch:       t.handlePatch,
		actionLocate:      t.handleLocate,
		actionGetContent:  t.handleGetContent,
		actionOutline:     t.handleOutline,
		actionStats:       t.handleStats,
		actionDiff:        t.handleDiff,
		actionShare:       t.handleShare,
		actionListShares:  t.handleListShares,
		actionRevokeShare: t.handleRevokeShare,
		actionVerify:      t.handleVerify,
		actionUnverify:    t.handleUnverify,
		actionCapture:     t.handleCapture,
		actionExport:      t.handleExport,
	}
}

// buildFeedbackActions constructs the manage_feedback dispatch table (#618).
func (t *Toolkit) buildFeedbackActions() map[string]feedbackActionHandler {
	return map[string]feedbackActionHandler{
		fbActionList:              t.handleListThreads,
		fbActionCreate:            t.handleCreateThread,
		fbActionGet:               t.handleGetThread,
		fbActionReply:             t.handleReplyThread,
		fbActionResolve:           t.handleResolveThread,
		fbActionRequestValidation: t.handleRequestValidation,
		fbActionRespondValidation: t.handleRespondValidation,
		fbActionEdit:              t.handleEditMessage,
		fbActionDelete:            t.handleDeleteMessage,
		fbActionUpdate:            t.handleUpdateTopic,
		fbActionReport:            t.handleReport,
	}
}

// handleManageAsset dispatches to the appropriate action handler.
func (t *Toolkit) handleManageAsset(ctx context.Context, _ *mcp.CallToolRequest, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	// A site's file and a file of the resource library have tools of their
	// own (#3692).
	if instead := retiredcall.OtherLibrary(input.Action, input.AssetID); instead != "" {
		return toolkit.ErrorResult(instead + " Nothing was done."), nil, nil
	}
	if input.CollectionID != "" {
		if instead := retiredcall.Combination(ManageToolName, input.Action, fieldCollectionID); instead != "" {
			return toolkit.ErrorResult(instead + ". Nothing was done."), nil, nil
		}
	}
	if wantsBulk(input) {
		return t.handleBulk(ctx, input)
	}
	handler, ok := t.actions[input.Action]
	if !ok {
		return toolkit.ErrorResult(fmt.Sprintf(
			"invalid action %q: must be one of: list, get, update, delete, list_versions, revert, search, provenance, "+
				"patch, locate, get_content, outline, stats, diff, "+
				"share, list_shares, revoke_share, "+
				"create_collection, list_collections, get_collection, update_collection, delete_collection, set_sections, "+
				"list_recents, list_favorites, list_trash, restore, verify, unverify, publish_version, unpublish, "+
				"list_views, run_view, capture, export",
			input.Action)), nil, nil
	}
	return handler(ctx, input)
}

func (t *Toolkit) handleList(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	// A caller with no resolved identity owns nothing. Refusing here rather
	// than passing an empty scope to the store is what keeps an unauthenticated
	// call from reading the listing an administrator gets.
	owner, producer := callerAssetScope(ctx)
	if !owner.Identified() && !producer.Named() {
		return middleware.UnauthorizedResult(
			"a user identity is required to list assets",
			"Authenticate so the listing can be scoped to your assets. "+
				"This is an identity problem, not a platform outage.",
		), nil, nil
	}

	filter := portal.AssetFilter{
		Owner:       owner,
		ProducedBy:  producer,
		Limit:       input.Limit,
		Offset:      input.Offset,
		Tags:        input.Tags,
		ContentType: input.ContentType,
		Owners:      portaldomain.NormalizeOwners(input.Owners),
	}
	// A person lists their reach; a managed-script run lists what it
	// produced, which no scope widens.
	if reach := callerReach(ctx, input.Scope, portaldomain.ScopeMine); reach != nil {
		filter.Owner, filter.Reach = portaldomain.AssetOwner{}, reach
	}
	starredBy, denial := starredFilter(ctx, input)
	if denial != nil {
		return denial, nil, nil
	}
	filter.StarredBy = starredBy
	ids, narrows, err := input.IDs(ctx, linkfilter.KindAsset)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if narrows {
		filter.IDs = ids
	}
	assets, total, err := t.assetStore.List(ctx, filter)
	if err != nil {
		return toolkit.ErrorResult("failed to list assets: " + err.Error()), nil, nil
	}
	t.showPublished(ctx, assets)

	if assets == nil {
		assets = []portal.Asset{}
	}

	result := map[string]any{
		"assets":   assets,
		fieldTotal: total,
	}
	return toolkit.JSONResultTyped(result)
}

func (t *Toolkit) handleGet(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for get action"), nil, nil
	}

	// The asset's record is read on the terms its content is: by its owner,
	// someone it is shared with, or an administrator.
	asset, refused := t.loadReadableAsset(ctx, input.AssetID)
	if refused != nil {
		return refused, nil, nil
	}

	// The owner and editors are told their newest version is not yet what
	// readers see; a reader is shown the published version's record (#2510).
	newest, _, editor := t.versionReach(ctx, asset)
	if editor {
		asset.NewerUnpublished = asset.NewerThanPublished()
	} else if err := portaldomain.ShowAt(ctx, t.versionStore, asset, newest); err != nil {
		return toolkit.ErrorResult("reading the published version: " + err.Error()), nil, nil
	}
	// A capture is appended per content write and nothing caps them, so an
	// asset a scheduled script refreshes is mostly its own history: the get
	// carries the newest of them and says how many there are, and
	// action=provenance pages the rest (#1623).
	asset.Provenance = portaldomain.BoundedProvenance(asset.Provenance, portaldomain.ProvenanceCapturesInline)

	// The asset's declared references, so an author can check what the
	// content is meant to load without a second call (#2974).
	refs := t.declaredOf(ctx, asset.ID, nil)
	if refs == nil {
		refs = []string{}
	}
	return toolkit.JSONResultTyped(assetView{
		Asset: asset, References: refs, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindAsset, asset.ID),
	})
}

// assetView is an asset as manage_asset get answers it: the record, its
// declared references, and its attributes as the caller sees them (#3157).
type assetView struct {
	*portal.Asset
	References []string        `json:"references"`
	Attributes linkfilter.Held `json:"attributes"`
}

// handleProvenance returns one page of an asset's provenance captures, newest
// first. It is the read for the captures handleGet leaves out.
func (t *Toolkit) handleProvenance(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for provenance action"), nil, nil
	}

	asset, refused := t.loadReadableAsset(ctx, input.AssetID)
	if refused != nil {
		return refused, nil, nil
	}

	offset, limit := portaldomain.ClampProvenancePage(input.Offset, input.Limit)
	captures, total, err := t.assetStore.ListProvenanceCaptures(ctx, input.AssetID, offset, limit)
	if err != nil {
		return toolkit.ErrorResult("failed to read provenance: " + err.Error()), nil, nil
	}
	// A reader of a published version is not shown what produced the
	// versions saved after it (#2510).
	if newest, _, _ := t.versionReach(ctx, asset); newest != asset.CurrentVersion {
		captures = portaldomain.CapturesUpTo(captures, newest)
	}
	if captures == nil {
		captures = []portal.ProvenanceCapture{}
	}

	return toolkit.JSONResultTyped(map[string]any{
		fieldAssetID: input.AssetID,
		"captures":   captures,
		fieldTotal:   total,
		fieldOffset:  offset,
		fieldLimit:   limit,
	})
}

func (t *Toolkit) handleUpdate(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for update action"), nil, nil
	}

	asset, err := t.assetStore.Get(ctx, input.AssetID)
	if err != nil {
		return middleware.NotFoundResult("asset not found: "+err.Error(), assetNotFoundHint), nil, nil
	}

	manager := t.isAdmin(ctx) || ownsResource(ctx, asset.OwnerID, asset.OwnerEmail)
	if !manager && !t.canEditAsset(ctx, asset) {
		return middleware.UnauthorizedResult(errNotEditor("update"), hintNotEditor), nil, nil
	}
	if refusal := ownerOnlyUpdate(manager, input); refusal != "" {
		return middleware.UnauthorizedResult(refusal, hintNotEditor), nil, nil
	}

	// Validated before any write, so an update naming a resource its author
	// cannot read changes nothing at all.
	declaredRefs, hasRefs, refResult := t.resolveRefs(ctx, input.References, asset.ID)
	if refResult != nil {
		return refResult, nil, nil
	}

	updates, hasMetadata := metadataUpdate(input)
	hasContent := input.Content != ""

	if !hasMetadata && !hasRefs && namesNoChange(input) {
		return toolkit.ErrorResult(
			"no fields to update: provide content or content_ref, name, description, tags, max_versions, references, status, attributes, add_group or remove_group"), nil, nil
	}
	if refused := updateRefusal(asset, input, updates); refused != nil {
		return refused, nil, nil
	}
	writeAttributes, err := input.PlanAttributes(ctx, linkfilter.KindAsset, asset.ID)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	// Metadata first, content second, because one metadata field changes what
	// the content write does: creating a version prunes history against the
	// asset's retention cap, so a call that lowers max_versions and replaces the
	// content in one breath must have the new cap in place before the version
	// that triggers the prune is written.
	if hasMetadata {
		if err := t.assetStore.Update(ctx, input.AssetID, updates); err != nil {
			return toolkit.ErrorResult("failed to update asset: " + err.Error()), nil, nil
		}
	}
	if refused := t.applyStatus(ctx, input.AssetID, input.statusArgs); refused != nil {
		return refused, nil, nil
	}

	var followed map[string]any
	if hasContent {
		undo, widenResult := t.widenRefs(ctx, asset.ID, declaredRefs, hasRefs)
		if widenResult != nil {
			return widenResult, nil, nil
		}
		edit := contentEdit{
			content:      input.Content,
			declaredType: input.ContentType,
			summary:      input.ChangeSummary,
			sources:      input.Sources,
		}
		version, tables, contentErr := t.uploadContentUpdate(ctx, asset, edit)
		if contentErr != nil {
			undo()
			return toolkit.ErrorResult("failed to upload new content: " + contentErr.Error()), nil, nil
		}
		followed = tableFields(version, tables)
	}

	refCount, applyResult := t.applyRefs(ctx, input.AssetID, declaredRefs, hasRefs)
	if applyResult != nil {
		return applyResult, nil, nil
	}

	result := map[string]any{
		fieldAssetID: input.AssetID,
		fieldMessage: "Asset updated successfully.",
	}
	if err := writeAttributes(ctx); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	result["attributes"] = linkfilter.HeldBy(ctx, linkfilter.KindAsset, asset.ID)
	addRefFields(result, refCount)
	addTableFields(result, followed)
	if hasContent {
		addUndeclaredFields(result, t.undeclaredRefs(ctx, asset.ID, input.Content, input.References))
		addUnnamedFields(result, unnamedRefs(input.Content, updatedContentType(asset, input), t.declaredOf(ctx, asset.ID, input.References)))
	}
	return toolkit.JSONResultTyped(result)
}

// namesNoChange reports whether an update changes none of the content, the
// status and the attributes.
func namesNoChange(input manageAssetInput) bool {
	return input.Content == "" && input.Status == "" && !input.SetsAttributes()
}

// updateRefusal checks the status, the retention and the content an update
// names, before any of it is written; nil when it may go on.
func updateRefusal(asset *portal.Asset, input manageAssetInput, updates portal.AssetUpdate) *mcp.CallToolResult {
	if refusal := checkStatus(input.Status, true); refusal != "" {
		return toolkit.ErrorResult(refusal)
	}
	if updates.MaxVersions != nil {
		if err := portal.ValidateMaxVersions(*updates.MaxVersions); err != nil {
			return toolkit.ErrorResult(err.Error())
		}
	}
	if input.Content == "" {
		return nil
	}
	ct := updatedContentType(asset, input)
	if refusal := structuredContentRefusal(input.contentStructured, ct); refusal != "" {
		return toolkit.ErrorResult(refusal)
	}
	return contentRefusal(input.Content, ct)
}

// updatedContentType is the type an update's content is stored under, resolved
// as uploadContentUpdate resolves it: the caller's declaration, else the
// asset's own type, with a generic one replaced by what the content is.
func updatedContentType(asset *portal.Asset, input manageAssetInput) string {
	declared := input.ContentType
	if declared == "" {
		declared = asset.ContentType
	}
	return portal.ResolveContentType(declared, []byte(input.Content))
}

// tableFields is what a content write says about the tables over the asset's
// file, ready to be added to a result: the version written and one sentence
// per table. Nil when no table is registered over the file, so a result says
// nothing about tables that do not exist.
//
// The key is `table_changes` rather than `tables` because these are sentences
// about what the write did, not the rows a caller queries (#1666). A caller
// that wants the tables themselves fetches the reference.
func tableFields(version int, changes []string) map[string]any {
	if len(changes) == 0 {
		return nil
	}
	return map[string]any{fieldVersion: version, fieldTableChanges: changes}
}

// addTableFields puts a content write's table report on a result, and
// appends the sentences to the message so a caller reading the message alone
// learns a table fell behind.
func addTableFields(result, fields map[string]any) {
	if fields == nil {
		return
	}
	maps.Copy(result, fields)
	if changes, ok := fields[fieldTableChanges].([]string); ok {
		if msg, ok := result[fieldMessage].(string); ok {
			result[fieldMessage] = msg + " " + strings.Join(changes, " ")
		}
	}
}

// metadataUpdate builds the store update for the indexable fields and reports
// whether any were supplied. Content is versioned separately by
// uploadContentUpdate, which moves the asset's current-version pointer, so a
// content-only edit must not reach the metadata Update: the store's
// applyUpdateFields rejects an empty update with "no fields to update", which
// would report failure even though the content write already committed.
func metadataUpdate(input manageAssetInput) (update portal.AssetUpdate, present bool) {
	update = portal.AssetUpdate{Tags: input.Tags}
	if input.Name != "" {
		update.Name = &input.Name
	}
	if input.Description != "" {
		update.Description = &input.Description
	}
	update.MaxVersions, update.ClearMaxVersions = input.MaxVersions.Resolve()
	return update, update.Name != nil || update.Description != nil || update.Tags != nil ||
		update.MaxVersions != nil || update.ClearMaxVersions
}

// uploadContentUpdate writes replacement content as a new version and returns
// the version number assigned and what the version did to the tables
// registered over the asset's file. Creating the version is what moves the asset's
// own s3_key, content_type and size_bytes forward — the version store does that
// in the same transaction — so a replacement whose type differs from the
// asset's carries the asset with it.
//
// summary is recorded as the version's change summary, which is what makes the
// version history readable; an empty summary falls back to the generic label.
func (t *Toolkit) uploadContentUpdate(ctx context.Context, asset *portal.Asset, edit contentEdit) (version int, tables []string, err error) {
	if t.maxContentSize > 0 && len(edit.content) > t.maxContentSize {
		return 0, nil, fmt.Errorf("content size %d exceeds maximum %d bytes", len(edit.content), t.maxContentSize)
	}
	// The caller's declaration wins when specific; otherwise the asset's
	// existing type is the declaration, so an edit to a JSON asset stays JSON.
	declared := edit.declaredType
	if declared == "" {
		declared = asset.ContentType
	}
	// One conversion feeds both detection and the upload; the body can be
	// megabytes, so converting per call site would copy it twice.
	data := []byte(edit.content)
	ct := portal.ResolveContentType(declared, data)
	if err := portal.ValidateContentTypeChange(asset.ContentType, ct); err != nil {
		return 0, nil, fmt.Errorf("content type: %w", err)
	}

	versionID, err := generateID()
	if err != nil {
		return 0, nil, fmt.Errorf("generating version ID: %w", err)
	}
	ext := portal.ExtensionForContentType(ct)
	s3Key := portaldomain.AssetContentKey(t.s3Prefix, asset.OwnerID, asset.ID, versionID, ext)

	if t.s3Client == nil {
		return 0, nil, errors.New("content storage not configured")
	}
	if err := t.s3Client.PutObject(ctx, t.s3Bucket, s3Key, data, ct); err != nil {
		return 0, nil, fmt.Errorf("s3 put: %w", err)
	}

	summary := edit.summary
	if summary == "" {
		summary = defaultChangeSummary
	}
	av := portal.AssetVersion{
		ID:            versionID,
		AssetID:       asset.ID,
		S3Key:         s3Key,
		S3Bucket:      t.s3Bucket,
		ContentType:   ct,
		SizeBytes:     int64(len(data)),
		CreatedBy:     resolveOwnerEmail(ctx),
		ChangeSummary: summary,
	}
	version, err = t.versionStore.CreateVersion(ctx, av)
	if err != nil {
		t.cleanupOrphanedS3(ctx, t.s3Bucket, s3Key)
		return 0, nil, fmt.Errorf("creating version: %w", err)
	}
	t.recordCapture(ctx, asset.ID, version, edit.sources)
	// The version moved the asset's head, so the tables registered over its
	// file follow it or are reported behind (#1536), whichever edit wrote it.
	return version, t.FollowAssetTables(ctx, asset.ID, version), nil
}

// contentEdit is one replacement of an asset's body: the new content, what the
// caller declared it to be, the summary the version history shows, and the
// calls behind it.
type contentEdit struct {
	content      string
	declaredType string
	summary      string
	sources      []string
}

// recordCapture appends the calls behind a content edit to the asset's
// provenance, so each version says what fed it rather than the asset carrying
// only the sources of its first (#1320).
//
// A failed append is logged, not returned: the new version is already written
// and refusing the edit over its provenance would lose the content.
func (t *Toolkit) recordCapture(ctx context.Context, assetID string, version int, sources []string) {
	capture := t.capture(ctx, portal.ProvenanceRequest{
		Tool:      ManageToolName,
		SessionID: resolveSessionID(ctx),
		UserID:    resolveOwnerID(ctx),
		Sources:   sources,
		Version:   version,
	})
	if capture == nil {
		return
	}
	if err := t.assetStore.AppendProvenanceCapture(ctx, assetID, *capture); err != nil {
		slog.Warn("manage_asset: provenance capture not recorded",
			"asset_id", assetID, "version", version, "error", err)
	}
}

func (t *Toolkit) handleDelete(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for delete action"), nil, nil
	}

	asset, err := t.assetStore.Get(ctx, input.AssetID)
	if err != nil {
		return middleware.NotFoundResult("asset not found: "+err.Error(), assetNotFoundHint), nil, nil
	}

	if input.Permanent && asset.DeletedAt != nil {
		return t.deleteTrashed(ctx, manageAssetInput{AssetID: input.AssetID})
	}
	if !t.isAdmin(ctx) && !ownsResource(ctx, asset.OwnerID, asset.OwnerEmail) {
		return toolkit.ErrorResult("you can only delete your own assets"), nil, nil
	}
	if input.Permanent && t.purger == nil {
		return toolkit.ErrorResult(noPurger), nil, nil
	}

	if err := t.assetStore.SoftDelete(ctx, input.AssetID); err != nil {
		return toolkit.ErrorResult("failed to delete asset: " + err.Error()), nil, nil
	}
	// A delete is soft, so the asset's object survives it. A table still
	// pointing at that object would keep serving its rows to everyone granted
	// the connection, out of a schema the owner can no longer see (#1327).
	t.dropTablesFor(ctx, input.AssetID)

	return t.deleted(ctx, library.KindAsset, input.AssetID, input.Permanent)
}

func (t *Toolkit) handleListVersions(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.AssetID == "" {
		return toolkit.ErrorResult("asset_id is required for list_versions action"), nil, nil
	}
	asset, denial := t.loadReadableAsset(ctx, input.AssetID)
	if denial != nil {
		return denial, nil, nil
	}
	newest, history, _ := t.versionReach(ctx, asset)
	if !history {
		return historyRefusal(), nil, nil
	}

	limit := input.Limit
	if limit <= 0 {
		limit = defaultVersionListLimit
	}
	versions, total, err := portaldomain.ListUpTo(ctx, t.versionStore, asset, newest, portaldomain.VersionPage{Limit: limit})
	if err != nil {
		return toolkit.ErrorResult("failed to list versions: " + err.Error()), nil, nil
	}
	if versions == nil {
		versions = []portal.AssetVersion{}
	}
	return toolkit.JSONResultTyped(map[string]any{
		"versions": versions,
		fieldTotal: total,
	})
}

func (t *Toolkit) handleRevert(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if !input.validForRevert() {
		return toolkit.ErrorResult("asset_id and version (> 0) are required for revert action"), nil, nil
	}

	asset, err := t.assetStore.Get(ctx, input.AssetID)
	if err != nil {
		return middleware.NotFoundResult("asset not found: "+err.Error(), assetNotFoundHint), nil, nil
	}

	if !t.isAdmin(ctx) && !ownsResource(ctx, asset.OwnerID, asset.OwnerEmail) && !t.canEditAsset(ctx, asset) {
		return middleware.UnauthorizedResult(errNotEditor("revert"), hintNotEditor), nil, nil
	}

	targetVer, err := t.versionStore.GetByVersion(ctx, input.AssetID, input.Version)
	if err != nil {
		return middleware.NotFoundResult("version not found: "+err.Error(), "Call manage_asset action=list_versions to see valid version numbers."), nil, nil
	}

	if t.s3Client == nil {
		return toolkit.ErrorResult("content storage not configured"), nil, nil
	}
	data, _, err := t.s3Client.GetObject(ctx, targetVer.S3Bucket, targetVer.S3Key)
	if err != nil {
		return toolkit.ErrorResult("failed to read version content: " + err.Error()), nil, nil
	}

	versionID, err := generateID()
	if err != nil {
		return toolkit.ErrorResult("failed to generate version ID: " + err.Error()), nil, nil
	}
	ext := portal.ExtensionForContentType(targetVer.ContentType)
	newKey := portaldomain.AssetContentKey(t.s3Prefix, asset.OwnerID, asset.ID, versionID, ext)

	if err := t.s3Client.PutObject(ctx, t.s3Bucket, newKey, data, targetVer.ContentType); err != nil {
		return toolkit.ErrorResult("failed to upload reverted content: " + err.Error()), nil, nil
	}

	av := portal.AssetVersion{
		ID:            versionID,
		AssetID:       input.AssetID,
		S3Key:         newKey,
		S3Bucket:      t.s3Bucket,
		ContentType:   targetVer.ContentType,
		SizeBytes:     int64(len(data)),
		CreatedBy:     resolveOwnerEmail(ctx),
		ChangeSummary: fmt.Sprintf("Reverted from v%d", input.Version),
		// The content comes back, so whether its export was cut comes with it
		// (#2057).
		Metadata: exporttrunc.Carry(targetVer.Metadata),
	}
	assignedVersion, err := t.versionStore.CreateVersion(ctx, av)
	if err != nil {
		t.cleanupOrphanedS3(ctx, t.s3Bucket, newKey)
		return toolkit.ErrorResult("failed to create revert version: " + err.Error()), nil, nil
	}

	result := map[string]any{
		fieldAssetID: input.AssetID,
		fieldVersion: assignedVersion,
		fieldMessage: fmt.Sprintf("Reverted to version %d. New version: %d.", input.Version, assignedVersion),
	}
	addTableFields(result, tableFields(assignedVersion, t.FollowAssetTables(ctx, input.AssetID, assignedVersion)))
	return toolkit.JSONResultTyped(result)
}

func (m manageAssetInput) validForRevert() bool {
	return m.AssetID != "" && m.Version > 0
}

// --- Helpers ---

// cleanupOrphanedS3 attempts to delete an S3 object that was uploaded but whose
// corresponding version record failed to persist. Errors are logged but not propagated.
func (t *Toolkit) cleanupOrphanedS3(ctx context.Context, bucket, key string) {
	if t.s3Client == nil {
		return
	}
	if err := t.s3Client.DeleteObject(ctx, bucket, key); err != nil {
		slog.Warn("failed to clean up orphaned S3 object", // #nosec G706 -- structured log, not user-facing
			"bucket", bucket, "key", key, "error", err)
	}
}

// resolveOwnerID returns the authenticated user ID from the context, defaulting to "anonymous".
func resolveOwnerID(ctx context.Context) string {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.UserID != "" {
		return pc.UserID
	}
	return anonymousUserName
}

// callerAssetScope is what an asset ENUMERATION is limited to: for a person the
// assets they own, and for a managed-script run the assets that run's own
// script produced. Exactly one of the two is returned; a caller for whom
// neither names anything is refused by the handler rather than passed to the
// store.
//
// The two are separate judgments because the enumeration is deliberately
// narrower than callerAssetOwner for an unattended caller. A run's own address
// is a person's, and a listing scoped on it would hand every run of a script
// that person's whole library. Acting on a named asset its author owns is the
// widened path (#1419); the inventory is not, and it stays the outputs the
// script produced.
//
// A run is scoped by the PRODUCER the platform recorded for every write it made
// (producedby, content_producers), not by either identifier on the row. The
// owner id is the principal script:<name>, which two owners' same-named scripts
// share, so it enumerates the other person's outputs (#1579); the owner_email is
// the script owner's address AS OF THE ROW'S INSERT, and a transfer changes a
// script's owner without rewriting a single asset row, so neither it nor the
// pair of the two survives one. A producer id is the script's own uuid: it is
// unique, it survives a rename, and it survives a transfer.
//
// The caller is unattended when it carries an address it acts FOR, which is the
// same test the discovery provider makes (knowledge.assetScopeOf). It is not
// PlatformContext.Source: a DRAFT run is tagged SourceScript too and
// authenticates as the person at the keyboard, with no address it acts for and
// no script producer, so keying on the tag would refuse a person the listing of
// their own library while they iterate on a script.
func callerAssetScope(ctx context.Context) (portaldomain.AssetOwner, portaldomain.ContentProducer) {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return portaldomain.AssetOwner{}, portaldomain.ContentProducer{}
	}
	if pc.OnBehalfOfEmail != "" {
		return portaldomain.AssetOwner{}, callerProducer(ctx)
	}
	return portaldomain.NewAssetOwner(pc.UserID, pc.UserEmail), portaldomain.ContentProducer{}
}

// callerReach is a person's reach for list and search: what they can open,
// narrowed to scope (fallback when it names none), with the persona the call
// resolved to. A managed-script run has none; it is scoped by what it
// produced.
func callerReach(ctx context.Context, scope string, fallback portaldomain.Scope) *portaldomain.Reach {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil || pc.OnBehalfOfEmail != "" {
		return nil
	}
	r := portaldomain.NewReach(pc.UserID, pc.UserEmail, pc.PersonaName, portaldomain.ParseScope(scope, fallback))
	if !r.Identified() {
		return nil
	}
	return r
}

// callerProducer is the producer scope of a managed-script run: the script the
// run executes, named by the id its own writes are recorded under.
//
// It reads the producer off the context rather than rebuilding one, so what an
// enumeration returns and what a write records can never name different things.
// The run's context carries it from the moment the session opens
// (scriptexec.runner.connect), and the MCP middleware leaves the more specific
// producer in place. A caller carrying none, or one that is not a script, is
// scoped by nothing and refused.
func callerProducer(ctx context.Context) portaldomain.ContentProducer {
	p, ok := producedby.From(ctx)
	if !ok || p.Kind != producedby.KindScript {
		return portaldomain.ContentProducer{}
	}
	return portaldomain.NewContentProducer(p.Kind, p.ID)
}

// callerAssetOwner is the ownership identity this call carries: the id it
// authenticated as, and the address of the person it is acting as.
//
// The id is what every human caller has. The address is what makes ownership
// survive the two places an id alone cannot reach:
//
//   - a managed-script run authenticates as script:<name>, a principal that
//     owns nothing a person owns, so an id-only check refuses the run the very
//     assets its own author can edit (#1419). Its address is the author's,
//     captured from an authenticated context at the save exactly as the run's
//     roles are, so the run reaches what that person reaches and nothing else;
//   - everything that run writes is stamped with the principal as its owner id
//     and the script owner's address as owner_email, so an id-only check hides a
//     run's output from the only person it was produced for (#1551).
//
// The anonymous sentinel is not an identity: NewAssetOwner drops it, so an
// unauthenticated caller carries no key and matches nothing.
//
// A run is judged on that address alone. ActingFor drops the principal because
// it is not unique to one person -- Script.Principal() is script:<name> and a
// script name is unique only within its OWNER -- so matching it would let a run
// of one person's daily-sales reach the outputs of another person's
// daily-sales, which is the same inversion #1576 fixed on the resource side
// (#1579). Nothing is lost: a run's own writes record the address beside the
// principal.
func callerAssetOwner(ctx context.Context) portaldomain.AssetOwner {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return portaldomain.AssetOwner{}
	}
	return portaldomain.NewAssetOwner(pc.UserID, pc.UserEmail).ActingFor(pc.OnBehalfOfEmail)
}

// isAdmin reports whether the caller administers the platform.
func (*Toolkit) isAdmin(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.IsAdmin
}

// ownsResource reports whether the caller owns a record recorded under
// (ownerID, ownerEmail). It is the one judgment of "this is this person's" the
// tool surface makes, and it is the same one the portal's REST surface and its
// ranked search make.
//
// Both sides of an arm must name somebody: absence of an identity is not a
// shared identity, so an unattributed record is never matched by a caller with
// no identity of their own.
func ownsResource(ctx context.Context, ownerID, ownerEmail string) bool {
	return callerAssetOwner(ctx).Owns(ownerID, ownerEmail)
}

// shareIdentity is the (id, address) pair a SHARE lookup is keyed on.
//
// It is the caller's own identity, and for a managed-script run that means no
// address at all. A run's UserEmail is its script's OWNER — carried for
// accountability, so audit names a person beside the principal — and matching
// a share on it would hand every run of that script everything anybody had
// shared with its owner, silently and by email. A grant addressed to a person
// is a grant to that person, not to everything they automate, and it is not
// ownership: a run reaches what its author OWNS (ownsResource), which is the
// narrower and stated rule (#1419).
//
// Ownership is unaffected — ownsResource is consulted before this — so a script
// still reaches its author's own assets.
//
// The context it returns carries the caller's persona, which a share
// addressed to a persona is matched against (#2089); a run's carries none,
// for the reason a run carries no address.
func shareIdentity(ctx context.Context) (shareCtx context.Context, userID, email string) {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.Source == middleware.SourceScript {
		return ctx, resolveOwnerID(ctx), ""
	}
	if pc != nil && pc.PersonaName != "" {
		ctx = portaldomain.WithCallerPersona(ctx, pc.PersonaName)
	}
	return ctx, resolveOwnerID(ctx), resolveOwnerEmail(ctx)
}

// resolveOwnerEmail returns the authenticated user's email from the context,
// defaulting to "anonymous" if no context or email is available.
func resolveOwnerEmail(ctx context.Context) string {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.UserEmail != "" {
		return pc.UserEmail
	}
	return anonymousUserName
}

func (t *Toolkit) validateAndCheckSize(input saveAssetInput) error {
	if err := validateSaveInput(input); err != nil {
		return err
	}
	if t.maxContentSize > 0 && len(input.Content) > t.maxContentSize {
		return fmt.Errorf("content size %d exceeds maximum %d bytes", len(input.Content), t.maxContentSize)
	}
	return nil
}

func resolveSessionID(ctx context.Context) string {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil {
		return pc.SessionID
	}
	return ""
}

func (t *Toolkit) buildS3Key(ownerID, assetID, contentType string) string {
	ext := portal.ExtensionForContentType(contentType)
	return portaldomain.AssetContentKey(t.s3Prefix, ownerID, assetID, "", ext)
}

// buildSaveOutput reports what was saved and what its provenance recorded.
//
// citedSources is how many calls the caller named. When fewer were recorded
// than were cited, the message says so: a citation only resolves among the
// caller's own calls, and an agent that mistyped an id or cited a call from
// someone else's session would otherwise be told the save succeeded and left
// to assume its sources were kept.
func (t *Toolkit) buildSaveOutput(assetID string, prov portal.Provenance, citedSources int) saveAssetOutput {
	recorded := capturedCalls(prov)
	out := saveAssetOutput{
		AssetID:            assetID,
		Message:            "Asset saved successfully.",
		ProvenanceCaptured: recorded > 0,
		CallsRecorded:      recorded,
	}
	if citedSources > recorded {
		out.Message += fmt.Sprintf(" %d of the %d cited sources were recorded; "+
			"the rest named no call of yours.", recorded, citedSources)
	}
	if t.baseURL != "" {
		out.PortalURL = t.baseURL + "/portal/assets/" + assetID
	}
	return out
}

// capturedCalls counts the calls an asset's provenance records across every
// capture, including the pre-#1320 tool_calls shape so a count means the same
// thing for an asset written under either.
func capturedCalls(prov portal.Provenance) int {
	n := len(prov.ToolCalls)
	for _, capture := range prov.Captures {
		n += len(capture.Calls)
	}
	return n
}

func validateSaveInput(input saveAssetInput) error {
	if err := portal.ValidateAssetName(input.Name); err != nil {
		return fmt.Errorf(validationFmt, err)
	}
	if err := portal.ValidateContentType(input.ContentType); err != nil {
		return fmt.Errorf(validationFmt, err)
	}
	if input.Content == "" {
		return errors.New("content is required: send it as content, or name the stored file that holds it as content_ref")
	}
	if refusal := structuredContentRefusal(input.contentStructured, input.ContentType); refusal != "" {
		return errors.New(refusal)
	}
	if err := portal.ValidateDescription(input.Description); err != nil {
		return fmt.Errorf(validationFmt, err)
	}
	if err := portal.ValidateTags(input.Tags); err != nil {
		return fmt.Errorf(validationFmt, err)
	}
	return nil
}

// buildProvenance records who saved the asset and, when the platform wired a
// capturer, which calls it was built from. The capture is taken here rather
// than accumulated over the session because the audit log already holds every
// call: this reads it at write time (#1320).
func (t *Toolkit) buildProvenance(ctx context.Context, userID, sessionID string, sources []string) portal.Provenance {
	prov := portal.Provenance{
		UserID:    userID,
		SessionID: sessionID,
	}
	capture := t.capture(ctx, portal.ProvenanceRequest{
		Tool:      SaveToolName,
		SessionID: sessionID,
		UserID:    userID,
		Sources:   sources,
		Version:   1,
	})
	if capture != nil {
		prov.Captures = []portal.ProvenanceCapture{*capture}
	}
	return prov
}

// capture runs the injected capturer, or reports nil when the deployment wired
// none and when the capture found nothing worth recording.
func (t *Toolkit) capture(ctx context.Context, req portal.ProvenanceRequest) *portal.ProvenanceCapture {
	if t.captureProvenance == nil {
		return nil
	}
	capture := t.captureProvenance(ctx, req)
	if len(capture.Calls) == 0 {
		return nil
	}
	return &capture
}

func generateID() (string, error) {
	b := make([]byte, idLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Verify interface compliance.
var _ interface {
	Kind() string
	Name() string
	Connection() string
	RegisterTools(s *mcp.Server)
	Tools() []string
	SetSemanticProvider(provider semantic.Provider)
	SetQueryProvider(provider query.Provider)
	Close() error
} = (*Toolkit)(nil)

// Verify PromptDescriber compliance.
var _ registry.PromptDescriber = (*Toolkit)(nil)
