package catalogimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
)

// Store keeps the import's runs and its mapping of DataHub URNs to catalog
// references in PostgreSQL.
type Store struct {
	db *sql.DB
}

// NewStore keeps runs and the mapping in db.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

var _ Mapping = (*Store)(nil)

const selectMap = `SELECT urn, reference FROM catalog_import_map`

// Map returns every URN the import has recorded and what it became.
func (s *Store) Map(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, selectMap)
	if err != nil {
		return nil, fmt.Errorf("reading the import map: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var urn, ref string
		if err := rows.Scan(&urn, &ref); err != nil {
			return nil, fmt.Errorf("reading the import map: %w", err)
		}
		out[urn] = ref
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the import map: %w", err)
	}
	return out, nil
}

const upsertMap = `
INSERT INTO catalog_import_map (urn, reference) VALUES ($1, $2)
ON CONFLICT (urn) DO UPDATE SET reference = EXCLUDED.reference, imported_at = NOW()`

// Record keeps what a URN became.
func (s *Store) Record(ctx context.Context, urn, reference string) error {
	if _, err := s.db.ExecContext(ctx, upsertMap, urn, reference); err != nil {
		return fmt.Errorf("recording %s: %w", urn, err)
	}
	return nil
}

// Run is one run of the import as every replica reports it.
type Run struct {
	ID         string     `json:"id"`
	SourceURL  string     `json:"source_url"`
	StartedBy  string     `json:"started_by"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Running is true while the run holds the import's lock; a run with no
	// finished_at that does not was cut off when its replica stopped.
	Running bool    `json:"running"`
	Report  *Report `json:"report,omitempty"`
	Error   string  `json:"error,omitempty"`
	// Status is running, finished, failed, stopped (by StoppedBy) or
	// interrupted, which is a run the portal's restart ended.
	Status    string `json:"status" example:"finished"`
	StoppedBy string `json:"stopped_by,omitempty"`
	// Progress is how far a run under way is.
	Progress *Progress `json:"progress,omitempty"`
}

// The statuses of a run.
const (
	StatusRunning     = "running"
	StatusFinished    = "finished"
	StatusFailed      = "failed"
	StatusStopped     = "stopped"
	StatusInterrupted = "interrupted"
)

// interruptedText is the error of a run its replica's stop ended.
const interruptedText = "the run stopped before it finished, when the replica running it stopped; start the import again"

const insertRun = `
INSERT INTO catalog_imports (source_url, started_by) VALUES ($1, $2)
RETURNING id::text, started_at`

// begin records a run's start.
func (s *Store) begin(ctx context.Context, sourceURL, by string) (Run, error) {
	r := Run{SourceURL: sourceURL, StartedBy: by, Running: true, Status: StatusRunning}
	if err := s.db.QueryRowContext(ctx, insertRun, sourceURL, by).Scan(&r.ID, &r.StartedAt); err != nil {
		return Run{}, fmt.Errorf("recording the import's start: %w", err)
	}
	return r, nil
}

const finishRun = `
UPDATE catalog_imports SET finished_at = NOW(), report = $2::jsonb, error = $3, outcome = $4 WHERE id = $1::uuid`

// finish records a run's end. outcome is stopped or interrupted, and empty for
// a run that came to its own end; one that did not has an error either way,
// which is what the release before reads.
func (s *Store) finish(ctx context.Context, id string, report *Report, failure, outcome string) error {
	if report == nil {
		report = newReport()
	}
	body, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encoding the import's report: %w", err)
	}
	if err := s.saveSkips(ctx, id, report.all); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, finishRun, id, string(body), failure, outcome); err != nil {
		return fmt.Errorf("recording the import's end: %w", err)
	}
	return nil
}

// skipsPerInsert bounds one statement of saveSkips.
const skipsPerInsert = 5000

const insertSkips = `
INSERT INTO catalog_import_skips (import_id, position, urn, code, reason, found_in)
SELECT $1::uuid, $2::int + n, urn, code, reason, found_in
FROM unnest($3::text[], $4::text[], $5::text[], $6::text[]) WITH ORDINALITY AS s(urn, code, reason, found_in, n)`

// saveSkips keeps everything a run did not carry over.
func (s *Store) saveSkips(ctx context.Context, id string, all []Skip) error {
	at := 0
	for some := range slices.Chunk(all, skipsPerInsert) {
		fields := make([][]string, 4)
		for _, k := range some {
			for i, v := range []string{k.URN, k.Code, k.Reason, k.Where} {
				fields[i] = append(fields[i], v)
			}
		}
		if _, err := s.db.ExecContext(ctx, insertSkips, id, at,
			pq.Array(fields[0]), pq.Array(fields[1]), pq.Array(fields[2]), pq.Array(fields[3])); err != nil {
			return fmt.Errorf("recording what was not imported: %w", err)
		}
		at += len(some)
	}
	return nil
}

// progress records how far a run is and reports whether somebody asked to stop
// it. A run that is no longer there is one to stop.
func (s *Store) progress(ctx context.Context, id string, p Progress) (stop bool, err error) {
	body, err := json.Marshal(p)
	if err != nil {
		return false, fmt.Errorf("encoding the import's progress: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `
		UPDATE catalog_imports SET progress = $2::jsonb WHERE id = $1::uuid RETURNING stop_requested_at IS NOT NULL`,
		id, string(body)).Scan(&stop)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording the import's progress: %w", err)
	}
	return stop, nil
}

// askStop asks a run under way to stop, and reports whether there is one.
func (s *Store) askStop(ctx context.Context, id, by string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE catalog_imports SET stop_requested_by = $2, stop_requested_at = NOW()
		WHERE id::text = $1 AND finished_at IS NULL`, id, by)
	if err != nil {
		return false, fmt.Errorf("asking the import to stop: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// selectRuns reads runs, the newest first. What was skipped is left out of a
// report unless it is asked for: it can be long.
const selectRuns = `
SELECT id::text, source_url, started_by, started_at, finished_at,
    (CASE WHEN $2 THEN report ELSE report - 'skipped' END)::text, error, outcome, progress::text, COALESCE(stop_requested_by, ''),
    finished_at IS NULL AND started_at = (SELECT MAX(started_at) FROM catalog_imports WHERE finished_at IS NULL)
FROM catalog_imports WHERE $3 = '' OR id::text = $3 ORDER BY started_at DESC, id LIMIT NULLIF($1, 0)`

// Runs lists the latest runs, newest first. running says whether the lock is
// held, which only the newest unfinished run can be holding.
func (s *Store) Runs(ctx context.Context, limit int, running bool) ([]Run, error) {
	return s.read(ctx, running, limit, true, "")
}

func (s *Store) read(ctx context.Context, running bool, limit int, skipped bool, id string) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, selectRuns, limit, skipped, id)
	if err != nil {
		return nil, fmt.Errorf("reading the imports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Run, 0)
	for rows.Next() {
		r, err := scanRun(rows, running)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the imports: %w", err)
	}
	return out, nil
}

func scanRun(rows *sql.Rows, running bool) (Run, error) {
	var r Run
	var finished sql.NullTime
	var report, outcome, progress string
	var newest bool
	if err := rows.Scan(&r.ID, &r.SourceURL, &r.StartedBy, &r.StartedAt, &finished, &report, &r.Error,
		&outcome, &progress, &r.StoppedBy, &newest); err != nil {
		return r, fmt.Errorf("reading the imports: %w", err)
	}
	if !finished.Valid {
		if r.Running = running && newest; !r.Running {
			r.Status, r.Error = StatusInterrupted, interruptedText
			return r, nil
		}
		r.Status, r.Progress = StatusRunning, &Progress{}
		if err := json.Unmarshal([]byte(progress), r.Progress); err != nil {
			return r, fmt.Errorf("reading the progress of import %s: %w", r.ID, err)
		}
		return r, nil
	}
	r.FinishedAt = &finished.Time
	err := r.finished(report, outcome)
	return r, err
}

// finished reads how a run that is over ended.
func (r *Run) finished(report, outcome string) error {
	r.Report = &Report{}
	if err := json.Unmarshal([]byte(report), r.Report); err != nil {
		return fmt.Errorf("reading the report of import %s: %w", r.ID, err)
	}
	if r.Report.SkippedByCode == nil { // a report from before there were codes
		r.Report.SkippedByCode = map[string]int{}
		for reason, n := range r.Report.SkippedByReason {
			r.Report.SkippedByCode[codeOf(reason)] += n
		}
	}
	switch {
	case outcome != "":
		r.Status = outcome
	case r.Error != "":
		r.Status = StatusFailed
	default:
		r.Status = StatusFinished
	}
	if r.Status != StatusStopped {
		r.StoppedBy = ""
	}
	return nil
}

const selectImported = `
SELECT EXISTS (SELECT 1 FROM catalog_imports WHERE source_url = $1 AND finished_at IS NOT NULL AND error = '')`

// imported reports whether a run against sourceURL has finished without error.
func (s *Store) imported(ctx context.Context, sourceURL string) (bool, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, selectImported, sourceURL).Scan(&done); err != nil {
		return false, fmt.Errorf("reading whether %s was imported: %w", sourceURL, err)
	}
	return done, nil
}
