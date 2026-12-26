// Package portaldomain holds the asset portal's domain vocabulary: the
// persisted entities (assets, versions, shares, collections), the identity a
// portal request carries, the store contracts over them, and the validation
// that guards every write door.
//
// It exists so pkg/portal and the handler seams under internal/portal can name
// the same types. pkg/portal must import any package it registers routes from,
// so a seam cannot import pkg/portal back; the shared vocabulary therefore has
// to sit below both. pkg/portal aliases every name defined here, which is why
// its public spelling (portal.Asset, portal.Collection, portal.User) is
// unchanged for callers.
package portaldomain

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/refscheme"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareaccess"
)

// MaxContentUploadBytes is the maximum size for content uploads (10 MB).
const MaxContentUploadBytes = 10 << 20

// MaxThumbnailBytes is the largest tile stored (2 MB). An 800x600 PNG of a
// photograph can pass 1 MB; the same image uncompressed is under 2 MB, so a
// renderer returning more has not drawn a tile.
const MaxThumbnailBytes = 2 << 20

// AssetCollectionRef is a lightweight reference to a collection that contains an asset.
type AssetCollectionRef struct {
	ID   string `json:"id" example:"col_01HK7R8Z"`
	Name string `json:"name" example:"Q4 Performance Review"`
}

// Asset represents a persisted AI-generated asset.
type Asset struct {
	ID             string `json:"id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	OwnerID        string `json:"owner_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerEmail     string `json:"owner_email" example:"alice@example.com"`
	Name           string `json:"name" example:"Q4 Revenue Dashboard"`
	Description    string `json:"description,omitempty" example:"Interactive revenue breakdown by region"`
	ContentType    string `json:"content_type" example:"text/html"`
	S3Bucket       string `json:"s3_bucket" example:"portal-assets"`
	S3Key          string `json:"s3_key" example:"assets/01HK7R8Z/content.html"`
	ThumbnailS3Key string `json:"thumbnail_s3_key,omitempty" example:"assets/01HK7R8Z/thumb.png"`
	// ThumbnailDarkS3Key holds the dark-mode thumbnail variant. Only populated
	// for content types rendered on a forced background (markdown, CSV, JSON,
	// NDJSON); types with a built-in theme (HTML, JSX, SVG) reuse
	// ThumbnailS3Key in both modes.
	// Empty means callers should fall back to ThumbnailS3Key.
	ThumbnailDarkS3Key string `json:"thumbnail_dark_s3_key,omitempty" example:"assets/01HK7R8Z/.thumbnail_dark.png"`
	// ThumbnailVersion is the asset version ThumbnailS3Key was captured from,
	// and ThumbnailDarkVersion the same for the dark variant. Below
	// CurrentVersion means the capture has not caught up with the content: the
	// image still serves, and the asset is what a refresh queue looks for. Zero
	// with a key recorded cannot occur -- see migration 000122 -- so it means
	// no capture has ever been taken.
	//
	// The two variants are stamped independently because they are captured and
	// uploaded independently, and a pass that lands one and throws on the other
	// leaves exactly that state.
	ThumbnailVersion     int `json:"thumbnail_version" example:"3"`
	ThumbnailDarkVersion int `json:"thumbnail_dark_version" example:"3"`
	// ThumbnailRenderer is the generation of the renderer that drew the tile.
	// A tile from an older generation still serves and is drawn again (#1787).
	// A reader puts it in the tile's URL beside the version: a redraw by a new
	// generation keeps the version, and without it a browser would show the
	// old picture for the hour it is cached for (#1789).
	ThumbnailRenderer int `json:"thumbnail_renderer" example:"2"`
	// ThumbnailFailure is why the renderer could not draw this asset's tile,
	// and ThumbnailFailedVersion the version it tried. The failure holds until
	// the content changes or the tile is asked for again, so a document the
	// renderer cannot draw is not retried forever and the reason is visible.
	ThumbnailFailure       string `json:"thumbnail_failure,omitempty" example:"the document did not finish drawing before the deadline"`
	ThumbnailFailedVersion int    `json:"thumbnail_failed_version" example:"0"`
	// ThumbnailSkipped says why this asset is never given a tile, and
	// ThumbnailSourceLimit the bound it is held to: "over_source_limit" when
	// it is larger than thumbnails.max_source_bytes (or large_source_bytes
	// for its family). Empty when it is drawn, pending, or of a type no tile
	// is drawn for, which is what tells "skipped" from "not drawn yet"
	// (#2072). Derived on read, never stored.
	ThumbnailSkipped     string `json:"thumbnail_skipped,omitempty" example:"over_source_limit"`
	ThumbnailSourceLimit int64  `json:"thumbnail_source_limit,omitempty" example:"1048576"`
	// ThumbnailAttempts is how many claims the renderer has taken on this
	// asset since its last recorded tile or failure, counting the claim it
	// was returned by. It is filled only by the thumbnail claim (#1868).
	ThumbnailAttempts int      `json:"-"`
	SizeBytes         int64    `json:"size_bytes" example:"4200"`
	Tags              []string `json:"tags"`
	// Provenance is the asset's record of what produced it. A listing never
	// carries it -- it grows by one capture per write and is unbounded, and
	// carrying it made a library of 52 assets a megabyte of JSON (#1623). A
	// listing row carries ProvenanceSummary instead, and a single asset read
	// carries the newest ProvenanceCapturesInline captures with CapturesTotal
	// set; the rest are read a page at a time.
	Provenance Provenance `json:"provenance,omitzero"`
	// ProvenanceSummary describes the provenance of a listing row without
	// carrying it. Nil on a single asset read, where Provenance is what the
	// reader gets.
	ProvenanceSummary *ProvenanceSummary `json:"provenance_summary,omitempty"`
	SessionID         string             `json:"session_id,omitempty" example:"sess_abc123"`
	IdempotencyKey    string             `json:"idempotency_key,omitempty" example:"export-2026-04-18-abc123"`
	CurrentVersion    int                `json:"current_version" example:"1"`
	// ReleasedVersion is the version the current release of the application
	// the asset belongs to pins (#2411), 0 for an asset in no released
	// application. Set only by that release. While set it is the version the
	// asset's content routes serve: a new version changes nothing live until
	// the next release. ServedVersion reads the two.
	ReleasedVersion int `json:"released_version,omitempty" example:"2"`
	// PublishedVersion is the version the owner or an editor published
	// (#2510), 0 for none. While set, readers are served it and the owner and
	// editors keep seeing the newest; a release's pin takes precedence.
	PublishedVersion int `json:"published_version,omitempty" example:"3"`
	// NewerUnpublished is reported to the owner and editors by manage_asset
	// get when versions newer than the published one exist (#2510); it is
	// never stored.
	NewerUnpublished bool `json:"newer_than_published,omitempty" example:"true"`
	// MaxVersions is the asset's own version-retention cap. Nil means the
	// asset has no opinion and inherits the deployment's portal.max_versions;
	// 0 means it keeps every version; N means it keeps the newest N. See
	// EffectiveMaxVersions.
	MaxVersions *int                 `json:"max_versions,omitempty" example:"100"`
	Collections []AssetCollectionRef `json:"collections,omitempty"`
	CreatedAt   time.Time            `json:"created_at"`
	UpdatedAt   time.Time            `json:"updated_at"`
	DeletedAt   *time.Time           `json:"deleted_at,omitempty"`
	// Status is how far along the asset is (#2502): draft, published or
	// deprecated. Nil is no status, which every asset has until someone sets
	// one. It is informational and changes no access.
	Status *AssetStatus `json:"status,omitempty"`
	// Verification is the Verified badge (#2503): who checked the asset, the
	// version they checked and until when. Nil when it was never verified, was
	// unverified, or its expiry has passed.
	Verification *AssetVerification `json:"verification,omitempty"`
}

