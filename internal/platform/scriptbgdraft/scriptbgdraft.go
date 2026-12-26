// Package scriptbgdraft is the long draft run (#2117): an administrator can
// run_draft an unsaved script past the 60 seconds a draft is held to, up to
// the deployment's scripts.draft.max_seconds, for a flow a short draft cannot
// get through -- driving a slow web app, a long export. A draft longer than
// the inline wait runs in the background and answers with its run id at once;
// get_run reads its log and progress as it goes, and the draft's whole result
// once it ends. It still runs as the caller, writes only with allow_writes and
// is recorded for tests, exactly as an inline draft is.
//
// A background draft is kept in script_draft_runs, so get_run answers it on
// any replica. The replica executing it writes what it has reported every few
// seconds; a draft whose replica stopped reads as failed once its deadline
// has passed.
package scriptbgdraft

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
)

// DefaultSeconds is a draft's time limit when the deployment sets none, which
// is also the longest a draft is waited on inline.
const DefaultSeconds = int(scriptrun.DraftTimeout / time.Second)

// CeilingSeconds is the most scripts.draft.max_seconds may be.
const CeilingSeconds = 3600

// MaxSecondsKey names the setting in a refusal.
const MaxSecondsKey = "scripts.draft.max_seconds"

// Config is the scripts.draft section.
type Config struct {
	// MaxSeconds is the longest an administrator's run_draft may ask for with
	// timeout_seconds. Zero is DefaultSeconds, which no draft may pass.
	MaxSeconds int `yaml:"max_seconds,omitempty"`
}

// Validate refuses a ceiling a draft cannot be given.
func (c Config) Validate() error {
	if c.MaxSeconds != 0 && (c.MaxSeconds < DefaultSeconds || c.MaxSeconds > CeilingSeconds) {
		return fmt.Errorf("draft limit %s must be between %d and %d, not %d", MaxSecondsKey, DefaultSeconds, CeilingSeconds, c.MaxSeconds)
	}
	return nil
}

// Max is the longest a draft may run on this deployment.
func (c Config) Max() time.Duration {
	if c.MaxSeconds <= 0 {
		return scriptrun.DraftTimeout
	}
	return time.Duration(c.MaxSeconds) * time.Second
}

// limitOf is where a limit an administrator set comes from. persona joins the
// names of somebody who holds several.
func limitOf(persona string) string {
	if names := personaname.Names(persona); len(names) > 1 {
		return "the longest limit an administrator set for one of the personas " + strings.Join(names, ", ")
	}
	return fmt.Sprintf("the limit an administrator set for the %s persona", persona)
}

// Decide reads run_draft's timeout_seconds for a caller: the draft's time
// limit, and whether it runs in the background. Zero is the default limit.
// More than the caller may ask for is the most they may, which note says
// (#2942). An administrator may ask for up to Max; anyone else for up to
// allowed, the limit an administrator set for persona (#3246), and without
// one for the default. A draft asking for longer than a draft is waited on
// runs in the background even when its limit was lowered to that wait
// (#3003): a model client gives up on a call at about the same time, so an
// inline answer would arrive after the caller had gone, without the run id or
// the note.
func (c Config) Decide(seconds int, admin bool, allowed time.Duration, persona string) (limit time.Duration, background bool, note string) {
	if seconds <= 0 {
		return scriptrun.DraftTimeout, false, ""
	}
	asked := time.Duration(seconds) * time.Second
	if asked > scriptrun.DraftTimeout && !admin && allowed <= scriptrun.DraftTimeout {
		return scriptrun.DraftTimeout, false, fmt.Sprintf("timeout_seconds %d was lowered to %d: a longer draft is an administrator's to run, "+
			"or a member's of a persona an administrator allows longer drafts. Save the script and run it with run_script for longer.", seconds, DefaultSeconds)
	}
	ceiling, why := c.Max(), fmt.Sprintf("the most this deployment allows (%s)", MaxSecondsKey)
	if !admin {
		ceiling, why = c.Own(false, allowed), limitOf(persona)
	}
	limit = asked
	if limit > ceiling {
		limit = ceiling
		note = fmt.Sprintf("timeout_seconds %d was lowered to %d, %s.", seconds, int(limit/time.Second), why)
	}
	return limit, asked > scriptrun.DraftTimeout, note
}

// Own is the longest a caller may run a draft for: Max for an administrator,
// allowed for a member of a persona given longer, the default otherwise.
func (c Config) Own(admin bool, allowed time.Duration) time.Duration {
	if admin {
		return c.Max()
	}
	return max(scriptrun.DraftTimeout, min(allowed, c.Max()))
}

