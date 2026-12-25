package sitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Branches of a site (#2893). A branch that was released or closed takes no
// release again: every write of a release and every move of an environment
// reads its state in the transaction, locked, so a replica holding the site
// as it was, a publish started before, and two people releasing at once all
// meet the state as it stands.

// branchObject is a branch b of the site o as site.Branch reads it.
const branchObject = `json_build_object('original_id', o.id, 'original', o.name, 'started_from', b.started_from,
	'start_release', b.start_release, 'status', b.status, 'released', b.released, 'original_release', b.original_release,
	'created_by', b.created_by, 'created_at', b.created_at, 'ended_by', b.ended_by, 'ended_at', b.ended_at)`

// branchColumn is what a site is a branch of, NULL for none, as a column of a
// query over sites.
const branchColumn = `(SELECT ` + branchObject + ` FROM site_branches b JOIN sites o ON o.id = b.original_id WHERE b.site_id = sites.id)`

func decodeBranch(raw []byte) (*site.Branch, error) {
	if len(raw) == 0 {
		return nil, nil //nolint:nilnil // a site that is no branch
	}
	b := &site.Branch{}
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, fmt.Errorf("read a site's branch: %w", err)
	}
	return b, nil
}

// takesReleases refuses a branch that was released or closed, holding its
// state for the rest of the transaction.
func takesReleases(ctx context.Context, tx *sql.Tx, siteID string) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `
		SELECT `+branchObject+` FROM site_branches b JOIN sites o ON o.id = b.original_id
		 WHERE b.site_id = $1 FOR SHARE OF b`, siteID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the branch's state: %w", err)
	}
	b, err := decodeBranch(raw)
	if err != nil {
		return err
	}
	return b.ReadOnly()
}