// The statuses an asset may carry (#2502). A status grants nothing: who can
// open an asset is decided by ownership and shares alone.
const (
	StatusDraft      = "draft"
	StatusPublished  = "published"
	StatusDeprecated = "deprecated"
	// StatusNone is the filter value for assets that carry no status.
	StatusNone = "none"
)

// ValidStatus reports whether s is a status an asset may be set to.
func ValidStatus(s string) bool {
	return s == StatusDraft || s == StatusPublished || s == StatusDeprecated
}

// ValidStatusFilter reports whether s is a status listing filter: empty (any),
// "none" or a status.
func ValidStatusFilter(s string) bool {
	return s == "" || s == StatusNone || ValidStatus(s)
}

// MaxMarkNoteLen bounds a status or verification note, in characters.
const MaxMarkNoteLen = 500

// AssetStatus is an asset's status and who set it.
type AssetStatus struct {
	Value string `json:"value" example:"deprecated"`
	Note  string `json:"note,omitempty" example:"Replaced by the Q4 report"`
	// ReplacedBy is the id of the asset to use instead of an outdated one
	// (#3363). A reader who cannot open that asset gets the id alone.
	ReplacedBy string    `json:"replaced_by,omitempty" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	SetBy      string    `json:"set_by" example:"alice@example.com"`
	SetAt      time.Time `json:"set_at"`
}

// AssetVerification is an asset's Verified badge.
type AssetVerification struct {
	VerifiedBy      string     `json:"verified_by" example:"carol@example.com"`
	VerifiedAt      time.Time  `json:"verified_at"`
	VerifiedVersion int        `json:"verified_version" example:"3"`
	Note            string     `json:"note,omitempty" example:"Numbers checked against the ledger"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	// ChangedSinceVerified is true when the asset has a version newer than the
	// one that was verified. Derived on read.
	ChangedSinceVerified bool `json:"changed_since_verified"`
}

// FinishMarks derives what an asset's marks report from its current version.
// A stored status this release does not know reads as none.
func (a *Asset) FinishMarks() {
	if a.Status != nil && !ValidStatus(a.Status.Value) {
		a.Status = nil
	}
	if a.Verification != nil {
		a.Verification.ChangedSinceVerified = a.Verification.VerifiedVersion < a.CurrentVersion
	}
}

// AssetVersion records a single version of an asset's content.
type AssetVersion struct {
	ID            string    `json:"id" example:"ver_01HK7R9A"`
	AssetID       string    `json:"asset_id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Version       int       `json:"version" example:"2"`
	S3Key         string    `json:"s3_key" example:"assets/01HK7R8Z/v2/content.html"`
	S3Bucket      string    `json:"s3_bucket" example:"portal-assets"`
	ContentType   string    `json:"content_type" example:"text/html"`
	SizeBytes     int64     `json:"size_bytes" example:"4500"`
	CreatedBy     string    `json:"created_by" example:"alice@example.com"`
	ChangeSummary string    `json:"change_summary" example:"Updated regional breakdown chart"`
	CreatedAt     time.Time `json:"created_at"`
	// Metadata is what the writer recorded about this version (#1848): a
	// script output carries the run, the script, its version, who asked for
	// the run, and what the script passed to platform.export. Empty for a
	// version nothing described.
	Metadata map[string]any `json:"metadata,omitempty"`
}

// ObjectKeys returns every object key this version owns: its stored content and
// the thumbnails that sit beside it. It is what a retention prune deletes, and
// what any other cleanup of a version has to cover to leave nothing behind.
func (v AssetVersion) ObjectKeys() []string {
	return append([]string{v.S3Key}, ThumbnailKeysFor(v.S3Key)...)
}

// ExtensionForContentType returns the file extension used in an asset's object
// key for a content type. It delegates to the shared contenttype table, so a
// key stops defaulting to ".bin" for every family the platform can now detect
// (images, audio, video, PDF, YAML, NDJSON, ...).
func ExtensionForContentType(ct string) string {
	return contenttype.Extension(ct)
}

// ResolveContentType returns the content type to store for content whose
// author declared declared. A specific declaration is honored; a generic or
// absent one is replaced by the type detected from the bytes. Detection never
// produces an active type — see pkg/contenttype.
func ResolveContentType(declared string, content []byte) string {
	return contenttype.DetectBytes(declared, content)
}

// Provenance records which calls produced an asset.
//
// Captures is the live shape (issue #1320): one entry per time the asset was
// written, each naming the calls that fed that write by audit event id and
// carrying a snapshot of them. ToolCalls is what assets saved before that
// carry — the platform no longer writes it, and readers render both.
type Provenance struct {
	Captures  []ProvenanceCapture  `json:"captures,omitempty"`
	ToolCalls []ProvenanceToolCall `json:"tool_calls,omitempty"`
	// CapturesTotal is how many captures the asset holds when Captures carries
	// only the newest of them (#1623). It is served, never stored: a read that
	// bounds the captures sets it, and the storage layer clears it before the
	// provenance is written back so a bound taken for one reader cannot be
	// persisted as the asset's own record.
	CapturesTotal int    `json:"captures_total,omitempty" example:"333"`
	SessionID     string `json:"session_id,omitempty" example:"sess_abc123"`
	UserID        string `json:"user_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	// DeclaredContentType is the media type the writer declared, recorded only
	// when detection replaced it. It is the audit trail for a reclassified
	// asset: it answers "what did the upstream actually say" without which a
	// stored type that disagrees with the source is unexplainable.
	DeclaredContentType string `json:"declared_content_type,omitempty" example:"text/plain"`
}

// ProvenanceSummary describes an asset's provenance without carrying any of
// it. It is what every listing returns in place of the captures (#1623): a
// capture is appended on each write and nothing bounded them, so a dashboard a
// scheduled script refreshes hourly carried hundreds, and the listing that
// named it was larger than the asset itself.
type ProvenanceSummary struct {
	// Captures is how many captures the asset holds.
	Captures int `json:"captures" example:"329"`
	// Calls is how many calls those captures record between them.
	Calls int `json:"calls" example:"658"`
	// FirstCapturedAt and LastCapturedAt bound the recorded history. Nil on an
	// asset whose captures carry no timestamp.
	FirstCapturedAt *time.Time `json:"first_captured_at,omitempty"`
	LastCapturedAt  *time.Time `json:"last_captured_at,omitempty"`
	// LastTool and LastSessionID name the newest capture's writer, which is
	// what a listing row would otherwise be read for.
	LastTool      string `json:"last_tool,omitempty" example:"manage_asset"`
	LastSessionID string `json:"last_session_id,omitempty" example:"dps_abc123"`
}

// Provenance paging bounds (#1623).
const (
	// ProvenanceCapturesInline is how many of the newest captures a single
	// asset read carries. The rest are read through the asset's provenance
	// page, newest first.
	ProvenanceCapturesInline = 20
	// DefaultProvenancePageSize and MaxProvenancePageSize bound one page of
	// that read.
	DefaultProvenancePageSize = 20
	MaxProvenancePageSize     = 100
)

// BoundedProvenance returns p carrying at most n of its newest captures, with
// CapturesTotal set to how many it holds in full. The captures kept stay in
// the order they were written, so a reader that takes the last one as the
// newest is unaffected by the bound; an asset holding n or fewer reads exactly
// as it did before the bound existed.
//
// n <= 0 keeps no captures and still reports the total, which is what a reader
// that only wants the count asks for.
func BoundedProvenance(p Provenance, n int) Provenance {
	total := len(p.Captures)
	if n < 0 {
		n = 0
	}
	if total <= n {
		return p
	}
	p.CapturesTotal = total
	p.Captures = p.Captures[total-n:]
	return p
}