// Status values a background draft has.
const (
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

// Run is one background draft as get_run reads it.
type Run struct {
	ID         string          `json:"run_id"`
	Owner      string          `json:"-"`
	Script     string          `json:"script"`
	Status     string          `json:"status"`
	Log        string          `json:"log"`
	Progress   json.RawMessage `json:"progress,omitempty"`
	Error      string          `json:"error,omitempty"`
	Draft      json.RawMessage `json:"draft,omitempty"`
	StartedAt  time.Time       `json:"started_at"`
	Deadline   time.Time       `json:"deadline"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	// ReportedAt is when the executing replica last wrote the draft.
	ReportedAt time.Time `json:"-"`
}

// ErrNotFound is a run id no background draft has.
var ErrNotFound = errors.New("no background draft has that id")

// Store keeps background drafts.
type Store struct{ db *sql.DB }

// NewStore returns the store over db, or nil without one.
func NewStore(db *sql.DB) *Store {
	if db == nil {
		return nil
	}
	return &Store{db: db}
}

// keep is how long a finished draft is answered for.
const keep = "7 days"

// start records a draft starting, unless its owner already has most running,
// and drops the ones finished long ago. The count and the insert are made
// under a lock on the owner, so two calls at once, on any replicas, cannot
// both pass the count.
func (s *Store) start(ctx context.Context, r Run, most int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("scriptbgdraft: starting the draft: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('script_draft_runs:' || $1))`, r.Owner); err != nil {
		return fmt.Errorf("scriptbgdraft: locking the owner's drafts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM script_draft_runs WHERE finished_at < NOW() - $1::interval`, keep); err != nil {
		return fmt.Errorf("scriptbgdraft: dropping old drafts: %w", err)
	}
	n, err := running(ctx, tx, r.Owner)
	if err != nil {
		return err
	}
	if n >= most {
		return ErrTooMany
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO script_draft_runs (id, owner_email, script_name, status, deadline)
		VALUES ($1, $2, $3, $4, $5)`, r.ID, r.Owner, r.Script, StatusRunning, r.Deadline); err != nil {
		return fmt.Errorf("scriptbgdraft: recording the draft: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("scriptbgdraft: recording the draft: %w", err)
	}
	return nil
}

// report writes what the draft has reported so far. running is false once
// the draft is no longer running in the store: canceled by its owner.
func (s *Store) report(ctx context.Context, id, log string, progress json.RawMessage) (running bool, err error) {
	res, err := s.db.ExecContext(ctx, `UPDATE script_draft_runs SET log = $2, progress = $3, reported_at = NOW()
		WHERE id = $1 AND status = 'running'`, id, log, nullJSON(progress))
	if err != nil {
		return true, fmt.Errorf("scriptbgdraft: recording progress: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return true, fmt.Errorf("scriptbgdraft: recording progress: %w", err)
	}
	return n > 0, nil
}

// running counts owner's drafts still running: started, not ended, and not
// past their deadline by more than the grace a stopped replica is given.
func running(ctx context.Context, tx *sql.Tx, owner string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM script_draft_runs
		WHERE owner_email = $1 AND status = 'running' AND deadline > NOW() - $2::interval`, owner, graceInterval).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("scriptbgdraft: counting running drafts: %w", err)
	}
	return n, nil
}

// cancel marks owner's running draft canceled; done is false when owner has
// no such running draft. The replica running it reads the mark at its next
// report and stops it.
func (s *Store) cancel(ctx context.Context, id, owner string) (done bool, err error) {
	res, err := s.db.ExecContext(ctx, `UPDATE script_draft_runs
		SET status = 'canceled', error = 'canceled by its owner', finished_at = NOW()
		WHERE id = $1 AND owner_email = $2 AND status = 'running'`, id, owner)
	if err != nil {
		return false, fmt.Errorf("scriptbgdraft: canceling the draft: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("scriptbgdraft: canceling the draft: %w", err)
	}
	return n > 0, nil
}

// finish records how the draft ended.
func (s *Store) finish(ctx context.Context, r Run) error {
	_, err := s.db.ExecContext(ctx, `UPDATE script_draft_runs
		SET status = CASE WHEN status = 'canceled' THEN status ELSE $2 END, log = $3, progress = $4,
			error = CASE WHEN status = 'canceled' THEN error ELSE $5 END, draft = $6,
			finished_at = COALESCE(finished_at, NOW())
		WHERE id = $1 AND status IN ('running', 'canceled')`, r.ID, r.Status, r.Log, nullJSON(r.Progress), r.Error, nullJSON(r.Draft))
	if err != nil {
		return fmt.Errorf("scriptbgdraft: recording the end: %w", err)
	}
	return nil
}

// ByScript is owner's background drafts run under one script name, newest
// first, at most limit of them.
func (s *Store) ByScript(ctx context.Context, owner, script string, limit int) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, status, error, started_at, deadline, finished_at, reported_at
		FROM script_draft_runs WHERE owner_email = $1 AND script_name = $2 ORDER BY started_at DESC LIMIT $3`, owner, script, limit)
	if err != nil {
		return nil, fmt.Errorf("scriptbgdraft: listing drafts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Run{}
	for rows.Next() {
		r := Run{Owner: owner, Script: script}
		var finished sql.NullTime
		if err := rows.Scan(&r.ID, &r.Status, &r.Error, &r.StartedAt, &r.Deadline, &finished, &r.ReportedAt); err != nil {
			return nil, fmt.Errorf("scriptbgdraft: listing drafts: %w", err)
		}
		if finished.Valid {
			r.FinishedAt = &finished.Time
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scriptbgdraft: listing drafts: %w", err)
	}
	return out, nil
}

// Get reads one background draft.
func (s *Store) Get(ctx context.Context, id string) (*Run, error) {
	var (
		r                 Run
		progress, outcome []byte
		finished          sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, owner_email, script_name, status, log, progress, error, draft,
		started_at, deadline, finished_at, reported_at FROM script_draft_runs WHERE id = $1`, id).
		Scan(&r.ID, &r.Owner, &r.Script, &r.Status, &r.Log, &progress, &r.Error, &outcome,
			&r.StartedAt, &r.Deadline, &finished, &r.ReportedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scriptbgdraft: reading the draft: %w", err)
	}
	r.Progress, r.Draft = progress, outcome
	if finished.Valid {
		r.FinishedAt = &finished.Time
	}
	return &r, nil
}

func nullJSON(v json.RawMessage) any {
	if len(v) == 0 {
		return nil
	}
	return []byte(v)
}
