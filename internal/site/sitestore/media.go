package sitestore

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Media is the resource folders a site serves at URL prefixes (#2591), by
// prefix.
func (s *Store) Media(ctx context.Context, siteID string) ([]site.Mount, error) {
	return mountsOn(ctx, s.db, siteMounts, siteID)
}

const siteMounts = `SELECT prefix, scope, scope_id, folder, content, created_by, created_at FROM site_media WHERE site_id = $1 ORDER BY prefix`

// mountsOn reads mounts from the database, or on a transaction of it.
func mountsOn(ctx context.Context, on interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, query string, args ...any,
) ([]site.Mount, error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list media: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Mount{}
	for rows.Next() {
		var m site.Mount
		if err := rows.Scan(&m.Prefix, &m.Scope, &m.ScopeID, &m.Folder, &m.Content, &m.CreatedBy, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("read media: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list media: %w", err)
	}
	return out, nil
}

// ServedMedia is the folders an environment serves, by prefix: its own where it
// has one, the site's otherwise (#2956).
func (s *Store) ServedMedia(ctx context.Context, siteID, env string) ([]site.Mount, error) {
	return mountsOn(ctx, s.db, `
		SELECT m.prefix, COALESCE(o.scope, m.scope), COALESCE(o.scope_id, m.scope_id), COALESCE(o.folder, m.folder), COALESCE(o.content, m.content),
		       COALESCE(o.created_by, m.created_by), COALESCE(o.created_at, m.created_at)
		  FROM site_media m
		  LEFT JOIN site_environment_media o ON o.site_id = m.site_id AND o.prefix = m.prefix AND o.environment = $2
		 WHERE m.site_id = $1 ORDER BY m.prefix`, siteID, env)
}

// ContentSites is the ids of the sites that make pages from the folders in a
// folder of a library (#3253), whichever of their environments do.
func (s *Store) ContentSites(ctx context.Context, m site.Mount) ([]string, error) {
	out, err := s.queryStrings(ctx, `
		SELECT site_id FROM site_media WHERE content AND scope = $1 AND scope_id = $2 AND folder = $3
		UNION
		SELECT o.site_id FROM site_environment_media o JOIN site_media m ON m.site_id = o.site_id AND m.prefix = o.prefix
		 WHERE COALESCE(o.content, m.content) AND o.scope = $1 AND o.scope_id = $2 AND o.folder = $3
		ORDER BY site_id`, m.Scope, m.ScopeID, m.Folder)
	if err != nil {
		return nil, fmt.Errorf("list sites with content: %w", err)
	}
	return out, nil
}

// SetEnvironmentMedia makes an environment's own folders exactly these. It
// refuses with ErrFoldersMoved when they changed after since.
func (s *Store) SetEnvironmentMedia(ctx context.Context, ref site.EnvironmentRef, mounts []site.Mount, since *time.Time, actor string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := s.unchanged(ctx, tx, ref.SiteID, ref.Name); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE site_environments SET folders_changed_at = NOW(), updated_by = $3, updated_at = NOW()
			 WHERE site_id = $1 AND name = $2 AND folders_changed_at IS NOT DISTINCT FROM $4::timestamptz`, ref.SiteID, ref.Name, actor, since)
		if err != nil {
			return fmt.Errorf("set folders: %w", err)
		}
		if err := oneRow(res, site.ErrFoldersMoved); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM site_environment_media WHERE site_id = $1 AND environment = $2`, ref.SiteID, ref.Name); err != nil {
			return fmt.Errorf("clear folders: %w", err)
		}
		for _, m := range mounts {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO site_environment_media (site_id, environment, prefix, scope, scope_id, folder, content, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, ref.SiteID, ref.Name, m.Prefix, m.Scope, m.ScopeID, m.Folder, m.Content, actor); err != nil {
				return fmt.Errorf("set folder %s: %w", m.Prefix, err)
			}
		}
		return nil
	})
}

// SetMedia makes a site's mounts exactly these, in one transaction: a mount
// kept at its prefix keeps who added it and when. It refuses with
// ErrFoldersMoved when they are no longer had.
func (s *Store) SetMedia(ctx context.Context, siteID string, had, mounts []site.Mount, actor string) error {
	prefixes := make([]string, 0, len(mounts))
	for _, m := range mounts {
		prefixes = append(prefixes, m.Prefix)
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := lockSite(ctx, tx, siteID); err != nil {
			return err
		}
		if now, err := mountsOn(ctx, tx, siteMounts, siteID); err != nil {
			return err
		} else if !slices.EqualFunc(now, had, site.Mount.Same) {
			return site.ErrFoldersMoved
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM site_media WHERE site_id = $1 AND NOT (prefix = ANY($2))`, siteID, pq.Array(prefixes)); err != nil {
			return fmt.Errorf("remove media: %w", err)
		}
		for _, m := range mounts {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO site_media (site_id, prefix, scope, scope_id, folder, created_by, content) VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (site_id, prefix) DO UPDATE SET scope = EXCLUDED.scope, scope_id = EXCLUDED.scope_id, folder = EXCLUDED.folder, content = EXCLUDED.content,
				    created_by = CASE WHEN (site_media.scope, site_media.scope_id, site_media.folder) = (EXCLUDED.scope, EXCLUDED.scope_id, EXCLUDED.folder)
				                      THEN site_media.created_by ELSE EXCLUDED.created_by END`,
				siteID, m.Prefix, m.Scope, m.ScopeID, m.Folder, actor, m.Content); err != nil {
				return fmt.Errorf("mount %s: %w", m.Prefix, err)
			}
		}
		return nil
	})
}