// ClampProvenancePage normalizes an offset/limit pair from a request into the
// page the store will serve.
func ClampProvenancePage(reqOffset, reqLimit int) (offset, limit int) {
	offset, limit = reqOffset, reqLimit
	if offset < 0 {
		offset = 0
	}
	switch {
	case limit <= 0:
		limit = DefaultProvenancePageSize
	case limit > MaxProvenancePageSize:
		limit = MaxProvenancePageSize
	}
	return offset, limit
}

// ProvenanceToolCall records a single tool invocation in the provenance chain.
// It is the pre-#1320 shape, kept because assets written under it still carry
// it. Nothing writes it any more.
type ProvenanceToolCall struct {
	ToolName   string         `json:"tool_name" example:"trino_query"`
	Timestamp  string         `json:"timestamp" example:"2026-04-15T14:30:00Z"`
	Parameters map[string]any `json:"parameters,omitempty"`
}

// Provenance call kinds. An asset is built from queries and from API
// invocations alike, so a captured call says which it was rather than leaving
// the reader to infer it from a tool name.
const (
	// ProvenanceKindSQL is a statement run against a query engine.
	ProvenanceKindSQL = "sql"
	// ProvenanceKindAPI is an HTTP invocation through the API gateway.
	ProvenanceKindAPI = "api"
	// ProvenanceKindGraphQL is a document run against a GraphQL connection.
	// Distinct from ProvenanceKindAPI because what a reader needs to see is
	// the document, not a request line: every GraphQL call is a POST to one
	// URL, so the API shape would render every one of them identically.
	ProvenanceKindGraphQL = "graphql"
	// ProvenanceKindTool is any other data-access call the platform serves
	// (catalog lookups, object reads, upstream MCP tools).
	ProvenanceKindTool = "tool"
)

// Provenance call outcomes, as recorded by the audit log.
const (
	// ProvenanceOutcomeSuccess is a call that returned normally.
	ProvenanceOutcomeSuccess = "success"
	// ProvenanceOutcomeError is a call that failed. A failed call is part of
	// how an answer was reached and is captured, not hidden.
	ProvenanceOutcomeError = "error"
)

// ProvenanceCapture is one recording of the calls an asset was built from,
// taken when the asset was written. An update appends another, so the captures
// read in order as the asset's history of what fed each of its versions.
type ProvenanceCapture struct {
	// Tool is the tool that performed this capture (save_asset, manage_asset,
	// trino_export, api_export).
	Tool string `json:"tool" example:"save_asset"`
	// CapturedAt is when the capture was taken.
	CapturedAt time.Time `json:"captured_at"`
	// Version is the asset version this capture produced, when known.
	Version int `json:"version,omitempty" example:"2"`
	// SessionID is the session whose calls were captured.
	SessionID string `json:"session_id,omitempty" example:"dps_abc123"`
	// EventIDs are the audit event ids of the captured calls, in call order.
	// They are the durable reference: the audit log holds the full record of
	// each call for as long as it is retained.
	EventIDs []string `json:"event_ids,omitempty"`
	// Explicit records that the caller named these sources rather than the
	// platform taking the session's calls since the previous capture.
	Explicit bool `json:"explicit,omitempty"`
	// Truncated records that more calls were eligible than the capture holds.
	Truncated bool `json:"truncated,omitempty"`
	// Calls is the snapshot of the captured calls, taken at write time.
	// Audit rows are retained for a fixed window and assets are not, so an
	// asset that outlives its audit rows still says what produced it.
	Calls []ProvenanceCall `json:"calls,omitempty"`
}

// ProvenanceCall is one captured call: what ran, against what, why, and how it
// ended. Fields that do not apply to a call's kind are empty.
type ProvenanceCall struct {
	// EventID is the audit event this call was read from. A call the capturing
	// tool recorded about itself carries the id minted for that call before
	// its handler ran, which is the same id the caller was handed back: the
	// audit row follows, but the identifier does not wait for it.
	EventID string `json:"event_id,omitempty"`
	// Cited records that this call was NAMED as a source of the write rather
	// than merely being in the session's default window when the write
	// happened. A caller's `sources` argument names calls, and so does the
	// capturing call's own record of itself; a window does not. It is what
	// separates a call an artifact was built from, whose catalog record reads
	// `satisfied`, from a call that was only in scope at the time (#1353).
	Cited bool `json:"cited,omitempty"`
	// Kind is one of the ProvenanceKind constants.
	Kind string `json:"kind" example:"sql"`
	// Tool is the tool that was called.
	Tool string `json:"tool" example:"trino_query"`
	// Connection is the named connection the call was routed to.
	Connection string `json:"connection,omitempty" example:"warehouse"`
	// Statement is the query text, for a sql call.
	Statement string `json:"statement,omitempty"`
	// Method and Path are the HTTP request line, for an api call.
	Method string `json:"method,omitempty" example:"GET"`
	Path   string `json:"path,omitempty" example:"/v1/orders"`
	// OperationID is the catalog operation invoked, for an api call.
	OperationID string `json:"operation_id,omitempty" example:"listOrders"`
	// Request is what an api call asked for: the path it addressed with the
	// values it passed substituted in, the query string it sent, and its
	// request body on the line below. It is what tells two calls to the same
	// operation apart, which the fields above alone do not (#1423). Bounded,
	// because a request body is arbitrary size and this is stored on the asset.
	Request string `json:"request,omitempty" example:"GET /v1/orders?status=open"`
	// Summary describes a call whose kind carries neither a statement nor a
	// request line (a catalog lookup, an object read).
	Summary string `json:"summary,omitempty"`
	// Purpose is the reason the caller stated for the call (#1317).
	Purpose string `json:"purpose,omitempty"`
	// Outcome is one of the ProvenanceOutcome constants.
	Outcome string `json:"outcome" example:"success"`
	// Error is the failure message, for a call that ended in error.
	Error string `json:"error,omitempty"`
	// DurationMS is how long the call took.
	DurationMS int64 `json:"duration_ms,omitempty" example:"143"`
	// Timestamp is when the call started.
	Timestamp time.Time `json:"timestamp"`
}

// ProvenanceRequest asks for a capture of the calls behind one asset write.
type ProvenanceRequest struct {
	// Tool is the tool performing the write.
	Tool string
	// SessionID and UserID identify the caller. They scope the capture: a
	// caller can only ever record its own calls as an asset's sources.
	SessionID string
	UserID    string
	// Sources are the event ids (bare, or in mcp:call:<id> form) the caller
	// named. When set they replace the default window entirely.
	Sources []string
	// Version is the asset version this write produces, when known.
	Version int
	// Own is the capturing call's record of itself, appended after the
	// resolved sources. An export tool knows the statement it just ran and
	// its own audit row does not exist yet, so it states it here.
	Own *ProvenanceCall
}

// ProvenanceCapturer resolves a write's sources into a capture. The platform
// implements it over the audit log; a deployment without one leaves it nil and
// assets record their session and owner but no calls.
type ProvenanceCapturer func(ctx context.Context, req ProvenanceRequest) ProvenanceCapture

// ParseCallReference returns the event id a source string names, accepting
// both the bare id and the mcp:call:<id> reference form, and reports whether
// anything was left after trimming.
func ParseCallReference(source string) (string, bool) {
	id := strings.TrimSpace(source)
	id = strings.TrimPrefix(id, refscheme.Call)
	return id, id != ""
}