// StartBranch records a site as a branch of another, filling when. A site that
// is itself a branch is nobody's original: it is ErrNotFound, as a deleted one
// is.
func (s *Store) StartBranch(ctx context.Context, siteID string, b *site.Branch) error {
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO site_branches (site_id, original_id, started_from, start_release, created_by)
		SELECT $1::text, o.id, $3::text, $4::int, $5::text FROM sites o
		 WHERE o.id = $2 AND NOT EXISTS (SELECT 1 FROM site_branches p WHERE p.site_id = o.id)
		RETURNING status, created_at`, siteID, b.OriginalID, b.StartedFrom, b.StartRelease, b.CreatedBy).Scan(&b.Status, &b.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return site.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("record the branch: %w", err)
	}
	return nil
}

// Branches lists a site's branches, newest first.
func (s *Store) Branches(ctx context.Context, originalID string) ([]site.BranchSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+branchObject+`, st.name, st.description, st.owner_email, made.n, made.last_at
		  FROM site_branches b JOIN sites o ON o.id = b.original_id JOIN sites st ON st.id = b.site_id
		  CROSS JOIN LATERAL (SELECT COUNT(*) AS n, MAX(r.created_at) AS last_at FROM site_releases r
		                       WHERE r.site_id = st.id AND (b.started_from = 'empty' OR r.number > 1)) made
		 WHERE b.original_id = $1 ORDER BY b.created_at DESC, st.name`, originalID)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.BranchSummary{}
	for rows.Next() {
		var raw []byte
		var sum site.BranchSummary
		if err := rows.Scan(&raw, &sum.Name, &sum.Description, &sum.OwnerEmail, &sum.Releases, &sum.ReleasedAt); err != nil {
			return nil, fmt.Errorf("read branch: %w", err)
		}
		b, err := decodeBranch(raw)
		if err != nil {
			return nil, err
		}
		sum.Branch = *b
		out = append(out, sum)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	return out, nil
}

// LeftGone is the pages of the original a person chose to leave without a
// redirect.
func (s *Store) LeftGone(ctx context.Context, siteID string) ([]string, error) {
	out := []string{}
	err := s.db.QueryRowContext(ctx, `SELECT left_gone FROM site_branches WHERE site_id = $1`, siteID).Scan(pq.Array(&out))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read the pages left gone: %w", err)
	}
	return out, nil
}

// SetLeftGone adds a page to the ones left without a redirect, or takes it
// out.
func (s *Store) SetLeftGone(ctx context.Context, siteID, page string, gone bool) error {
	return s.onOpenBranch(ctx, siteID, `
		UPDATE site_branches SET redirects = CASE WHEN $2::bool THEN redirects - $1::text ELSE redirects END,
		       left_gone = CASE WHEN $2::bool THEN array_append(array_remove(left_gone, $1::text), $1::text) ELSE array_remove(left_gone, $1::text) END
		 WHERE site_id = $3`, page, gone, siteID)
}

// ChosenRedirects is where each missing page of a branch leads once it is
// released, by the page (#3394).
func (s *Store) ChosenRedirects(ctx context.Context, siteID string) (map[string]string, error) {
	return chosenRedirects(s.db.QueryRowContext(ctx, `SELECT redirects FROM site_branches WHERE site_id = $1`, siteID))
}

func chosenRedirects(row *sql.Row) (map[string]string, error) {
	out, raw := map[string]string{}, []byte(nil)
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the redirects of a branch: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("read the redirects of a branch: %w", err)
	}
	return out, nil
}

// ChooseRedirects keeps where pages lead, "" taking a choice back, and answers
// every choice. A page that leads somewhere is not left without a redirect.
func (s *Store) ChooseRedirects(ctx context.Context, siteID string, set map[string]string) (all map[string]string, err error) {
	keep, drop, pages := map[string]string{}, []string{}, []string{}
	for page, to := range set {
		if to == "" {
			drop = append(drop, page)
			continue
		}
		keep[page], pages = to, append(pages, page)
	}
	raw, err := json.Marshal(keep)
	if err != nil {
		return nil, fmt.Errorf("keep the redirects of a branch: %w", err)
	}
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		if err := openBranch(ctx, tx, siteID); err != nil {
			return err
		}
		all, err = chosenRedirects(tx.QueryRowContext(ctx, `
			UPDATE site_branches SET redirects = (redirects - $2::text[]) || $3::jsonb,
			       left_gone = ARRAY(SELECT p FROM unnest(left_gone) WITH ORDINALITY AS g(p, n) WHERE NOT (p = ANY($4::text[])) ORDER BY n)
			 WHERE site_id = $1 RETURNING redirects`, siteID, pq.Array(drop), raw, pq.Array(pages)))
		return err
	})
	return all, err
}

// CloseBranch ends a branch that was not released.
func (s *Store) CloseBranch(ctx context.Context, siteID, actor string) error {
	return s.onOpenBranch(ctx, siteID, `
		UPDATE site_branches SET status = 'closed', ended_by = $1, ended_at = NOW() WHERE site_id = $2`, actor, siteID)
}

// onOpenBranch runs one update of a branch's row, refusing one that ended.
func (s *Store) onOpenBranch(ctx context.Context, siteID, query string, args ...any) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := openBranch(ctx, tx, siteID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("change the branch: %w", err)
		}
		return nil
	})
}

// openBranch locks a branch's row for a change of it: ErrNotFound for a site
// that is no branch, and the refusal of one that ended.
func openBranch(ctx context.Context, tx *sql.Tx, siteID string) error {
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM site_branches WHERE site_id = $1 FOR UPDATE`, siteID).Scan(new(int))
	if errors.Is(err, sql.ErrNoRows) {
		return site.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("lock the branch: %w", err)
	}
	return takesReleases(ctx, tx, siteID)
}

// ReleaseBranch records a release of a branch as a release r of its original,
// moves the original's dev to it, and ends the branch, in one transaction: of
// two people releasing at once one succeeds, and the other leaves nothing.
func (s *Store) ReleaseBranch(ctx context.Context, siteID string, released int, r *site.Release, move *site.Pointer) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		// The original's row first, the order deleting it takes them in.
		if err := lockSite(ctx, tx, r.SiteID); err != nil {
			return err
		}
		if err := openBranch(ctx, tx, siteID); err != nil {
			return err
		}
		if err := recordOn(ctx, tx, r, move); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE site_branches SET status = 'released', released = $2, original_release = $3, ended_by = $4, ended_at = NOW()
			 WHERE site_id = $1`, siteID, released, r.Number, move.Actor); err != nil {
			return fmt.Errorf("end the branch: %w", err)
		}
		return nil
	})
}
