package sitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Grants lists who has been given access to a site.
func (s *Store) Grants(ctx context.Context, siteID string) ([]site.Grant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT email, persona, level, environments, granted_by, created_at
		  FROM site_grants WHERE site_id = $1 ORDER BY level, persona, email`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Grant{}
	for rows.Next() {
		var g site.Grant
		var envs pq.StringArray
		if err := rows.Scan(&g.Email, &g.Persona, &g.Level, &envs, &g.GrantedBy, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("read grant: %w", err)
		}
		g.Environments = append([]string{}, envs...)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list grants: %w", err)
	}
	return out, nil
}

// GrantLevel is the level of the grant to a person's email, "" for none.
func (s *Store) GrantLevel(ctx context.Context, siteID, email string) (string, error) {
	var level string
	err := s.db.QueryRowContext(ctx, `SELECT level FROM site_grants WHERE site_id = $1 AND email = $2 AND email <> ''`, siteID, email).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read grant: %w", err)
	}
	return level, nil
}

// SetGrant adds a person or persona or changes their grant, and fills in
// g.CreatedAt from the row it wrote.
func (s *Store) SetGrant(ctx context.Context, siteID string, g *site.Grant) error {
	envs := g.Environments
	if envs == nil {
		envs = []string{}
	}
	if err := s.db.QueryRowContext(ctx, `
		INSERT INTO site_grants (site_id, email, persona, level, environments, granted_by) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (site_id, email, persona) DO UPDATE
		   SET level = EXCLUDED.level, environments = EXCLUDED.environments, granted_by = EXCLUDED.granted_by, created_at = NOW()
		RETURNING created_at`,
		siteID, g.Email, g.Persona, g.Level, pq.StringArray(envs), g.GrantedBy).Scan(&g.CreatedAt); err != nil {
		return fmt.Errorf("set grant: %w", err)
	}
	return nil
}

// RemoveGrant takes access away from an email, or from a persona with email
// "".
func (s *Store) RemoveGrant(ctx context.Context, siteID, email, persona string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM site_grants WHERE site_id = $1 AND email = $2 AND persona = $3`, siteID, email, persona)
	if err != nil {
		return fmt.Errorf("remove grant: %w", err)
	}
	return oneRow(res, site.ErrNoGrant)
}

// GrantedSiteIDs is the sites with a grant to the email or the persona, the
// candidates for the environments shared with a person (#2718); which of a
// site's environments a grant opens is SiteAccess's to say.
func (s *Store) GrantedSiteIDs(ctx context.Context, email, persona string) ([]string, error) {
	out, err := s.queryStrings(ctx, `
		SELECT DISTINCT site_id FROM site_grants
		 WHERE (email = $1 AND $1 <> '') OR (persona = ANY(string_to_array($2, '+')) AND $2 <> '')
		 ORDER BY site_id`, site.NormalizeEmail(email), persona)
	if err != nil {
		return nil, fmt.Errorf("list granted sites: %w", err)
	}
	return out, nil
}

// accessOf reads what decides whether the email $3 or the persona $4 may open
// the environment env of a site.
func accessOf(env string) string {
	return `
		SELECT s.owner_email, COALESCE(e.internal_view, FALSE),
		       EXISTS (SELECT 1 FROM site_grants g
		                WHERE g.site_id = s.id AND g.email = $3 AND $3 <> ''
		                  AND (g.level = 'manage' OR cardinality(g.environments) = 0 OR ` + env + ` = ANY(g.environments))),
		       EXISTS (SELECT 1 FROM site_grants g
		                WHERE g.site_id = s.id AND g.persona = ANY(string_to_array($4, '+')) AND $4 <> ''
		                  AND (cardinality(g.environments) = 0 OR ` + env + ` = ANY(g.environments))),
		       ARRAY(SELECT t.project_id FROM site_project_grants t
		              WHERE t.site_id = s.id AND (t.level = 'manage' OR cardinality(t.environments) = 0 OR ` + env + ` = ANY(t.environments))
		              ORDER BY t.project_id)`
}

// SiteAccess reads, in one statement, what decides whether a person may open
// one environment of a site: the owner, the environment's own internal view,
// and whether a grant to their email or to their persona, or to the team of
// a project they are on, opens it. It is read
// on every request and held nowhere, so removing a person, or a change to a
// persona, takes effect on their next request on every replica.
func (s *Store) SiteAccess(ctx context.Context, siteID, env, email, persona string) (*site.Access, error) {
	a := &site.Access{}
	var teams pq.StringArray
	err := s.db.QueryRowContext(ctx, accessOf("$2")+`
		  FROM sites s
		  LEFT JOIN site_environments e ON e.site_id = s.id AND e.name = $2
		 WHERE s.id = $1`, siteID, env, site.NormalizeEmail(email), persona).Scan(&a.OwnerEmail, &a.InternalView, &a.ByEmail, &a.ByPersona, &teams)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf(errReadAccess, err)
	}
	// A team grant opening the environment (#2910) is read against the
	// team as it stands now.
	teamsOpen(a, teams, standings(ctx, email, persona))
	return a, nil
}

// Reaches reads what decides what one person may do on every site and open of
// it, by the site's id, each project's team asked about once.
func (s *Store) Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error) {
	email = site.NormalizeEmail(email)
	rows, err := s.db.QueryContext(ctx, accessOf("e.name")+`, s.id, s.name, e.name,
		       COALESCE((SELECT level FROM site_grants g WHERE g.site_id = s.id AND g.email = $3 AND $3 <> ''), ''),
		       ARRAY(SELECT t.project_id FROM site_project_grants t WHERE t.site_id = s.id AND t.level = 'manage' ORDER BY t.project_id)
		  FROM sites s
		  JOIN site_environments e ON e.site_id = s.id
		 WHERE s.id <> $1 AND e.name <> $2`, "", "", email, persona)
	if err != nil {
		return nil, fmt.Errorf(errReadAccess, err)
	}
	defer func() { _ = rows.Close() }()
	type row struct {
		site.Access
		id, name, env, level string
		teams, managing      pq.StringArray
	}
	var read []*row
	for rows.Next() {
		r := &row{}
		if err := rows.Scan(&r.OwnerEmail, &r.InternalView, &r.ByEmail, &r.ByPersona, &r.teams, &r.id, &r.name, &r.env, &r.level, &r.managing); err != nil {
			return nil, fmt.Errorf(errReadAccess, err)
		}
		read = append(read, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf(errReadAccess, err)
	}
	// Asking about a team takes a connection of its own, so the rows are
	// closed first.
	stands := standings(ctx, email, persona)
	out := map[string]*site.Reach{}
	for _, r := range read {
		teamsOpen(&r.Access, r.teams, stands)
		if out[r.id] == nil {
			out[r.id] = &site.Reach{Name: r.name, OwnerEmail: r.OwnerEmail, Level: heldLevel(r.level, email, r.managing, stands), Access: map[string]*site.Access{}}
		}
		out[r.id].Access[r.env] = &r.Access
	}
	return out, nil
}
