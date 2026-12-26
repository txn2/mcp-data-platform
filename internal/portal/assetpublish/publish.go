// Package assetpublish is an asset's published version (#2510): the version
// readers are served while the owner and editors keep saving newer ones.
// Readers (viewer shares, persona shares, a collection's shares, share links)
// are served the published version from every content route; the owner and
// editors see the newest. Publishing the latest makes the newest version the
// published one, and stopping the pin serves the newest to everyone again.
//
// Which version a route serves is decided in one place,
// portaldomain.Asset.ServedVersion: an application release's pin (#2411)
// first, then the published version, then the newest. An asset in a released
// application is served its release's version, so it cannot be published
// here.
//
// The store writes portal_assets.published_version and records each change in
// the asset's mark history (portal_asset_mark_events, kind "published"). The
// routes are mounted by pkg/portal through its Mounts hook, and manage_asset
// publishes through the same Service.
package assetpublish

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// KindPublished is the mark-history kind a change of the published version is
// recorded under.
const KindPublished = "published"

// ErrInvalid is returned for a version that cannot be published: below 1,
// after the newest, or no longer stored.
var ErrInvalid = errors.New("invalid published version")

// ErrReleased is returned for an asset an application's release pins: the
// release decides which version it serves.
var ErrReleased = errors.New("asset is served at its application's release version")

// ErrNotFound is returned for an asset that does not exist or was deleted.
var ErrNotFound = errors.New("asset not found")

// Store writes an asset's published version.
type Store interface {
	// Publish sets the published version, 0 meaning the newest, and returns
	// the version published.
	Publish(ctx context.Context, assetID string, version int, actor string) (int, error)
	// PublishLatest publishes the newest version. looked is the version the
	// actor looked at: another newest one is a basedon.NewerError, and 0 does
	// not say.
	PublishLatest(ctx context.Context, assetID string, looked int, actor string) (int, error)
	// Unpublish clears the published version, reporting whether one was set.
	Unpublish(ctx context.Context, assetID, actor string) (bool, error)
}

// StatusSetter sets an asset's informational status (assetstatus.Store).
type StatusSetter interface {
	Set(ctx context.Context, assetID string, c assetstatus.Change) error
}

// Service publishes and unpublishes an asset's versions for the portal routes
// and manage_asset. Who may do so is decided by the caller: the owner, an
// administrator, or an editor.
type Service struct {
	Store Store
	// Status and SetsStatus decide whether publishing also marks the asset
	// Published when it has no status or is a Draft (#2502). A Deprecated
	// asset keeps its status: publishing a version never hides a warning.
	Status     StatusSetter
	SetsStatus bool
}

// Publish publishes one version of the asset, 0 meaning the newest.
func (s *Service) Publish(ctx context.Context, asset *portaldomain.Asset, version int, actor string) (int, error) {
	return s.publishWith(ctx, asset, version, actor, s.Store.Publish)
}

// PublishLatest publishes the asset's newest version, which must be looked
// unless that is 0.
func (s *Service) PublishLatest(ctx context.Context, asset *portaldomain.Asset, looked int, actor string) (int, error) {
	return s.publishWith(ctx, asset, looked, actor, s.Store.PublishLatest)
}

func (s *Service) publishWith(ctx context.Context, asset *portaldomain.Asset, version int, actor string,
	write func(ctx context.Context, assetID string, version int, actor string) (int, error),
) (int, error) {
	if asset.ReleasedVersion > 0 {
		return 0, ErrReleased
	}
	published, err := write(ctx, asset.ID, version, actor)
	if err != nil {
		return 0, err
	}
	if s.SetsStatus && s.Status != nil && marksPublished(asset.Status) {
		if err := s.Status.Set(ctx, asset.ID, assetstatus.Change{Status: portaldomain.StatusPublished, Actor: actor}); err != nil {
			return published, fmt.Errorf("marking the asset published: %w", err)
		}
	}
	return published, nil
}

// Unpublish stops pinning the asset: readers are served the newest again.
func (s *Service) Unpublish(ctx context.Context, asset *portaldomain.Asset, actor string) (bool, error) {
	return s.Store.Unpublish(ctx, asset.ID, actor)
}

// marksPublished reports a status publishing may replace: none, or Draft.
func marksPublished(st *portaldomain.AssetStatus) bool {
	return st == nil || st.Value == "" || st.Value == portaldomain.StatusDraft
}

// Postgres is the PostgreSQL Store.
type Postgres struct{ db *sql.DB }

// New returns the PostgreSQL store over db.
func New(db *sql.DB) *Postgres { return &Postgres{db: db} }

