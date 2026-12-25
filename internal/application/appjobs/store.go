package appjobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// Sealer encrypts an answer kept in the database, bound to its job.
type Sealer interface {
	Enabled() bool
	SealBound(binding, plaintext string) (string, error)
	OpenBound(binding, sealed string) (string, error)
}

// Postgres keeps jobs in application_jobs. Without a Sealer the answer of a
// job is not kept, only whether it succeeded.
type Postgres struct {
	DB     *sql.DB
	Sealer Sealer
}

func binding(id string) string { return "application_jobs/" + id }

// Start implements Store, and drops the jobs of the day before. An
// application given by its id is kept by its name, as Latest reads it.
func (s Postgres) Start(ctx context.Context, j *Job) error {
	if _, err := s.DB.ExecContext(ctx, `
		WITH old AS (DELETE FROM application_jobs WHERE seen_at < NOW() - INTERVAL '1 day')
		INSERT INTO application_jobs (id, kind, application, environment, started_by, started_at)
		VALUES ($1, $2, COALESCE((SELECT name FROM applications WHERE id = $3), $3), $4, $5, $6)`,
		j.ID, j.Kind, j.Application, j.Environment, j.StartedBy, j.StartedAt); err != nil {
		return fmt.Errorf("starting a job: %w", err)
	}
	return nil
}

// Step implements Store.
func (s Postgres) Step(ctx context.Context, id string, at application.Step) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE application_jobs SET step = $2, done = $3, of = $4, seen_at = NOW() WHERE id = $1 AND status = 'running'`,
		id, at.Name, at.Done, at.Of); err != nil {
		return fmt.Errorf("recording a job's step: %w", err)
	}
	return nil
}

// Finish implements Store.
func (s Postgres) Finish(ctx context.Context, id string, end Ended) error {
	sealed := ""
	if s.sealing() {
		plain, err := json.Marshal(end.Answer)
		if err != nil {
			return fmt.Errorf("encoding a job's answer: %w", err)
		}
		if sealed, err = s.Sealer.SealBound(binding(id), string(plain)); err != nil {
			return fmt.Errorf("encrypting a job's answer: %w", err)
		}
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE application_jobs SET status = $2, detail = $3, answer = $4, seen_at = NOW(), finished_at = NOW() WHERE id = $1`,
		id, end.Status, end.Detail, sealed); err != nil {
		return fmt.Errorf("finishing a job: %w", err)
	}
	return nil
}

func (s Postgres) sealing() bool { return s.Sealer != nil && s.Sealer.Enabled() }

const jobColumns = `SELECT id, kind, application, environment,
	CASE WHEN status = 'running' AND seen_at < NOW() - INTERVAL '1 minute' THEN 'stopped' ELSE status END,
	step, done, of, detail, started_by, started_at, finished_at, answer FROM application_jobs `

// Get implements Store.
func (s Postgres) Get(ctx context.Context, id string) (*Job, error) {
	j, sealed, err := scan(s.DB.QueryRowContext(ctx, jobColumns+`WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, application.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if sealed == "" || !s.sealing() {
		return j, nil
	}
	plain, err := s.Sealer.OpenBound(binding(id), sealed)
	if err != nil {
		return nil, fmt.Errorf("decrypting a job's answer: %w", err)
	}
	if err := json.Unmarshal([]byte(plain), &j.Answer); err != nil {
		return nil, fmt.Errorf("reading a job's answer: %w", err)
	}
	return j, nil
}

// Latest implements Store, by the application's name or its id.
func (s Postgres) Latest(ctx context.Context, app string) (job *Job, found bool, err error) {
	j, _, err := scan(s.DB.QueryRowContext(ctx, jobColumns+`WHERE application = COALESCE((SELECT name FROM applications WHERE id = $1), $1) ORDER BY started_at DESC LIMIT 1`, app))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return j, err == nil, err
}

func scan(row *sql.Row) (*Job, string, error) {
	var j Job
	var sealed string
	var finished sql.NullTime
	if err := row.Scan(&j.ID, &j.Kind, &j.Application, &j.Environment, &j.Status, &j.Step, &j.Done, &j.Of, &j.Detail,
		&j.StartedBy, &j.StartedAt, &finished, &sealed); err != nil {
		return nil, "", fmt.Errorf("reading a job: %w", err)
	}
	if finished.Valid {
		j.FinishedAt = &finished.Time
	}
	return &j, sealed, nil
}
