// Package grantstore keeps the grants to project teams on sites (#2910).
package grantstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// Teams reads and changes the grants in db.
type Teams struct{ db *sql.DB }

// New is the grants in db.
func New(db *sql.DB) *Teams { return &Teams{db: db} }

// TeamGrants lists the grants to project teams on a site (#2910).
func (s *Teams) TeamGrants(ctx context.Context, siteID string) ([]teamgrant.Grant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, level, environments, granted_by, created_at
		  FROM site_project_grants WHERE site_id = $1 ORDER BY created_at, project_id`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list team grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []teamgrant.Grant{}
	for rows.Next() {
		var g teamgrant.Grant
		var envs pq.StringArray
		if err := rows.Scan(&g.ProjectID, &g.Level, &envs, &g.GrantedBy, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("read team grant: %w", err)
		}
		g.Environments = append([]string{}, envs...)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list team grants: %w", err)
	}
	return out, nil
}

// SetTeamGrant adds a project team's grant or changes it, and fills in
// g.CreatedAt from the row it wrote.
func (s *Teams) SetTeamGrant(ctx context.Context, siteID string, g *teamgrant.Grant) error {
	envs := g.Environments
	if envs == nil {
		envs = []string{}
	}
	if err := s.db.QueryRowContext(ctx, `
		INSERT INTO site_project_grants (site_id, project_id, level, environments, granted_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (site_id, project_id) DO UPDATE
		   SET level = EXCLUDED.level, environments = EXCLUDED.environments, granted_by = EXCLUDED.granted_by, created_at = NOW()
		RETURNING created_at`,
		siteID, g.ProjectID, g.Level, pq.StringArray(envs), g.GrantedBy).Scan(&g.CreatedAt); err != nil {
		return fmt.Errorf("set team grant: %w", err)
	}
	return nil
}

// RemoveTeamGrant removes a project team's grant on a site.
func (s *Teams) RemoveTeamGrant(ctx context.Context, siteID, projectID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM site_project_grants WHERE site_id = $1 AND project_id = $2`, siteID, projectID)
	if err != nil {
		return fmt.Errorf("remove team grant: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("remove team grant: %w", err)
	}
	if n == 0 {
		return site.ErrNoGrant
	}
	return nil
}
