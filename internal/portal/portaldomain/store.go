package portaldomain

import (
	"cmp"
	"context"
	"fmt"
	"time"
)

// Target-type discriminators shared by shares and threads. Exactly one of the
// object targets (asset/collection/prompt/knowledge page) is set on a
// polymorphic row; a standalone thread has none.
const (
	TargetTypeAsset         = "asset"
	TargetTypeCollection    = "collection"
	TargetTypePrompt        = "prompt"
	TargetTypeKnowledgePage = "knowledge_page"
	TargetTypeProject       = "project"
	TargetTypeStandalone    = "standalone"
)

// AssetStore persists and queries portal assets.
type AssetStore interface {
	Insert(ctx context.Context, asset Asset) error
	Get(ctx context.Context, id string) (*Asset, error)
	GetByIDs(ctx context.Context, ids []string) (map[string]*Asset, error)
	GetByIdempotencyKey(ctx context.Context, ownerID, key string) (*Asset, error)
	List(ctx context.Context, filter AssetFilter) ([]Asset, int, error)
	Update(ctx context.Context, id string, updates AssetUpdate) error
	// AppendProvenanceCapture adds one capture to the end of the asset's
	// provenance, leaving the captures already recorded untouched. Updating an
	// asset's content is new work with its own sources, so each write appends
	// rather than replacing what the previous write recorded (#1320).
	AppendProvenanceCapture(ctx context.Context, id string, capture ProvenanceCapture) error
	// ListProvenanceCaptures returns one page of an asset's captures, newest
	// first, alongside how many it holds. It is how a reader reaches the
	// captures a single asset read leaves out: that read carries only the
	// newest ProvenanceCapturesInline of them, because nothing bounds how many
	// a refreshed asset accumulates (#1623).
	ListProvenanceCaptures(ctx context.Context, id string, offset, limit int) ([]ProvenanceCapture, int, error)
	SoftDelete(ctx context.Context, id string) error
}

// VersionStore persists and queries asset version history.
type VersionStore interface {
	// CreateVersion atomically assigns the next version number and records
	// the version. It returns the assigned version number. The Version field
	// in the input is ignored — the actual number is determined by locking
	// the asset row and incrementing current_version.
	CreateVersion(ctx context.Context, version AssetVersion) (int, error)
	ListByAsset(ctx context.Context, assetID string, limit, offset int) ([]AssetVersion, int, error)
	GetByVersion(ctx context.Context, assetID string, version int) (*AssetVersion, error)
	GetLatest(ctx context.Context, assetID string) (*AssetVersion, error)
}

// ShareStore persists and queries share links for assets, collections, and prompts.
type ShareStore interface {
	// Insert stores the share and fills share.CreatedAt with the timestamp
	// the row was written with, so the caller renders the same value a later
	// read of that share returns rather than a zero time (#1511).
	Insert(ctx context.Context, share *Share) error
	GetByID(ctx context.Context, id string) (*Share, error)
	GetByToken(ctx context.Context, token string) (*Share, error)
	ListByAsset(ctx context.Context, assetID string) ([]Share, error)
	ListByCollection(ctx context.Context, collectionID string) ([]Share, error)
	ListByPrompt(ctx context.Context, promptID string) ([]Share, error)
	GetUserCollectionPermission(ctx context.Context, collectionID, userID, email string) (SharePermission, error)
	// GetUserCollectionPermissions is GetUserCollectionPermission for a page
	// of collections in one read: each id the caller holds a live share of,
	// with the highest permission one grants (#2740).
	GetUserCollectionPermissions(ctx context.Context, collectionIDs []string, userID, email string) (map[string]SharePermission, error)
	ListSharedWithUser(ctx context.Context, userID, email string, limit, offset int) ([]SharedAsset, int, error)
	ListSharedCollectionsWithUser(ctx context.Context, userID, email string, limit, offset int) ([]SharedCollection, int, error)
	ListSharedPromptsWithUser(ctx context.Context, userID, email string) ([]SharedPromptRef, error)
	// ListSharedWithUserSince returns the active share grants naming this user
	// -- assets, collections, and prompts alike -- created after since, newest
	// first, capped at limit. It answers "what was shared with me lately"
	// without loading each artifact's body, which is what the session-start
	// notice digest needs (#1278). A link share nobody was named on is not a
	// share with this user and never appears.
	ListSharedWithUserSince(ctx context.Context, userID, email string, since time.Time, limit int) ([]SharedTargetRef, error)
	ListActiveShareSummaries(ctx context.Context, assetIDs []string) (map[string]ShareSummary, error)
	ListActiveCollectionShareSummaries(ctx context.Context, collectionIDs []string) (map[string]ShareSummary, error)
	GetUserAssetPermissionViaCollection(ctx context.Context, assetID, userID, email string) (SharePermission, error)
	GetActiveShareForTarget(ctx context.Context, targetType, targetID, userID, email string) (*Share, error)
	Revoke(ctx context.Context, id string) error
	// SetPermission changes a share's permission in place (#2291).
	SetPermission(ctx context.Context, id string, perm SharePermission) error
	// UpdateLink changes a link share's mode, expiry and notice in place,
	// keeping its token (#2291).
	UpdateLink(ctx context.Context, id string, u LinkUpdate) error
	IncrementAccess(ctx context.Context, id string) error
}