// SharePermission defines the access level for a share recipient.
type SharePermission string

const (
	// PermissionViewer allows read-only access.
	PermissionViewer SharePermission = "viewer"
	// PermissionEditor allows read and write access.
	PermissionEditor SharePermission = "editor"
)

// ValidSharePermission checks whether a permission string is valid.
func ValidSharePermission(p string) bool {
	return p == string(PermissionViewer) || p == string(PermissionEditor)
}

// ShareOrigin records how a share came to exist.
type ShareOrigin string

const (
	// OriginExplicit is a share created deliberately by an owner/editor.
	OriginExplicit ShareOrigin = "explicit"
	// OriginPublicLinkLogin is a viewer share auto-created when a user signs
	// in through a public link and had no prior share for the target. It
	// ends when that link does.
	OriginPublicLinkLogin ShareOrigin = "public_link_login"
	// OriginChannelPost is the link share a post to a notification channel
	// created, so the channel's readers can open the asset it links to
	// (#2241). Share.PostedTo names the channel.
	OriginChannelPost ShareOrigin = "channel_post"
	// OriginAccessRequest is the person share an owner's approval of a request
	// for access created (#2090).
	OriginAccessRequest ShareOrigin = "access_request"
	// OriginEditor is a share an editor of the asset made (#2940). Its maker
	// may lose their own access, so having made it opens nothing for them.
	OriginEditor ShareOrigin = "editor"
)

// ShareAccessMode determines who may open a share token. The mode domain and
// the access decision live in pkg/portal/shareaccess; these aliases keep the
// portal's public API and its JSON payloads spelled as before.
type ShareAccessMode = shareaccess.Mode

const (
	// AccessModeRestricted admits only the named recipient
	// (SharedWithUserID or SharedWithEmail) and the share's creator.
	AccessModeRestricted = shareaccess.ModeRestricted
	// AccessModeAuthenticated admits any signed-in platform user.
	AccessModeAuthenticated = shareaccess.ModeAuthenticated
	// AccessModePublic admits anyone holding the token, without sign-in.
	AccessModePublic = shareaccess.ModePublic
)

// Share represents a share link for an asset, collection, or prompt.
// Exactly one of AssetID, CollectionID, or PromptID is set.
type Share struct {
	ID           string `json:"id" example:"share_01HK7R9B"`
	AssetID      string `json:"asset_id,omitempty" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	CollectionID string `json:"collection_id,omitempty"`
	PromptID     string `json:"prompt_id,omitempty"`
	// ResourceID is a managed resource the share is for (#2258).
	ResourceID       string `json:"resource_id,omitempty"`
	Token            string `json:"token" example:"tk_a1b2c3d4e5f6"`
	CreatedBy        string `json:"created_by" example:"alice@example.com"`
	SharedWithUserID string `json:"shared_with_user_id,omitempty"`
	SharedWithEmail  string `json:"shared_with_email,omitempty" example:"bob@example.com"`
	// SharedWithPersona names the persona the share is addressed to (#2089):
	// every person whose roles resolve to it when they open the item, decided
	// then rather than when the share was made. Exclusive with the user and
	// email recipients.
	SharedWithPersona string          `json:"shared_with_persona,omitempty" example:"finance"`
	Permission        SharePermission `json:"permission" example:"viewer"`
	AccessMode        ShareAccessMode `json:"access_mode" example:"restricted"`
	ExpiresAt         *time.Time      `json:"expires_at,omitempty"`
	Revoked           bool            `json:"revoked" example:"false"`
	HideExpiration    bool            `json:"hide_expiration" example:"false"`
	NoticeText        string          `json:"notice_text" example:"Proprietary & Confidential"`
	AccessCount       int             `json:"access_count" example:"3"`
	LastAccessedAt    *time.Time      `json:"last_accessed_at,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	Origin            ShareOrigin     `json:"origin,omitempty" example:"explicit"`
	// PostedTo names the channel a channel_post share's link was posted to,
	// as the person sharing chose it: "#general on slack". Empty for every
	// other origin.
	PostedTo string `json:"posted_to,omitempty" example:"#general on slack"`
	// FromLink is the link a public_link_login share was made from. The
	// database gives such a share the link's end date and ends it with the
	// link.
	FromLink string `json:"-"`
}

// SharedAsset combines an Asset with share metadata for "shared with me" results.
type SharedAsset struct {
	Asset      Asset           `json:"asset"`
	ShareID    string          `json:"share_id" example:"share_01HK7R9B"`
	SharedBy   string          `json:"shared_by" example:"alice@example.com"`
	SharedAt   time.Time       `json:"shared_at"`
	Permission SharePermission `json:"permission" example:"viewer"`
	// ViaPersona names the persona the item reached the person through, when
	// it was shared with a persona rather than with them (#2089).
	ViaPersona string `json:"via_persona,omitempty" example:"finance"`
}

// SharedPromptRef references a prompt shared with a user along with share
// metadata. The prompt body is fetched separately from the prompt store so the
// share store stays decoupled from the prompt domain.
type SharedPromptRef struct {
	PromptID   string
	ShareID    string
	SharedBy   string
	SharedAt   time.Time
	Permission SharePermission
	// ViaPersona names the persona the prompt was shared with (#2089).
	ViaPersona string
}

// SharedTargetRef is one active share grant to a named recipient, whatever kind
// of artifact it points at. portal_shares is a single polymorphic table, so the
// three per-kind list queries (assets, collections, prompts) collapse to one
// where the caller wants recency rather than the artifact body: the session-start
// notice digest names what was shared and when, and dereferences it through the
// portal. TargetName is the artifact's display name, resolved in the same query.
type SharedTargetRef struct {
	ShareID    string
	TargetType string // one of the TargetType* constants
	TargetID   string
	TargetName string
	SharedBy   string
	SharedAt   time.Time
	Permission SharePermission
}

// ShareSummary indicates what kinds of active shares exist for an asset.
type ShareSummary struct {
	HasUserShare  bool `json:"has_user_share" example:"true"`
	HasPublicLink bool `json:"has_public_link" example:"false"`
}

// AssetFilter defines filtering criteria for listing assets.
type AssetFilter struct {
	// Owner scopes the listing to one person's assets, matched on either
	// identifier the row records (see AssetOwner). The zero value scopes to
	// nobody, which is how the administrator's all-assets listing asks for
	// every owner.
	Owner AssetOwner `json:"owner,omitzero"`
	// ProducedBy narrows the listing to the rows one producer wrote, joined to
	// content_producers rather than read off the asset row. It is what scopes a
	// managed-script run to its own outputs: the producer id is the script's,
	// so it survives a rename and a transfer, neither of which the identifiers
	// on the row do (#1579). It is ANDed with Owner when both are set; the zero
	// value narrows nothing.
	ProducedBy ContentProducer `json:"produced_by,omitzero"`
	// Reach scopes the listing to what one person can open, narrowed to its
	// Scope (#2500). It replaces Owner when set: a person's own assets are
	// its mine scope.
	Reach *Reach `json:"-"`
	// Owners narrows to the assets whose owner address is one of these,
	// compared case-insensitively: the author filter.
	Owners []string `json:"owners,omitempty"`
	// IDs narrows to these asset ids: how a ranked page reads its rows.
	IDs         []string `json:"-"`
	ContentType string   `json:"content_type,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	// Tags narrows to the assets carrying every one of these tags, and
	// Metadata to those whose metadata holds every one of these values
	// (#1848); both are ANDed with Tag and with each other.
	Tags     []string          `json:"tags,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Search   string            `json:"search,omitempty"`
	// Status narrows to assets with this status, "none" to those with none
	// (#2502); empty is any.
	Status string `json:"status,omitempty"`
	// Verified narrows to assets carrying an unexpired verification (#2503).
	Verified bool `json:"verified,omitempty"`
	// StarredBy narrows to the assets the person with this library key
	// starred (#3073). It is set only from the caller's own identity, never
	// from a request, so one person's stars never narrow another's listing;
	// empty narrows nothing.
	StarredBy string `json:"-"`
	// Narrow is the further filters a view saves (#2505).
	Narrow AssetNarrow `json:"-"`
	Limit  int         `json:"limit,omitempty"`
	Offset int         `json:"offset,omitempty"`
	// SortBy names the ordering column. It must be a key of
	// AssetSortColumns; anything else falls back to SortUpdatedAt.
	SortBy string `json:"sort_by,omitempty"`
	// SortDir is SortAsc or SortDesc. Anything else falls back to SortDesc.
	SortDir string `json:"sort_dir,omitempty"`
}

