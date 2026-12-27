// Package resource provides the data layer for human-uploaded reference
// material (samples, playbooks, templates, references). Resources are
// scoped to global, persona, or user visibility and stored as blobs in
// S3 with metadata in PostgreSQL.
package resource

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// Scope defines the visibility level of a resource.
type Scope string

const (
	// ScopeGlobal is visible to every authenticated user.
	ScopeGlobal Scope = libscope.Global
	// ScopePersona is visible to users operating under the named persona.
	ScopePersona Scope = libscope.Persona
	// ScopeUser is visible only to the owning user.
	ScopeUser Scope = libscope.User
	// ScopeProject is a project's Resources folder (#2892), keyed by the
	// project's id: its team reads it, Leads and Members write it.
	ScopeProject Scope = libscope.Project
)

// Resource represents a human-uploaded reference material entry.
type Resource struct {
	ID      string `json:"id" example:"res_01HK7R9F"`
	Scope   Scope  `json:"scope" example:"persona"`
	ScopeID string `json:"scope_id,omitempty" example:"data-engineer"` // persona name or user sub; empty for global
	// Path is the slash-separated folder path this resource is filed under
	// inside its library, and the tail of its URI ahead of the filename. A
	// one-segment path is what every resource carried before folders (#1529).
	Path     string `json:"path" example:"runbooks/etl"`
	Filename string `json:"filename" example:"etl-runbook.md"`
	// OriginalFilename is the name the file was given, before the address
	// lowercased it (#3026): README.md is filed at readme.md and recorded here
	// as README.md. It is cleaned like the address apart from case, so it is
	// always a spelling of Filename and never names another file. A download
	// offers the file under it; nothing looks a file up by it. Empty for a
	// file filed before it was recorded.
	OriginalFilename string    `json:"original_filename,omitempty" example:"ETL-Runbook.md"`
	DisplayName      string    `json:"display_name" example:"ETL Runbook"`
	Description      string    `json:"description" example:"Step-by-step procedures for ETL pipeline operations"`
	MIMEType         string    `json:"mime_type" example:"text/markdown"`
	SizeBytes        int64     `json:"size_bytes" example:"34000"`
	S3Key            string    `json:"s3_key" example:"resources/res_01HK7R9F/etl-runbook.md"`
	URI              string    `json:"uri" example:"mcp://persona/data-engineer/runbooks/etl-runbook.md"`
	Tags             []string  `json:"tags"`
	UploaderSub      string    `json:"uploader_sub" example:"550e8400-e29b-41d4-a716-446655440000"`
	UploaderEmail    string    `json:"uploader_email" example:"marcus.johnson@example.com"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	// LastReadAt is when the resource's content was last served through any
	// surface, stamped by the read recorder. NULL means never read since the
	// deployment began auditing reads (#1014). It is the durable answer, unlike
	// the audit-derived Usage.LastReadAt, which is bounded by audit retention.
	LastReadAt *time.Time `json:"last_read_at,omitempty"`
	// Usage is the audit-derived read activity of this resource. It is not a
	// stored column: the detail read fills it from the audit rollup, and it is
	// absent everywhere the rollup was not consulted.
	Usage *Usage `json:"usage,omitempty"`
	// VisibleFrom and VisibleUntil are when sites show the file (#3253): it is
	// on no site before the first or from the second on. Nil is always. They
	// change nothing about who opens the file here.
	VisibleFrom  *time.Time `json:"visible_from,omitempty" example:"2027-03-01T16:00:00Z"`
	VisibleUntil *time.Time `json:"visible_until,omitempty" example:"2027-04-01T16:00:00Z"`
	// OnSites is the sites that make pages from the file, filled by the detail
	// read alone and absent when none does.
	OnSites *fileSites `json:"on_sites,omitempty"`

	// ThumbnailS3Key and ThumbnailDarkS3Key are the captured PNGs stored beside
	// the resource's own object, empty until one is taken (#1554). The library
	// used to draw the original file scaled down instead, which meant a
	// non-image had no tile at all and an image cost its full size to show.
	ThumbnailS3Key     string `json:"thumbnail_s3_key,omitempty"`
	ThumbnailDarkS3Key string `json:"thumbnail_dark_s3_key,omitempty"`
	// ThumbnailCapturedAt and ThumbnailDarkCapturedAt are when each capture was
	// taken. A capture older than the resource's UpdatedAt is behind the file it
	// came from, which is what the pending list is built on; see migration
	// 000134 for why this is a timestamp rather than a version.
	ThumbnailCapturedAt     *time.Time `json:"thumbnail_captured_at,omitempty"`
	ThumbnailDarkCapturedAt *time.Time `json:"thumbnail_dark_captured_at,omitempty"`
	// ThumbnailRenderer is the generation of the renderer that drew the tile.
	// A tile from an older generation still serves and is drawn again (#1787).
	// A reader puts it in the tile's URL: a redraw by a new generation keeps
	// the capture time, and without it a browser would show the old picture
	// for the hour it is cached for (#1789).
	ThumbnailRenderer int `json:"thumbnail_renderer"`
	// IndexPolicy is how search indexes this file (#2111): "full" (its
	// metadata and a prefix of its content), "metadata" (name, description,
	// folder, filename and tags), or "none" (not indexed; found by listing and
	// by its folder's own search entry). IndexPolicyExplicit is whether a
	// writer chose it; a policy the operator's rules gave is the one a
	// reclassification may change.
	IndexPolicy         string `json:"index_policy" example:"full"`
	IndexPolicyExplicit bool   `json:"index_policy_explicit" example:"false"`
	// ThumbnailFailure is why the renderer could not draw this file's tile,
	// and ThumbnailFailedAt the UpdatedAt of the file it tried. The failure
	// holds until the file changes or the tile is asked for again, so a file
	// the renderer cannot draw is not retried forever and the reason is
	// visible.
	ThumbnailFailure  string     `json:"thumbnail_failure,omitempty"`
	ThumbnailFailedAt *time.Time `json:"thumbnail_failed_at,omitempty"`
	// ThumbnailSkipped says why this file is never given a tile, and
	// ThumbnailSourceLimit the bound it is held to: "over_source_limit" when
	// it is larger than thumbnails.max_source_bytes (or large_source_bytes
	// for its family). Empty when it is drawn, pending, or of a type no tile
	// is drawn for, which is what tells "skipped" from "not drawn yet"
	// (#2072). Derived on read, never stored.
	ThumbnailSkipped     string `json:"thumbnail_skipped,omitempty"`
	ThumbnailSourceLimit int64  `json:"thumbnail_source_limit,omitempty"`
	// ThumbnailAttempts is how many claims the renderer has taken on this
	// file since its last recorded tile or failure, counting the claim it
	// was returned by. It is filled only by ThumbnailWork.ClaimThumbnailWork
	// (#1868).
	ThumbnailAttempts int `json:"-"`
}

// Sort names an ordering for the list path.
type Sort string

const (
	// SortUpdated orders by most recently updated, the default.
	SortUpdated Sort = "updated"
	// SortLastRead orders by most recently read, never-read resources last.
	// It is what a curator hunting dead weight sorts by.
	SortLastRead Sort = "last_read"
	// SortUpdatedAsc orders by least recently updated first. It and the sorts
	// below are the file manager's column sorts (#1872): a folder is paged, so
	// a column header sorts on the server or it sorts only what has arrived.
	SortUpdatedAsc Sort = "updated_asc"
	// SortName orders by display name, A to Z.
	SortName Sort = "name"
	// SortNameDesc orders by display name, Z to A.
	SortNameDesc Sort = "name_desc"
	// SortSize orders by size, smallest first.
	SortSize Sort = "size"
	// SortSizeDesc orders by size, largest first.
	SortSizeDesc Sort = "size_desc"
)

// sortOrders maps each sort to its SQL ordering. Every ordering ends on id, so
// two rows that tie keep one order from page to page.
var sortOrders = map[Sort]string{
	SortLastRead:   "last_read_at DESC NULLS LAST, updated_at DESC",
	SortUpdatedAsc: "updated_at ASC, id",
	SortName:       "lower(display_name) ASC, id",
	SortNameDesc:   "lower(display_name) DESC, id",
	SortSize:       "size_bytes ASC, id",
	SortSizeDesc:   "size_bytes DESC, id",
}

// orderBy is the filter's SQL ordering.
func (f *Filter) orderBy() string {
	if f.ByID {
		return "id"
	}
	return f.Sort.orderByClause()
}

// orderByClause maps a sort to its SQL ordering. An unknown value falls back to
// the default so a malformed query parameter degrades to the normal list rather
// than failing or reaching the SQL.
func (s Sort) orderByClause() string {
	if o, ok := sortOrders[s]; ok {
		return o
	}
	return "updated_at DESC"
}

// Filter specifies criteria for listing resources.
type Filter struct {
	Scopes []ScopeFilter // visibility scopes (derived from claims)
	// Path narrows the listing to one folder and everything beneath it. Empty
	// is the whole library. It is a prefix rather than an equality so opening a
	// folder reports what the folder holds, subfolders included, which is what
	// makes a count under a folder mean anything.
	Path string
	// Direct narrows Path to the one level it names: only the resources
	// filed at exactly that path, none beneath it. A folder view lists its
	// own files this way, so the page it fetches, the count it reports
	// and whether there is more to load all describe what is on screen;
	// the subfolders are drawn from the facets, which count every depth
	// (#1837). With an empty Path that level is the top of the library
	// (#3636).
	Direct bool
	Tag    string // optional tag filter
	Query  string // optional text search in display_name, description, path, filename and tags
	Sort   Sort   // ordering; empty selects SortUpdated
	Limit  int
	Offset int
	// ByID orders by id, which no edit or move changes, whatever Sort says. With
	// AfterID, the last id of a page, it reads the next page, which neither
	// repeats nor leaves out a resource when others come and go.
	ByID bool
	// AfterID narrows the listing to the resources whose id follows this one.
	AfterID string
	// AllScopes lists every library in the deployment, whatever Scopes holds.
	//
	// It is the one predicate a set of (scope, scope_id) pairs cannot express:
	// the user libraries are keyed by subject and address, and the platform
	// keeps no roster of them to enumerate, so "every library" has to be said
	// rather than listed. Only a platform administrator's unnarrowed listing
	// sets it (ListScopes), and nothing else in the package reads Scopes when
	// it is set.
	AllScopes bool
	// IDs narrows the listing to these resources; nil narrows nothing, and an
	// empty set that is not nil lists nothing (#3157).
	IDs []string
}

// Folder is one folder of a library and how much it holds.
//
// A folder exists because it was created or because a resource was filed
// under it, and it stays when its last file leaves (#1872). Count is everything
// beneath it at every depth, which is what makes the number on a folder mean
// something to somebody deciding whether to open it.
type Folder struct {
	// Path is the folder's full slash-separated path inside its library.
	Path string `json:"path" example:"data/media-manager"`
	// Count is the resources filed at this path and beneath it.
	Count int `json:"count" example:"12"`
	// UpdatedAt is the latest change beneath the folder: the newest update
	// of a file in it, or when it was created if that is later.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	// Subfolders is how many folders are directly inside this one. A level
	// read (the facets route's parent, #2837) reports it, so a tree drawn one
	// level at a time knows which folders open without reading beneath them;
	// the whole-tree read leaves it out.
	Subfolders *int `json:"subfolders,omitempty" example:"3"`
	// Bytes is the size of the files beneath the folder at every depth,
	// added up: what a zip of the folder holds (#3153). A level read
	// reports it; the whole-tree read leaves it out.
	Bytes *int64 `json:"bytes,omitempty" example:"3435973837"`
}

// ScopeFilter identifies a single scope+id pair for visibility filtering.
type ScopeFilter struct {
	Scope   Scope
	ScopeID string // empty for global
}

// Update holds mutable fields for a PATCH operation.
//
// Scope and ScopeID are the move (#1502) and are not metadata: they change who
// can see the file and they change its canonical URI. They travel on the same
// request because the permission check a move needs is the one the update route
// already runs -- the caller must be able to modify the resource before the
// destination is even considered -- and splitting them would have meant a second
// route re-deriving CanModifyResource.
type Update struct {
	DisplayName *string  `json:"display_name,omitempty"`
	Description *string  `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Path refiles the resource in another folder of its library. Like Scope it
	// is not metadata: the folder path is half of the resource's URI, so an edit
	// to it rewrites the address and records the one it vacated (#1528).
	Path *string `json:"path,omitempty"`
	// Scope names the library to move the resource into. Nil leaves it where it
	// is, which is what every request that is not a move sends.
	Scope *Scope `json:"scope,omitempty"`
	// ScopeID is the persona name or the user's sub or address, and is empty for
	// the global library. It is read only when Scope is set: a scope id on its
	// own names no library.
	ScopeID *string `json:"scope_id,omitempty"`
	// Index changes how search indexes the file: "full", "metadata" or "none"
	// (#2111). The value stored is the one the operator's ceiling allows, and
	// it is recorded as chosen.
	Index *string `json:"index,omitempty"`
	// MIMEType changes the file's type in place, without new content (#3025).
	// It is checked against the stored bytes and the file's name with the rule
	// a create's declaration meets (Retype), and needs the authority to change
	// the file, not only to edit its details.
	MIMEType *string `json:"content_type,omitempty" example:"image/svg+xml"`
	// VisibleFrom and VisibleUntil change when sites show the file (#3253): an
	// ISO 8601 time with its zone, or "" to clear it. They need the authority
	// to change the file.
	VisibleFrom  *string `json:"visible_from,omitempty" example:"2027-03-01T08:00:00-08:00"`
	VisibleUntil *string `json:"visible_until,omitempty" example:"2027-04-01T08:00:00-07:00"`
	// Times is the two read and checked against the file's own (parseTimes),
	// which is what the store writes. Not part of the request body.
	Times timesChange `json:"-"`
	// Origin is the writer a rule matches an index change by; the PATCH route
	// leaves it empty, an upload. Not part of the request body.
	Origin indexpolicy.Origin `json:"-"`
	// ThumbnailS3Key and ThumbnailCapturedAt record a capture (#1554). They are
	// written by the capture route alone and are not part of the metadata edit
	// the PATCH route accepts: a person editing a description is not saying
	// anything about the image.
	ThumbnailS3Key      *string    `json:"-"`
	ThumbnailCapturedAt *time.Time `json:"-"`
	// ThumbnailVariant names which of the two a capture is for. Empty is the
	// light one.
	ThumbnailVariant string `json:"-"`
}

