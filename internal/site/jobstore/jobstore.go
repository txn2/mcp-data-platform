// Package jobstore is the PostgreSQL store of a site's long work: publishes,
// copies, checks and captures.
package jobstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/site"
)

func nullable(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}

// Jobs are the jobs in db.
type Jobs struct{ db *sql.DB }

// New reads and writes the jobs of db.
func New(db *sql.DB) *Jobs { return &Jobs{db: db} }

// NewID is a job's id.
func NewID() string { return "sjob_" + uuid.NewString() }

// CreateJob records a job as running.
func (s *Jobs) CreateJob(ctx context.Context, j *site.Job) error {
	if j.Own() {
		if err := s.clearOwn(ctx, j.SiteID, j.CreatedBy, j.Kind); err != nil {
			return err
		}
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO site_jobs (id, site_id, kind, phase, environment, source, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING status, created_at, updated_at`,
		j.ID, j.SiteID, j.Kind, j.Phase, j.Environment, j.Source, j.CreatedBy).Scan(&j.Status, &j.CreatedAt, &j.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create job: %w", err)
	}
	if j.Skipped == nil {
		j.Skipped = []site.Skipped{}
	}
	j.Forms = []site.FormPage{}
	*j = j.Placed()
	return nil
}

const jobColumns = `id, site_id, kind, status, phase, environment, source, done, total, pages, bytes, skipped_count, redirects, skipped,
	release_number, error, created_by, created_at, updated_at, forms, left_over, result`

func scanJob(row interface{ Scan(...any) error }) (*site.Job, error) {
	j := &site.Job{}
	var skipped, forms, result []byte
	err := row.Scan(&j.ID, &j.SiteID, &j.Kind, &j.Status, &j.Phase, &j.Environment, &j.Source, &j.Done, &j.Total, &j.Pages,
		&j.Bytes, &j.SkippedCount, &j.Redirects, &skipped, &j.Release, &j.Error, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &forms, &j.LeftOver, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, site.ErrNoJob
	}
	if err != nil {
		return nil, fmt.Errorf("read job: %w", err)
	}
	j.Skipped, j.Result = []site.Skipped{}, result
	if err := json.Unmarshal(skipped, &j.Skipped); err != nil {
		return nil, fmt.Errorf("decode skipped addresses: %w", err)
	}
	if err := json.Unmarshal(forms, &j.Forms); err != nil {
		return nil, fmt.Errorf("decode pages with a form: %w", err)
	}
	*j = j.Placed()
	return j, nil
}

// Job reads a job by id.
func (s *Jobs) Job(ctx context.Context, id string) (*site.Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM site_jobs WHERE id = $1`, id))
}

// OfSite are the jobs that everyone who manages the site sees. The others are
// one person's own.
const OfSite = `kind IN ('publish', 'crawl')`

// maxOwn is how many of a person's own results of one kind a site keeps.
const maxOwn = 3

// clearOwn drops a person's own results on a site past the newest few.
func (s *Jobs) clearOwn(ctx context.Context, siteID, person, kind string) error {
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM site_jobs WHERE status <> 'running' AND id IN (
			SELECT id FROM site_jobs WHERE site_id = $1 AND created_by = $2 AND kind = $3 ORDER BY created_at DESC OFFSET $4)`,
		siteID, person, kind, maxOwn)
	if err != nil {
		return fmt.Errorf("drop earlier results: %w", err)
	}
	return nil
}

// ExpireOwnJobs drops the results of a day ago that belong to one person.
func (s *Jobs) ExpireOwnJobs(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM site_jobs WHERE NOT (`+OfSite+`) AND updated_at < NOW() - INTERVAL '1 day'`); err != nil {
		return fmt.Errorf("drop expired results: %w", err)
	}
	return nil
}