// Order returns the ORDER BY clauses for this filter, with unknown columns and
// directions resolved to the defaults.
func (f *AssetFilter) Order() []string {
	return ResolveOrder(f.SortBy, f.SortDir, AssetSortColumns, SortUpdatedAt)
}

// DefaultLimit is the default page size for asset and collection listing.
const DefaultLimit = 50

// MaxLimit caps the maximum number of entities per page.
const MaxLimit = 200

// EffectiveLimit returns the limit with defaults applied.
func (f *AssetFilter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultLimit
	}
	if f.Limit > MaxLimit {
		return MaxLimit
	}
	return f.Limit
}

// AssetUpdate holds mutable fields for updating an asset.
// Pointer fields distinguish "no change" (nil) from "clear to empty" (pointer to "").
type AssetUpdate struct {
	Name               *string  `json:"name,omitempty"`
	Description        *string  `json:"description,omitempty"`
	Tags               []string `json:"tags,omitempty"`
	ContentType        string   `json:"content_type,omitempty"`
	S3Key              string   `json:"s3_key,omitempty"`
	SizeBytes          int64    `json:"size_bytes,omitempty"`
	ThumbnailS3Key     *string  `json:"thumbnail_s3_key,omitempty"`
	ThumbnailDarkS3Key *string  `json:"thumbnail_dark_s3_key,omitempty"`
	// ThumbnailVersion and ThumbnailDarkVersion stamp the asset version a
	// capture was taken from, alongside the key it was written to. A caller
	// setting one of the key fields without its version would record a capture
	// nothing can date, so the thumbnail-upload path sets both together.
	ThumbnailVersion     *int `json:"thumbnail_version,omitempty"`
	ThumbnailDarkVersion *int `json:"thumbnail_dark_version,omitempty"`
	// ThumbnailRenderer, ThumbnailFailure and ThumbnailFailedVersion record
	// what the renderer did with the asset's tile (#1787).
	ThumbnailRenderer      *int    `json:"-"`
	ThumbnailFailure       *string `json:"-"`
	ThumbnailFailedVersion *int    `json:"-"`
	// ReleaseThumbnailClaim ends the lease a replica took to render this
	// asset's tile, so the next change to it is picked up at once rather than
	// when the lease lapses, and clears the attempts counted against it
	// (#1868). Every recorded result sets it.
	ReleaseThumbnailClaim bool `json:"-"`
	// ResetThumbnailAttempts clears the attempts counted against the asset's
	// tile without touching the lease, for a request to draw it again: a
	// worker may be drawing it now (#1868).
	ResetThumbnailAttempts bool `json:"-"`
	HasContent             bool `json:"-"` // set when content replacement provides SizeBytes (even if 0)
	// MaxVersions sets the asset's version-retention cap; nil leaves the
	// column as it is. Zero is a legitimate value (keep every version), which
	// is why this is a pointer and why clearing the override back to "inherit
	// the platform default" needs its own field rather than a magic number.
	MaxVersions *int `json:"max_versions,omitempty"`
	// ClearMaxVersions sets max_versions back to NULL, returning the asset to
	// the deployment default. It wins over MaxVersions if both are set.
	ClearMaxVersions bool `json:"-"`
}

// IsThumbnailOnly reports whether an update carries nothing but the thumbnail
// pointers -- the light and dark keys and the versions each was captured from.
//
// Those columns are written by a capture the platform asked a portal tab to
// take, not by anything the asset's author did, which is why the asset store
// leaves updated_at alone for such an update (#1466). One definition, so the
// paths that build a capture's update and the store that decides whether it is
// a change cannot disagree about what a capture looks like.
func (u AssetUpdate) IsThumbnailOnly() bool {
	return u.hasThumbnailField() && !u.hasAuthoredField()
}

// hasThumbnailField reports whether an update sets any thumbnail pointer.
func (u AssetUpdate) hasThumbnailField() bool {
	return u.ThumbnailS3Key != nil || u.ThumbnailDarkS3Key != nil ||
		u.ThumbnailVersion != nil || u.ThumbnailDarkVersion != nil ||
		u.ThumbnailRenderer != nil || u.ThumbnailFailure != nil || u.ThumbnailFailedVersion != nil ||
		u.ReleaseThumbnailClaim || u.ResetThumbnailAttempts
}

// hasAuthoredField reports whether an update sets any column recording a
// decision its author made: the asset's name, description or tags, replaced
// content, or its version-retention cap.
//
// Every field of AssetUpdate is either checked here or is one of the thumbnail
// pointers; TestAssetUpdateFieldsAreClassified fails when a new one is added
// without being placed on one side or the other.
func (u AssetUpdate) hasAuthoredField() bool {
	return u.Name != nil || u.Description != nil || u.Tags != nil ||
		u.ContentType != "" || u.S3Key != "" || u.HasContent ||
		u.MaxVersions != nil || u.ClearMaxVersions
}

// MaxNameLength is the maximum length for asset names.
const MaxNameLength = 255

// MaxDescriptionLength is the maximum length for asset descriptions.
const MaxDescriptionLength = 2000

// MaxTags is the maximum number of tags per asset.
const MaxTags = 20

// MaxTagLength is the maximum length for a single tag.
const MaxTagLength = 100

// ValidateAssetName checks that a name is non-empty and within length limits.
func ValidateAssetName(name string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return fmt.Errorf("name exceeds %d characters", MaxNameLength)
	}
	return nil
}

// ValidateContentType checks that a content type is present and is one the
// platform stores for content that arrives as a string.
//
// Every door that takes a caller-declared type for string content applies it —
// the REST inline-create endpoint, save_asset and the manage_asset content
// update — so the three admit exactly the same set. The type accepted here is
// what the asset is stored under, and so what later drives its disposition and
// its viewer, which is why the check is an allowlist rather than a denylist.
func ValidateContentType(ct string) error {
	if ct == "" {
		return errors.New("content_type is required")
	}
	if !contenttype.IsStorableText(ct) {
		return fmt.Errorf("unsupported content_type %q; accepted: %s",
			ct, strings.Join(contenttype.StorableTextTypes(), ", "))
	}
	return nil
}

// ValidateContentTypeChange checks the type a content update resolved to
// against the type the asset already carries.
//
// An update may keep whatever the asset carries, including a type no door would
// accept today: an asset that predates the allowlist, or one an export wrote
// from an upstream response, must not become uneditable. Landing on a different
// type is a new declaration and goes through the same check as a create.
func ValidateContentTypeChange(existing, resolved string) error {
	if contenttype.Normalize(existing) == contenttype.Normalize(resolved) {
		return nil
	}
	return ValidateContentType(resolved)
}