const (
	lockAssetSQL = `SELECT current_version, COALESCE(published_version, 0) FROM portal_assets
	WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`
	newestSQL = `SELECT a.name, COALESCE(v.created_by, ''), v.created_at FROM portal_assets a
	LEFT JOIN portal_asset_versions v ON v.asset_id = a.id AND v.version = a.current_version WHERE a.id = $1`
	versionStoredSQL  = `SELECT EXISTS (SELECT 1 FROM portal_asset_versions WHERE asset_id = $1 AND version = $2)`
	setPublishedSQL   = `UPDATE portal_assets SET published_version = $2 WHERE id = $1`
	clearPublishedSQL = `UPDATE portal_assets SET published_version = NULL WHERE id = $1`
)

// Publish implements Store. Publishing the version already published writes
// nothing.
func (p *Postgres) Publish(ctx context.Context, assetID string, version int, actor string) (int, error) {
	return p.publishChosen(ctx, assetID, actor, func(tx *sql.Tx, current int) (int, error) {
		return storedVersion(ctx, tx, assetID, version, current)
	})
}

// PublishLatest implements Store.
func (p *Postgres) PublishLatest(ctx context.Context, assetID string, looked int, actor string) (int, error) {
	return p.publishChosen(ctx, assetID, actor, func(tx *sql.Tx, current int) (int, error) {
		if looked == 0 || looked == current {
			return current, nil
		}
		now := basedon.NewerError{Current: current}
		var at sql.NullTime
		if err := tx.QueryRowContext(ctx, newestSQL, assetID).Scan(&now.Of, &now.By, &at); err != nil {
			return 0, fmt.Errorf("reading who saved the newest version: %w", err)
		}
		now.At = at.Time
		return 0, basedon.Current(looked, now)
	})
}

// publishChosen publishes the version choose names, holding the asset, so that no
// version is saved between the choice and the write.
func (p *Postgres) publishChosen(ctx context.Context, assetID, actor string, choose func(tx *sql.Tx, current int) (int, error)) (int, error) {
	var published int
	err := p.inTx(ctx, func(tx *sql.Tx) error {
		current, prev, err := lockAsset(ctx, tx, assetID)
		if err != nil {
			return err
		}
		version, err := choose(tx, current)
		if err != nil {
			return err
		}
		published = version
		if version == prev {
			return nil
		}
		if _, err := tx.ExecContext(ctx, setPublishedSQL, assetID, version); err != nil {
			return fmt.Errorf("publishing version %d: %w", version, err)
		}
		return assetstatus.RecordEvent(ctx, tx, assetID, assetstatus.Event{
			Kind: KindPublished, From: versionText(prev), To: strconv.Itoa(version), Actor: actor,
		})
	})
	return published, err
}

// storedVersion is the version a publish names, the newest for 0, refused
// unless it is between 1 and the newest and still stored.
func storedVersion(ctx context.Context, tx *sql.Tx, assetID string, version, current int) (int, error) {
	if version == 0 {
		return current, nil
	}
	if version < 1 || version > current {
		return 0, fmt.Errorf("version %d is not between 1 and the newest, %d: %w", version, current, ErrInvalid)
	}
	if version == current {
		return version, nil
	}
	var stored bool
	if err := tx.QueryRowContext(ctx, versionStoredSQL, assetID, version).Scan(&stored); err != nil {
		return 0, fmt.Errorf("reading version %d: %w", version, err)
	}
	if !stored {
		return 0, fmt.Errorf("version %d is no longer stored: %w", version, ErrInvalid)
	}
	return version, nil
}

// Unpublish implements Store.
func (p *Postgres) Unpublish(ctx context.Context, assetID, actor string) (bool, error) {
	var had bool
	err := p.inTx(ctx, func(tx *sql.Tx) error {
		_, prev, err := lockAsset(ctx, tx, assetID)
		if err != nil || prev == 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, clearPublishedSQL, assetID); err != nil {
			return fmt.Errorf("stopping the published version: %w", err)
		}
		had = true
		return assetstatus.RecordEvent(ctx, tx, assetID, assetstatus.Event{Kind: KindPublished, From: strconv.Itoa(prev), Actor: actor})
	})
	return had, err
}

// lockAsset reads and locks the asset's newest and published versions.
func lockAsset(ctx context.Context, tx *sql.Tx, assetID string) (current, published int, err error) {
	err = tx.QueryRowContext(ctx, lockAssetSQL, assetID).Scan(&current, &published)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrNotFound
	}
	if err != nil {
		return 0, 0, fmt.Errorf("reading the asset: %w", err)
	}
	return current, published, nil
}

// versionText is a version as the history records it, "" for none.
func versionText(v int) string {
	if v <= 0 {
		return ""
	}
	return strconv.Itoa(v)
}

// inTx runs fn in a transaction, committing when it returns nil.
func (p *Postgres) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}