// CollectionStore persists and queries portal collections.
type CollectionStore interface {
	Insert(ctx context.Context, c Collection) error
	Get(ctx context.Context, id string) (*Collection, error)
	List(ctx context.Context, filter CollectionFilter) ([]Collection, int, error)
	Update(ctx context.Context, id, name, description string) error
	UpdateConfig(ctx context.Context, id string, config CollectionConfig) error
	SoftDelete(ctx context.Context, id string) error
	SetSections(ctx context.Context, collectionID string, sections []CollectionSection) error
}

// CollectionEdit is one save of a collection's page (#3552). A nil Config or
// nil Sections keeps what is stored; empty Sections removes every section.
type CollectionEdit struct {
	Name        string
	Description string
	Config      *CollectionConfig
	Sections    []CollectionSection
}

// CollectionSaver writes every part of an edit, or none of it.
type CollectionSaver interface {
	Save(ctx context.Context, id string, edit CollectionEdit) error
}

// VersionReader reads one recorded version of an asset.
type VersionReader interface {
	GetByVersion(ctx context.Context, assetID string, version int) (*AssetVersion, error)
}

// ServedVersion is the version the asset's content routes serve a reader:
// the version its application's current release pins (#2411), else the
// version its owner or an editor published (#2510), else the newest.
func (a *Asset) ServedVersion() int {
	return a.VersionFor(false)
}

// VersionFor is the version served to a caller who edits the asset (the
// owner, an administrator, an editor) or to a reader. A release's pin is
// served to everyone; a published version only to readers, so the people
// editing the asset keep seeing the newest.
func (a *Asset) VersionFor(editor bool) int {
	switch {
	case a.ReleasedVersion > 0:
		return a.ReleasedVersion
	case !editor && a.PublishedVersion > 0 && a.PublishedVersion < a.CurrentVersion:
		return a.PublishedVersion
	default:
		return a.CurrentVersion
	}
}

// NewerThanPublished reports an asset with a published version and a newer
// version saved since (#2510).
func (a *Asset) NewerThanPublished() bool {
	return a.PublishedVersion > 0 && a.PublishedVersion < a.CurrentVersion
}

// ShowVersion makes the record describe v, the version a reader is served
// (#2510): its number, content type, size, object and when it was written,
// and only the provenance captures up to it. A reader of a published version
// learns nothing of the versions saved after it from the record. Called on
// the whole provenance, before BoundedProvenance counts it. A reader shown the
// published version is not told it is pinned either: published_version is
// for the people who publish.
func (a *Asset) ShowVersion(v *AssetVersion) {
	if a.PublishedVersion == v.Version {
		a.PublishedVersion = 0
	}
	a.CurrentVersion, a.SizeBytes, a.S3Key = v.Version, v.SizeBytes, v.S3Key
	a.ContentType, a.S3Bucket = cmp.Or(v.ContentType, a.ContentType), cmp.Or(v.S3Bucket, a.S3Bucket)
	if !v.CreatedAt.IsZero() {
		a.UpdatedAt = v.CreatedAt
	}
	a.Provenance.Captures = CapturesUpTo(a.Provenance.Captures, v.Version)
}