// ValidateTags checks tag count and individual tag length.
func ValidateTags(tags []string) error {
	if len(tags) > MaxTags {
		return fmt.Errorf("too many tags: %d (max %d)", len(tags), MaxTags)
	}
	for _, t := range tags {
		if utf8.RuneCountInString(t) > MaxTagLength {
			return fmt.Errorf("tag exceeds %d characters", MaxTagLength)
		}
	}
	return nil
}

// ValidateDescription checks that a description is within length limits.
func ValidateDescription(desc string) error {
	if utf8.RuneCountInString(desc) > MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d characters", MaxDescriptionLength)
	}
	return nil
}

// Thumbnail variants and the filenames they take beside a content object. A
// version's thumbnails live in the same directory as its content, so the whole
// set of objects a version owns is derivable from its content key -- which is
// what lets a prune remove them without a row that records them.
//
// The filenames lead with a dot because that directory is also what a table
// registration points Trino at (#1327). Hive reads every non-hidden object
// under an external location and parses it as CSV, so a thumbnail beside a
// CSV asset's content used to come back as rows of PNG bytes; it skips names
// beginning with "." or "_". Nothing derives a key to read one -- an asset row
// records the key that was written -- so thumbnails captured under the older
// names keep serving, and ThumbnailKeysFor covers both spellings for cleanup.
const (
	// ThumbnailVariantLight is the default thumbnail variant.
	ThumbnailVariantLight = "light"
	// ThumbnailVariantDark is the dark-mode thumbnail variant.
	ThumbnailVariantDark = "dark"

	thumbnailLightFilename = ".thumbnail.png"
	thumbnailDarkFilename  = ".thumbnail_dark.png"

	legacyThumbnailLightFilename = "thumbnail.png"
	legacyThumbnailDarkFilename  = "thumbnail_dark.png"
)

// ThumbnailVariantError is the message a thumbnail endpoint refuses an unknown
// variant with. It names the vocabulary NormalizeThumbnailVariant accepts, so
// it lives beside it: the portal and admin endpoints answer the same parameter
// and must say the same thing about a value neither of them takes.
const ThumbnailVariantError = "variant must be 'light' or 'dark'"

// NormalizeThumbnailVariant resolves the value of a request's variant
// parameter. An empty value is the light/default variant; any spelling other
// than the two named variants is refused rather than defaulted, so a caller
// asking for something this platform does not store is told so instead of
// being handed the light image and left to believe it is the one it asked for.
//
// Both thumbnail endpoints read the parameter through it, so the portal path
// and the admin path cannot disagree about what a variant is called.
func NormalizeThumbnailVariant(v string) (string, bool) {
	switch v {
	case "", ThumbnailVariantLight:
		return ThumbnailVariantLight, true
	case ThumbnailVariantDark:
		return ThumbnailVariantDark, true
	default:
		return "", false
	}
}

// DeriveThumbnailKeyVariant replaces the filename in an S3 key with the
// thumbnail filename for the given variant. Any variant other than
// ThumbnailVariantDark takes the light filename.
func DeriveThumbnailKeyVariant(s3Key, variant string) string {
	filename := thumbnailLightFilename
	if variant == ThumbnailVariantDark {
		filename = thumbnailDarkFilename
	}
	idx := strings.LastIndex(s3Key, "/")
	if idx < 0 {
		return filename
	}
	return s3Key[:idx+1] + filename
}

// AssetContentKey is the object key an asset's content is stored under:
// <prefix>/<owner>/<asset>/<version>/content<ext>, or without the version
// directory when versionID is empty. It is the one construction of that key,
// so every writer honors portal.s3_prefix and an operator's bucket policy or
// lifecycle rule scoped to the prefix covers every asset (#1903). An object
// written under an earlier layout keeps the key its row recorded.
func AssetContentKey(prefix, ownerID, assetID, versionID, ext string) string {
	return strings.TrimPrefix(path.Join(prefix, ownerID, assetID, versionID, "content"+ext), "/")
}

// CollectionThumbnailKey is where each variant of a collection's mosaic is
// stored, under the portal's key prefix (#1903). The dark mosaic is not
// recorded on the row: it is written beside the light one whenever the light
// one is, so the key of the one names the other (#1789).
func CollectionThumbnailKey(prefix, id, variant string) string {
	return strings.TrimPrefix(path.Join(prefix, "collections", id, collectionMosaicName(variant)), "/")
}

// CollectionDarkThumbnailKey is the dark mosaic stored beside the light one at
// lightKey. It is derived from the recorded key rather than rebuilt from the
// prefix, so a mosaic stored under an earlier layout is still found.
func CollectionDarkThumbnailKey(lightKey string) string {
	return path.Join(path.Dir(lightKey), collectionMosaicName(ThumbnailVariantDark))
}

func collectionMosaicName(variant string) string {
	if variant == ThumbnailVariantDark {
		return "thumbnail_dark.png"
	}
	return "thumbnail.png"
}

// StoredThumbnailKey returns the thumbnail key stored for a variant, or the
// empty string when none has been captured yet. The dark variant falls back to
// the light/default key: SVG and raster images only ever store one thumbnail
// and serve it in both modes, and a tile drawn before its family was themeable
// has no dark one until it is redrawn.
func (a Asset) StoredThumbnailKey(variant string) string {
	if variant == ThumbnailVariantDark && a.ThumbnailDarkS3Key != "" {
		return a.ThumbnailDarkS3Key
	}
	return a.ThumbnailS3Key
}

// IsLegacyThumbnailKey reports whether a key names a thumbnail written under
// the spelling used before the leading-dot rename.
//
// Those objects are ordinary files to Trino, which reads every non-hidden
// object under an external location as CSV rows, so a CSV asset thumbnailed
// under them cannot be registered as a table while they sit beside its
// content. Re-capturing under the hidden name and removing the object it
// supersedes is what clears that.
func IsLegacyThumbnailKey(key string) bool {
	name := key
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		name = key[idx+1:]
	}
	return name == legacyThumbnailLightFilename || name == legacyThumbnailDarkFilename
}

// LegacyThumbnailFilenameFor returns the filename a variant's thumbnail was
// written under before the leading-dot rename. It is what a caller matching
// recorded keys against the old spelling compares to -- the refresh queue asks
// it in SQL, IsLegacyThumbnailKey asks it in Go -- so the two cannot answer
// differently about the same object.
func LegacyThumbnailFilenameFor(variant string) string {
	if variant == ThumbnailVariantDark {
		return legacyThumbnailDarkFilename
	}
	return legacyThumbnailLightFilename
}

// ThumbnailKeysFor returns every thumbnail object key that sits beside a
// content key. Thumbnails are regenerated per version and never recorded in a
// version row, so a prune that removed only the content object would cap the
// table and the content bytes while leaving two PNGs per version in the bucket
// forever.
//
// Both the current hidden filenames and the ones written before them are
// returned: a version captured under the older names is still in the bucket,
// and a prune that covered only the current spelling would leave it there.
func ThumbnailKeysFor(contentKey string) []string {
	dir := ""
	if idx := strings.LastIndex(contentKey, "/"); idx >= 0 {
		dir = contentKey[:idx+1]
	}
	return []string{
		dir + thumbnailLightFilename,
		dir + thumbnailDarkFilename,
		dir + legacyThumbnailLightFilename,
		dir + legacyThumbnailDarkFilename,
	}
}

// DefaultMaxVersions is how many versions an asset keeps when neither the asset
// nor the deployment says otherwise. It bounds the one history the platform
// left unbounded: a managed script refreshing one asset hourly writes 24
// versions a day, and nothing else was going to stop it.
const DefaultMaxVersions = 100

