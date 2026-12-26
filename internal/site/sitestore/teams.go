package sitestore

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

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
	return heldLevel(level, email, projects, standings(ctx, email, "")), nil
}

// heldLevel is HeldLevel from what was read: the person's own level, the
// projects whose teams manage the site, and how the person stands on each.
func heldLevel(level, email string, managing []string, on func(projectID string) teamgrant.Standing) string {
	if level == site.LevelManage || email == "" {
		return level
	}
	for _, p := range managing {
		if on(p).Manages {
			return site.LevelManage
		}
	}
	return level
}

// standings is how one person stands on the projects asked about, each read
// once.
func standings(ctx context.Context, email, persona string) func(projectID string) teamgrant.Standing {
	known := map[string]teamgrant.Standing{}
	return func(p string) teamgrant.Standing {
		st, ok := known[p]
		if !ok {
			st = teamgrant.StandingOf(ctx, p, email, persona)
			known[p] = st
		}
		return st
	}
}

// teamsOpen marks access granted through the team grants that open the
// environment: by address when a team names the person, else by persona.
func teamsOpen(a *site.Access, projects []string, on func(projectID string) teamgrant.Standing) {
	for _, p := range projects {
		if a.ByEmail && a.ByPersona {
			return
		}
		st := on(p)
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