// ShowPublished shows each listed row whose published version is older than
// its newest at that version, for a caller who reads but does not edit it
// (#2510): a listing tells a reader no more about later versions than a get
// does. edits reports a row the caller edits; it is asked only of rows with a
// newer version than the published one. A row whose version cannot be read
// keeps its record: a listing row carries metadata, never content.
func ShowPublished(ctx context.Context, versions VersionReader, assets []Asset, edits func(*Asset) bool) {
	if versions == nil {
		return
	}
	for i := range assets {
		if a := &assets[i]; a.NewerThanPublished() && !edits(a) {
			_ = ShowAt(ctx, versions, a, a.PublishedVersion)
		}
	}
}

// CapturesUpTo is the captures produced at or before version, and those
// whose version is not known.
func CapturesUpTo(captures []ProvenanceCapture, version int) []ProvenanceCapture {
	kept := make([]ProvenanceCapture, 0, len(captures))
	for _, c := range captures {
		if c.Version <= version {
			kept = append(kept, c)
		}
	}
	return kept
}

// VersionLister lists an asset's recorded versions, newest first.
type VersionLister interface {
	ListByAsset(ctx context.Context, assetID string, limit, offset int) ([]AssetVersion, int, error)
}

// VersionPage is one page of a version list: how many and from where.
type VersionPage struct{ Limit, Offset int }

// ListUpTo is one page of an asset's versions, newest first, leaving out every
// version after newest (#2510): a reader is never shown a version saved after
// the one they are served. The versions left out are counted from the first
// MaxLimit rows, which is every version a deployment's retention keeps above a
// published version in practice; the total reports the rest.
func ListUpTo(ctx context.Context, store VersionLister, a *Asset, newest int, page VersionPage) ([]AssetVersion, int, error) {
	assetID, limit, offset := a.ID, page.Limit, page.Offset
	if newest >= a.CurrentVersion {
		return store.ListByAsset(ctx, assetID, limit, offset)
	}
	head, total, err := store.ListByAsset(ctx, assetID, MaxLimit, 0)
	if err != nil {
		return nil, 0, err
	}
	hidden := 0
	for _, v := range head {
		if v.Version > newest {
			hidden++
		}
	}
	if hidden == 0 {
		return store.ListByAsset(ctx, assetID, limit, offset)
	}
	rows, _, err := store.ListByAsset(ctx, assetID, limit, offset+hidden)
	if err != nil {
		return nil, 0, err
	}
	kept := rows[:0]
	for _, v := range rows {
		if v.Version <= newest {
			kept = append(kept, v)
		}
	}
	return kept, total - hidden, nil
}

// Served is the asset as its content routes serve a reader: an asset an
// application's release holds, or whose published version is earlier than
// its newest, is answered with that version's content, type and size, and with
// CurrentVersion reading the version served; any other asset is returned as it
// is. A pinned version that cannot be read is an error rather than the newest
// content: what a pin holds back is never served in its place.
func Served(ctx context.Context, versions VersionReader, a *Asset) (*Asset, error) {
	return ServedFor(ctx, versions, a, false)
}

// ServedFor is Served for a caller who edits the asset or a reader: an editor
// is served the newest unless a release pins the asset.
func ServedFor(ctx context.Context, versions VersionReader, a *Asset, editor bool) (*Asset, error) {
	if a == nil {
		return a, nil
	}
	want := a.VersionFor(editor)
	if want <= 0 || want == a.CurrentVersion {
		return a, nil
	}
	out := *a
	if err := ShowAt(ctx, versions, &out, want); err != nil {
		return nil, err
	}
	return &out, nil
}

// ShowAt makes a the record of version, the newest a caller may read (#2510):
// a reader of a published version is shown that version's record wherever the
// asset itself is read (its get, its provenance). The newest version changes
// nothing. A version that cannot be read is an error rather than the newest
// record.
func ShowAt(ctx context.Context, versions VersionReader, a *Asset, version int) error {
	if version <= 0 || version == a.CurrentVersion {
		return nil
	}
	if versions == nil {
		return fmt.Errorf("asset %s is pinned at version %d and no version store can read it", a.ID, version)
	}
	v, err := versions.GetByVersion(ctx, a.ID, version)
	if err != nil {
		return fmt.Errorf("reading the pinned version of asset %s: %w", a.ID, err)
	}
	if v == nil {
		return fmt.Errorf("asset %s: pinned version %d is missing", a.ID, version)
	}
	a.ShowVersion(v)
	return nil
}
