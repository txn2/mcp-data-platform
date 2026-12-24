package resource

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/grantsource"
)

// A site serves a managed-resource folder as its media (#2591): a file in a
// mounted folder is refused deletion unless forced, the way a referenced file
// is. The PostgreSQL store answers how many sites serve a file, once, for
// both the REST delete here and the manage_resource delete guard
// (internal/platform/resourceholds, through the store).

// CountMounting counts, up to limit, the sites whose mounted folder holds a
// file: the folder is the file's own or one of its ancestors, in the same
// library (site_mounted_folders).
func (s *postgresStore) CountMounting(ctx context.Context, resourceID string, limit int) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, countMountingQuery(), resourceID, limit).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("counting the sites serving a file: %w", err)
	}
	return n, nil
}

// countMountingQuery counts the sites whose mounted folder holds file $1.
func countMountingQuery() string {
	// #nosec G202 -- the predicate is the fixed segment rule; values are bound.
	return `SELECT COUNT(*) FROM (
		SELECT DISTINCT sm.site_id FROM resources r
		JOIN site_mounted_folders sm ON sm.scope = r.scope AND sm.scope_id = COALESCE(r.scope_id, '')
		 AND ` + grantsource.UnderSQL("r.path", "sm.folder") + `
		WHERE r.id = $1 LIMIT $2) mounting`
}

// SitesMounting is the ids of the sites that mount a folder of a library, a
// folder in it or one holding it (#3570): each serves files of it now.
func (s *postgresStore) SitesMounting(ctx context.Context, lib ScopeFilter, path string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, sitesMountingQuery(), string(lib.Scope), lib.ScopeID, path)
	if err != nil {
		return nil, fmt.Errorf("reading the sites serving a folder: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading the sites serving a folder: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the sites serving a folder: %w", err)
	}
	return ids, nil
}

// sitesMountingQuery reads the sites serving any of folder $3 of library $1, $2.
func sitesMountingQuery() string {
	// #nosec G202 -- the predicate is the fixed segment rule; values are bound.
	return `SELECT DISTINCT site_id FROM site_mounted_folders WHERE scope = $1 AND scope_id = $2
		AND (` + grantsource.UnderSQL("folder", "$3::text") + ` OR ` + grantsource.UnderSQL("$3::text", "folder") + `) ORDER BY site_id`
}