// Fields reports whether the update carries any metadata edit. A request that is
// only a move has none, and applying an empty Update would still bump
// updated_at and drop the stored embedding for nothing.
func (u Update) Fields() bool {
	return u.reindexes() || u.siteTimes().Named()
}

// reindexes reports an edit of something search reads.
func (u Update) reindexes() bool {
	return u.DisplayName != nil || u.Description != nil || u.Tags != nil || u.Index != nil || u.MIMEType != nil
}

// siteTimes is the update's change to when sites show the file.
func (u Update) siteTimes() siteTimes {
	return siteTimes{From: u.VisibleFrom, Until: u.VisibleUntil}
}

// Relocates reports whether the update moves the resource: into another
// library, into another folder, or both. The two travel together because they
// are the two halves of one URI, and an edit touching either rewrites the
// address once rather than twice (#1528).
func (u Update) Relocates() bool {
	return u.Scope != nil || u.Path != nil
}

// Move is a resource's new home: the resource, the library it is filed in, the
// folder path it takes inside it, the URI those two compose, and the URI it is
// leaving.
//
// FromURI is carried rather than re-read inside the store so the alias the move
// records is the address the caller checked its permissions and its collision
// against, not whatever the row happened to say a moment later.
type Move struct {
	// ID is the resource being refiled. It is on the value rather than a
	// separate argument because a folder rename hands the store a batch.
	ID      string
	Scope   Scope
	ScopeID string
	Path    string
	URI     string
	FromURI string
	// From is where the resource was filed and the policy it is indexed under
	// (#2111): a file that is not indexed itself changes the summary of the
	// folder it leaves and of the one it joins. An unset policy is read as
	// indexed, so the file is handed to the index worker as before.
	From From
	// Times changes when sites show the file (#3253), written with the move so
	// a file moved into a site's folder is never shown before its time.
	Times timesChange
}

// From is a moved resource's place before the move.
type From struct {
	Library     ScopeFilter
	Path        string
	IndexPolicy string
}

// fromOf records where r is before it moves.
func fromOf(r *Resource) From {
	return From{Library: ScopeFilter{Scope: r.Scope, ScopeID: r.ScopeID}, Path: r.Path, IndexPolicy: r.IndexPolicy}
}
