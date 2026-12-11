package sitestore

import (
	"context"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// TeamGrants lists the grants to project teams on a site (#2910).
func (s *Store) TeamGrants(ctx context.Context, siteID string) ([]teamgrant.Grant, error) {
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
func (s *Store) SetTeamGrant(ctx context.Context, siteID string, g *teamgrant.Grant) error {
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
func (s *Store) RemoveTeamGrant(ctx context.Context, siteID, projectID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM site_project_grants WHERE site_id = $1 AND project_id = $2`, siteID, projectID)
	if err != nil {
		return fmt.Errorf("remove team grant: %w", err)
	}
	return oneRow(res, site.ErrNoGrant)
}

// HeldLevel is the level a person holds on a site: manage through their own
// grant or through a manage team grant whose team names them as a Lead or
// Member by address, else their own grant's level.
func (s *Store) HeldLevel(ctx context.Context, siteID, email string) (string, error) {
	level, err := s.GrantLevel(ctx, siteID, email)
	if err != nil || level == site.LevelManage || email == "" {
		return level, err
	}
	projects, err := s.queryStrings(ctx,
		`SELECT project_id FROM site_project_grants WHERE site_id = $1 AND level = 'manage' ORDER BY project_id`, siteID)
	if err != nil {
		return "", fmt.Errorf("read team grants: %w", err)
	}
	for _, p := range projects {
		if teamgrant.StandingOf(ctx, p, email, "").Manages {
			return site.LevelManage, nil
		}
	}
	return level, nil
}

// teamsOpen marks access granted through the team grants that open the
// environment: by address when a team names the person, else by persona.
func teamsOpen(ctx context.Context, a *site.Access, projects []string, email, persona string) {
	for _, p := range projects {
		if a.ByEmail && a.ByPersona {
			return
		}
		st := teamgrant.StandingOf(ctx, p, email, persona)
		a.ByEmail = a.ByEmail || st.ByEmail
		a.ByPersona = a.ByPersona || st.ByPersona
	}
}

// queryStrings runs a query of one text column and reads every row.
func (s *Store) queryStrings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what it read
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err //nolint:wrapcheck // the caller says what it read
		}
		out = append(out, v)
	}
	return out, rows.Err() //nolint:wrapcheck // the caller says what it read
}