// MaxVersionsUnlimited is the retention value that disables pruning entirely.
// It is spelled 0 rather than a negative number so the column can carry a
// non-negative CHECK and every entry point can refuse a negative outright.
const MaxVersionsUnlimited = 0

// ValidateMaxVersions checks a retention cap supplied by a caller. Negative is
// the only rejected value: 0 asks for unlimited history and any positive number
// is a cap the platform will honor, however small.
func ValidateMaxVersions(n int) error {
	if n < 0 {
		return fmt.Errorf("max_versions must be 0 (unlimited) or greater, got %d", n)
	}
	return nil
}

// EffectiveMaxVersions resolves the retention cap that applies to one asset:
// the asset's own override when it has one, the deployment's configured default
// when it does not, and DefaultMaxVersions when the deployment is silent too. A
// returned 0 means unlimited.
//
// Both arguments are pointers because both layers need to distinguish "keep
// every version" (0) from "I have no opinion" (unset), and an int cannot carry
// both.
func EffectiveMaxVersions(assetOverride, platformDefault *int) int {
	if assetOverride != nil {
		return normalizeMaxVersions(*assetOverride)
	}
	if platformDefault != nil {
		return normalizeMaxVersions(*platformDefault)
	}
	return DefaultMaxVersions
}

// normalizeMaxVersions folds a stored or configured value into the two states
// the prune understands. A negative value cannot be entered through any surface
// and cannot pass the column's CHECK, so reaching one here means the value was
// written by something that bypassed both; it is read as unlimited, because
// deleting history on the strength of a value nobody could have meant is the
// worse of the two failures.
func normalizeMaxVersions(n int) int {
	if n < 0 {
		return MaxVersionsUnlimited
	}
	return n
}

// DefaultNoticeText is the notice shown on public shares when no custom text
// is provided. It lives with the share domain so the portal handlers and the
// out-of-package share creators (e.g. the export adapters) apply one default
// rather than each re-declaring the literal.
const DefaultNoticeText = "Proprietary & Confidential. Only share with authorized viewers."

// MaxNoticeTextLength is the maximum length for share notice text.
const MaxNoticeTextLength = 500

// ValidateNoticeText checks that notice text is within length limits.
func ValidateNoticeText(text string) error {
	if utf8.RuneCountInString(text) > MaxNoticeTextLength {
		return fmt.Errorf("notice_text exceeds %d characters", MaxNoticeTextLength)
	}
	return nil
}

// MaxShareMessageLength is the maximum length for the personal note a sharer
// may attach to a share.
const MaxShareMessageLength = 500

// shareMessageTag matches the start of an HTML tag: "<" followed by an
// optional slash and a name or declaration character. It deliberately does not
// match a bare "<" or ">", so plain prose like "margin > 40%" stays legal.
var shareMessageTag = regexp.MustCompile(`<\s*/?\s*[a-zA-Z!]`)

// shareMessageLink matches the link forms mail clients turn into clickable
// anchors, plus the schemes that would be dangerous if one ever did: an
// explicit scheme separator, a "www." host, or a named scheme.
var shareMessageLink = regexp.MustCompile(`(?i)(://|\bwww\.|\b(?:https?|mailto|data|javascript|file|ftp)\s*:)`)

// ValidateShareMessage checks the optional personal note a sharer attaches to
// a share. The note is plain text and travels only in the notification email.
//
// The email is a message the recipient's employer sends them, so its body is
// trusted in a way arbitrary web content is not. Markup and links are rejected
// here rather than escaped alone: escaping stops a note from rendering as
// markup, but a plausible-looking link inside a platform email is a phishing
// vector regardless of how it is encoded. Rendering escapes as well, so the
// two defenses are independent.
func ValidateShareMessage(message string) error {
	if utf8.RuneCountInString(message) > MaxShareMessageLength {
		return fmt.Errorf("message exceeds %d characters", MaxShareMessageLength)
	}
	if shareMessageTag.MatchString(message) {
		return errors.New("message must be plain text: remove HTML tags")
	}
	if shareMessageLink.MatchString(message) {
		return errors.New("message must be plain text: remove links")
	}
	return nil
}

// MaxChangeSummaryLength is the maximum length for a version change summary.
const MaxChangeSummaryLength = 500

// ChangeSummaryOf is the change summary a header holds, fallback for none, cut
// to MaxChangeSummaryLength characters. A header holds no letters beyond
// Latin-1, so a page sends UTF-8” and the text percent-encoded (#3365).
func ChangeSummaryOf(header, fallback string) string {
	if encoded, ok := strings.CutPrefix(header, "UTF-8''"); ok {
		if text, err := url.PathUnescape(encoded); err == nil && utf8.ValidString(text) {
			header = text
		}
	}
	letters := []rune(strings.TrimSpace(header))
	if len(letters) == 0 {
		return fallback
	}
	return string(letters[:min(len(letters), MaxChangeSummaryLength)])
}

// ValidateChangeSummary checks that a change summary is within length limits.
func ValidateChangeSummary(s string) error {
	if utf8.RuneCountInString(s) > MaxChangeSummaryLength {
		return fmt.Errorf("change_summary exceeds %d characters", MaxChangeSummaryLength)
	}
	return nil
}

// --- Collection types ---

// CollectionConfig holds extensible per-collection settings.
type CollectionConfig struct {
	ThumbnailSize string `json:"thumbnail_size,omitempty" example:"medium"` // "large", "medium", "small", "none"
}

// Collection represents a curated, ordered group of assets organized into sections.
type Collection struct {
	ID             string              `json:"id" example:"col_01HK7R8Z"`
	OwnerID        string              `json:"owner_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OwnerEmail     string              `json:"owner_email" example:"alice@example.com"`
	Name           string              `json:"name" example:"Q4 Performance Review"`
	Description    string              `json:"description" example:"Executive collection with revenue dashboards"`
	ThumbnailS3Key string              `json:"thumbnail_s3_key,omitempty"`
	Config         CollectionConfig    `json:"config"`
	Sections       []CollectionSection `json:"sections"`
	AssetTags      []string            `json:"asset_tags,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
	DeletedAt      *time.Time          `json:"deleted_at,omitempty"`
}

// CollectionSection is an ordered section within a collection.
type CollectionSection struct {
	ID           string           `json:"id" example:"sec_01HK7R9C"`
	CollectionID string           `json:"collection_id" example:"col_01HK7R8Z"`
	Title        string           `json:"title" example:"Overview"`
	Description  string           `json:"description" example:"High-level revenue and KPI snapshots"`
	Position     int              `json:"position" example:"0"`
	Items        []CollectionItem `json:"items"`
	CreatedAt    time.Time        `json:"created_at"`
}

