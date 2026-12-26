// Package domainset changes the domains of a site all together.
package domainset

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Set changes the domains in db.
type Set struct{ db *sql.DB }

// New changes the domains of db.
func New(db *sql.DB) *Set { return &Set{db: db} }

// SwapDomains puts a site's domains from had to want in one transaction
// (#3397): a move, or a change taken back. It answers site.ErrDomainsChanged
// and changes nothing when they are not as had says any more, and
// site.ErrDomainTaken when a domain of want has another use by now.
func (s *Set) SwapDomains(ctx context.Context, siteID string, had, want []site.Domain) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := swap(ctx, tx, siteID, had, want); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func swap(ctx context.Context, tx *sql.Tx, siteID string, had, want []site.Domain) error {
	if err := tx.QueryRowContext(ctx, `SELECT id FROM sites WHERE id = $1 FOR UPDATE`, siteID).Scan(new(string)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return site.ErrNotFound
		}
		return fmt.Errorf("lock site: %w", err)
	}
	now, err := domainsForUpdate(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if !site.SameDomains(now, had) {
		return site.ErrDomainsChanged
	}
	return putDomains(ctx, tx, siteID, want)
}

func domainsForUpdate(ctx context.Context, tx *sql.Tx, siteID string) ([]site.Domain, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT hostname, environment, public, is_primary, mode FROM site_domains WHERE site_id = $1 ORDER BY hostname FOR UPDATE`, siteID)
	if err != nil {
		return nil, fmt.Errorf("lock domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Domain{}
	for rows.Next() {
		var d site.Domain
		if err := rows.Scan(&d.Hostname, &d.Environment, &d.Public, &d.Primary, &d.Mode); err != nil {
			return nil, fmt.Errorf("read domain: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lock domains: %w", err)
	}
	return out, nil
}

// putDomains makes want the site's domains. The primary marks are taken off
// first, so no environment has two on the way.
func putDomains(ctx context.Context, tx *sql.Tx, siteID string, want []site.Domain) error {
	hosts := make([]string, 0, len(want))
	for i := range want {
		hosts = append(hosts, want[i].Hostname)
	}
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM site_domains WHERE site_id = $1 AND hostname <> ALL($2)`, []any{siteID, pq.Array(hosts)}},
		{`UPDATE site_domains SET is_primary = FALSE WHERE site_id = $1 AND is_primary`, []any{siteID}},
	} {
		if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
			return fmt.Errorf("change domains: %w", err)
		}
	}
	for i := range want {
		if err := putDomain(ctx, tx, siteID, &want[i]); err != nil {
			return err
		}
	}
	return nil
}

func putDomain(ctx context.Context, tx *sql.Tx, siteID string, d *site.Domain) error {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO site_domains (hostname, site_id, environment, created_by, created_at, public, is_primary, mode)
		SELECT $1, $2, e.name, $4, $5, $6, $7, $8 FROM site_environments e WHERE e.site_id = $2 AND e.name = $3
		ON CONFLICT (hostname) DO UPDATE
		   SET environment = EXCLUDED.environment, is_primary = EXCLUDED.is_primary, mode = EXCLUDED.mode, public = EXCLUDED.public,
		       access_changed_at = CASE WHEN site_domains.public <> EXCLUDED.public OR site_domains.environment <> EXCLUDED.environment THEN NOW() ELSE site_domains.access_changed_at END
		 WHERE site_domains.site_id = $2`,
		d.Hostname, siteID, d.Environment, d.CreatedBy, d.CreatedAt, d.Public, d.Primary, d.Mode)
	if err != nil {
		return fmt.Errorf("change domain: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("change domain: %w", err)
	}
	if n > 0 {
		return nil
	}
	// Nothing was written: its environment is gone, or another site has the name.
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM site_domains WHERE hostname = $1)`, d.Hostname).Scan(&taken); err != nil {
		return fmt.Errorf("read domain: %w", err)
	}
	if taken {
		return site.ErrDomainTaken
	}
	return site.ErrNoEnvironment
}