const (
	selectJobs = `SELECT ` + jobColumns + ` FROM site_jobs `
	activeSQL  = selectJobs + `WHERE site_id = $1 AND status = $2 AND ` + OfSite + ` ORDER BY created_at DESC`
	unseenSQL  = selectJobs + `WHERE site_id = $1 AND status <> $2 AND seen_at IS NULL AND ` + OfSite + ` ORDER BY created_at DESC LIMIT $3`
)

// ActiveJobs lists a site's running jobs, newest first.
func (s *Jobs) ActiveJobs(ctx context.Context, siteID string) ([]site.Job, error) {
	return s.jobs(ctx, activeSQL, siteID, site.JobRunning)
}

// unseen bounds the results kept for somebody to look at.
const unseen = 20

// UnseenJobs lists a site's finished jobs that nobody has looked at (#3379),
// the newest first.
func (s *Jobs) UnseenJobs(ctx context.Context, siteID string) ([]site.Job, error) {
	return s.jobs(ctx, unseenSQL, siteID, site.JobRunning, unseen)
}

// JobSeen records that somebody looked at a job's result.
func (s *Jobs) JobSeen(ctx context.Context, siteID, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE site_jobs SET seen_at = COALESCE(seen_at, NOW()) WHERE id = $1 AND site_id = $2 AND status <> $3 AND `+OfSite, id, siteID, site.JobRunning)
	if err != nil {
		return fmt.Errorf("mark job seen: %w", err)
	}
	return oneRow(res)
}

// jobs reads the jobs of a statement of this file.
func (s *Jobs) jobs(ctx context.Context, statement string, args ...any) ([]site.Job, error) {
	rows, err := s.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []site.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return out, nil
}

// ReportJob records progress, which is the job's heartbeat, and reads in the
// same statement whether it was asked to stop.
func (s *Jobs) ReportJob(ctx context.Context, id string, p site.JobProgress) (bool, error) {
	var stop bool
	err := s.db.QueryRowContext(ctx, `
		UPDATE site_jobs SET phase = $2, done = $3, total = $4, pages = $5, redirects = $6, bytes = $7, skipped_count = $8, updated_at = NOW()
		 WHERE id = $1 RETURNING stop_requested`, id, p.Phase, p.Done, p.Total, p.Pages, p.Redirects, p.Bytes, p.Skipped).Scan(&stop)
	if errors.Is(err, sql.ErrNoRows) {
		return false, site.ErrNoJob
	}
	if err != nil {
		return false, fmt.Errorf("report job: %w", err)
	}
	return stop, nil
}

// FinishJob records how a job ended.
func (s *Jobs) FinishJob(ctx context.Context, id string, r site.JobResult) error {
	skipped, err := json.Marshal(nonNilSkipped(r.Skipped))
	if err != nil {
		return fmt.Errorf("encode skipped addresses: %w", err)
	}
	if r.Forms == nil {
		r.Forms = []site.FormPage{}
	}
	forms, err := json.Marshal(r.Forms)
	if err != nil {
		return fmt.Errorf("encode pages with a form: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE site_jobs SET status = $2, release_number = $3, pages = $4, redirects = $5, skipped = $6, error = $7, updated_at = NOW(), forms = $8, left_over = $9, result = $10
		 WHERE id = $1`, id, r.Status, r.Release, r.Pages, r.Redirects, skipped, r.Error, forms, r.LeftOver, nullable(r.Result))
	if err != nil {
		return fmt.Errorf("finish job: %w", err)
	}
	return oneRow(res)
}

func nonNilSkipped(in []site.Skipped) []site.Skipped {
	if in == nil {
		return []site.Skipped{}
	}
	return in
}

// StopJob asks a running job to stop; the replica running it reads this at
// its next report.
func (s *Jobs) StopJob(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE site_jobs SET stop_requested = TRUE WHERE id = $1 AND status = $2`, id, site.JobRunning)
	if err != nil {
		return fmt.Errorf("stop job: %w", err)
	}
	return oneRow(res)
}

// oneRow is site.ErrNoJob for a statement that changed no job.
func oneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return site.ErrNoJob
	}
	return nil
}