// CollectionItem is an ordered reference to an asset within a section.
// Asset* fields are populated by the store on read (JOIN with portal_assets).
type CollectionItem struct {
	ID               string `json:"id" example:"item_01HK7R9D"`
	SectionID        string `json:"section_id" example:"sec_01HK7R9C"`
	AssetID          string `json:"asset_id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Position         int    `json:"position" example:"0"`
	AssetName        string `json:"asset_name,omitempty" example:"Q4 Revenue Dashboard"`
	AssetContentType string `json:"asset_content_type,omitempty" example:"text/html"`
	AssetThumbnail   string `json:"asset_thumbnail_s3_key,omitempty"`
	// AssetThumbnailDark is the asset's dark-mode capture, empty for a content
	// type that carries its own colors and stores one image for both modes.
	// The two versions are the asset versions each capture was taken from; a
	// collection tile puts them in the URL so a re-capture is a new URL and is
	// fetched rather than served from the hour the previous one is cached for.
	AssetThumbnailDark        string `json:"asset_thumbnail_dark_s3_key,omitempty"`
	AssetThumbnailVersion     int    `json:"asset_thumbnail_version"`
	AssetThumbnailDarkVersion int    `json:"asset_thumbnail_dark_version"`
	// AssetThumbnailRenderer is the generation that drew the asset's tiles,
	// which goes in the URL with the versions for the same reason (#1789).
	AssetThumbnailRenderer int       `json:"asset_thumbnail_renderer"`
	AssetDescription       string    `json:"asset_description,omitempty" example:"Interactive revenue breakdown"`
	CreatedAt              time.Time `json:"created_at"`
}

// CollectionFilter defines filtering criteria for listing collections.
type CollectionFilter struct {
	OwnerID string `json:"owner_id,omitempty"`
	// Reach scopes the listing to the collections one person can open,
	// narrowed to its Scope (#2500): owned, or named by an active collection
	// share. It replaces OwnerID when set.
	Reach *Reach `json:"-"`
	// Owners narrows to the collections whose owner address is one of these:
	// the author filter.
	Owners []string `json:"owners,omitempty"`
	// IDs narrows to these collection ids: how a ranked page reads its rows.
	IDs []string `json:"-"`
	// ProducedBy narrows the listing to the collections one producer created,
	// joined to content_producers. It is what scopes a managed-script run to
	// its own collections: the owner id such a row records is the principal
	// script:<name>, and a script name is unique only within its owner, so two
	// people who each keep a daily-sales share one owner id (#1579). The
	// producer id is the script's and shares nothing.
	//
	// The zero value narrows nothing, which is what a person passes: their own
	// owner id already names one person.
	ProducedBy ContentProducer `json:"produced_by,omitzero"`
	Search     string          `json:"search,omitempty"`
	Limit      int             `json:"limit,omitempty"`
	Offset     int             `json:"offset,omitempty"`
	// SortBy names the ordering column. It must be a key of
	// CollectionSortColumns; anything else falls back to SortUpdatedAt.
	SortBy string `json:"sort_by,omitempty"`
	// SortDir is SortAsc or SortDesc. Anything else falls back to SortDesc.
	SortDir string `json:"sort_dir,omitempty"`
}

// Order returns the ORDER BY clauses for this filter, with unknown columns and
// directions resolved to the defaults.
func (f *CollectionFilter) Order() []string {
	return ResolveOrder(f.SortBy, f.SortDir, CollectionSortColumns, SortUpdatedAt)
}

// EffectiveLimit returns the limit with defaults applied.
func (f *CollectionFilter) EffectiveLimit() int {
	if f.Limit <= 0 {
		return DefaultLimit
	}
	if f.Limit > MaxLimit {
		return MaxLimit
	}
	return f.Limit
}

// SharedCollection combines a Collection with share metadata.
type SharedCollection struct {
	Collection Collection      `json:"collection"`
	ShareID    string          `json:"share_id" example:"share_01HK7R9E"`
	SharedBy   string          `json:"shared_by" example:"alice@example.com"`
	SharedAt   time.Time       `json:"shared_at"`
	Permission SharePermission `json:"permission" example:"viewer"`
	// ViaPersona names the persona the collection was shared with (#2089).
	ViaPersona string `json:"via_persona,omitempty" example:"finance"`
}

// MaxCollectionDescriptionLength is the maximum length for collection descriptions.
const MaxCollectionDescriptionLength = 50000

// MaxSectionDescriptionLength is the maximum length for section descriptions.
const MaxSectionDescriptionLength = 10000

// MaxSectionTitleLength is the maximum length for section titles.
const MaxSectionTitleLength = 255

// MaxSections is the maximum number of sections per collection.
const MaxSections = 50

// MaxItemsPerSection is the maximum number of items per section.
const MaxItemsPerSection = 100

// ValidateCollectionName checks that a collection name is valid.
func ValidateCollectionName(name string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return fmt.Errorf("name exceeds %d characters", MaxNameLength)
	}
	return nil
}

// ValidateCollectionDescription checks collection description length.
func ValidateCollectionDescription(desc string) error {
	if utf8.RuneCountInString(desc) > MaxCollectionDescriptionLength {
		return fmt.Errorf("description exceeds %d characters", MaxCollectionDescriptionLength)
	}
	return nil
}

// ValidateSectionTitle checks section title length.
func ValidateSectionTitle(title string) error {
	if utf8.RuneCountInString(title) > MaxSectionTitleLength {
		return fmt.Errorf("title exceeds %d characters", MaxSectionTitleLength)
	}
	return nil
}

// ValidateSectionDescription checks section description length.
func ValidateSectionDescription(desc string) error {
	if utf8.RuneCountInString(desc) > MaxSectionDescriptionLength {
		return fmt.Errorf("description exceeds %d characters", MaxSectionDescriptionLength)
	}
	return nil
}

// ValidateSections checks sections count and content validity.
func ValidateSections(sections []CollectionSection) error {
	if len(sections) > MaxSections {
		return fmt.Errorf("too many sections: %d (max %d)", len(sections), MaxSections)
	}
	for i, s := range sections {
		if err := ValidateSectionTitle(s.Title); err != nil {
			return fmt.Errorf("section %d: %w", i, err)
		}
		if err := ValidateSectionDescription(s.Description); err != nil {
			return fmt.Errorf("section %d: %w", i, err)
		}
		if len(s.Items) > MaxItemsPerSection {
			return fmt.Errorf("section %d: too many items: %d (max %d)", i, len(s.Items), MaxItemsPerSection)
		}
	}
	return nil
}

// MaxEmailLength is the maximum length for an email address (RFC 5321).
const MaxEmailLength = 254

// ParseEmail reduces recipient input to the bare address it names, lowercased.
//
// It accepts both a plain address and the "Display Name <user@example.com>"
// form mail clients put on the clipboard, because that is what people paste
// into a share field. Storing the display form verbatim produced a share that
// matched no signed-in user and a notification addressed to a string no mail
// server would route, so the display name is stripped here rather than
// anywhere downstream: every door that accepts a recipient stores what this
// returns.
//
// The domain must contain a dot, which keeps single-label hosts
// ("user@localhost") out of a recipient field whose value is mailed to.
func ParseEmail(input string) (string, error) {
	input = strings.TrimSpace(input)
	if len(input) > MaxEmailLength {
		return "", fmt.Errorf("email exceeds %d characters", MaxEmailLength)
	}
	addr, err := mail.ParseAddress(input)
	if err != nil {
		return "", errors.New("invalid email address")
	}
	local, domain, ok := strings.Cut(addr.Address, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") {
		return "", errors.New("invalid email address")
	}
	return strings.ToLower(addr.Address), nil
}

// ValidateEmail reports whether recipient input names a usable address. It is
// exactly ParseEmail's verdict: a value that cannot be reduced to a bare
// address is rejected rather than stored raw.
func ValidateEmail(email string) error {
	_, err := ParseEmail(email)
	return err
}

// CollectionThumbnailWork is one collection whose tile the renderer owes: the
// mosaic it holds now, and Source, the member tiles it should be composed
// from (#1787). An empty Source means no member has a tile, and the mosaic the
// collection holds, if any, is cleared.
type CollectionThumbnailWork struct {
	ID             string
	ThumbnailS3Key string
	Source         string
	// Attempts is how many claims have been taken on the collection since
	// its last recorded mosaic or failure, counting this one (#1868).
	Attempts int
}
