package planstore

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planbody"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// Plan is one as it is stored.
type Plan struct {
	RequestID string
	RunID     string
	Mode      string
	sha256    string
	// Sealed is the payload, empty once the plan has ended and for one that
	// may not be kept.
	Sealed   string
	Limits   planbody.Limits
	handlers []string
	// Sending is the last effect begun and Sent the last finished.
	Sending, Sent int
	Ended         bool
}

// Swept is a plan a sweep ended: its request, and the run that was to send it
// when one was started.
type Swept struct {
	RequestID string
	RunID     string
	// Calls is how many the plan had, and Sent how many went out.
	Calls int
	Sent  int
	Err   string
}

// Store keeps plans, and moves the runs that wait on them.
type Store interface {
	Save(ctx context.Context, r *Plan) error
	// Of is the plan a run made.
	Of(ctx context.Context, runID string) (*Plan, error)
	// ByRequest is the plan a request is about.
	ByRequest(ctx context.Context, requestID string) (*Plan, error)
	Mark(ctx context.Context, requestID string, sending, sent int) error
	End(ctx context.Context, requestID string) error
	StateRevision(ctx context.Context, scriptID string) (int64, error)
	// WaitedOn is the kind of request a run waited on, "" for none.
	WaitedOn(ctx context.Context, runID string) (subject string, err error)
	// Settle moves every run waiting on a decided request on, and returns the
	// runs it started for an approved one.
	Settle(ctx context.Context, requestID string) (started []string, err error)
	// Unsettled are the decided requests a run still waits on.
	Unsettled(ctx context.Context) ([]string, error)
	// Sweep deletes what every ended plan still holds, and returns the ones
	// whose run ended without saying what it sent.
	Sweep(ctx context.Context) ([]Swept, error)
	// Abandoned are the pending requests nothing needs: a plan's whose run no
	// longer waits, and a file version's that no run waits on and that is no
	// longer the file's newest.
	Abandoned(ctx context.Context) ([]string, error)
}

// ErrNoPlan is a plan that is not there.
var ErrNoPlan = errors.New("the plan is no longer kept")

// PostgresStore keeps plans in script_plans.
type PostgresStore struct{ db *sql.DB }

// NewStore is a store over db.
func NewStore(db *sql.DB) *PostgresStore { return &PostgresStore{db: db} }

const (
	saveSQL = `INSERT INTO script_plans (request_id, run_id, mode, sha256, effects, limits, handlers)
	VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7)`
	planColumns = `request_id, run_id, mode, sha256, COALESCE(effects, ''), limits, handlers, sending, sent, ended_at IS NOT NULL`
	ofRunSQL    = `SELECT ` + planColumns + ` FROM script_plans WHERE run_id = $1 ORDER BY created_at DESC LIMIT 1`
	byRequest   = `SELECT ` + planColumns + ` FROM script_plans WHERE request_id = $1`
	markSQL     = `UPDATE script_plans SET sending = $2, sent = $3 WHERE request_id = $1 AND ended_at IS NULL`
	endSQL      = `UPDATE script_plans SET effects = NULL, ended_at = COALESCE(ended_at, NOW()) WHERE request_id = $1`
	revisionSQL = `SELECT COALESCE((SELECT revision FROM script_state WHERE script_id = $1), 0)`
)

// Save implements Store.
func (s *PostgresStore) Save(ctx context.Context, r *Plan) error {
	raw, err := json.Marshal(r.Limits)
	if err != nil {
		return fmt.Errorf("encoding the plan's limits: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, saveSQL, r.RequestID, r.RunID, r.Mode, r.sha256, r.Sealed, raw, pq.Array(append([]string{}, r.handlers...))); err != nil {
		return fmt.Errorf("storing the plan: %w", err)
	}
	return nil
}

// Of implements Store.
func (s *PostgresStore) Of(ctx context.Context, runID string) (*Plan, error) {
	return s.plan(ctx, ofRunSQL, runID)
}

// ByRequest implements Store.
func (s *PostgresStore) ByRequest(ctx context.Context, requestID string) (*Plan, error) {
	return s.plan(ctx, byRequest, requestID)
}

func (s *PostgresStore) plan(ctx context.Context, query, id string) (*Plan, error) {
	var r Plan
	var raw []byte
	err := s.db.QueryRowContext(ctx, query, id).Scan(&r.RequestID, &r.RunID, &r.Mode, &r.sha256, &r.Sealed, &raw,
		pq.Array(&r.handlers), &r.Sending, &r.Sent, &r.Ended)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoPlan
	}
	if err != nil {
		return nil, fmt.Errorf("reading the plan: %w", err)
	}
	if err := json.Unmarshal(raw, &r.Limits); err != nil {
		return nil, fmt.Errorf("reading the plan's limits: %w", err)
	}
	return &r, nil
}

// Mark implements Store. A plan that has ended is not sent from.
func (s *PostgresStore) Mark(ctx context.Context, requestID string, sending, sent int) error {
	res, err := s.db.ExecContext(ctx, markSQL, requestID, sending, sent)
	if err != nil {
		return fmt.Errorf("recording how far the plan was sent: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("recording how far the plan was sent: %w", err)
	}
	if n == 0 {
		return ErrNoPlan
	}
	return nil
}

// End implements Store.
func (s *PostgresStore) End(ctx context.Context, requestID string) error {
	if _, err := s.db.ExecContext(ctx, endSQL, requestID); err != nil {
		return fmt.Errorf("ending the plan: %w", err)
	}
	return nil
}

// StateRevision implements Store.
func (s *PostgresStore) StateRevision(ctx context.Context, scriptID string) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, revisionSQL, scriptID).Scan(&n); err != nil {
		return 0, fmt.Errorf("reading the script's state: %w", err)
	}
	return n, nil
}

// The statements that move a waiting run on. settleSQL takes one run before it
// ends it, so two replicas settling one request start one run for each that
// waits.
const (
	settleSQL = `UPDATE script_runs r SET status = CASE a.status WHEN 'denied' THEN 'declined' ELSE a.status END,
	       finished_at = NOW(), updated_at = NOW()
	  FROM approval_requests a
	 WHERE a.id = $1 AND a.status IN ('approved', 'denied', 'withdrawn', 'expired')
	   AND r.id = (SELECT id FROM script_runs WHERE request_id = $1 AND status = 'waiting'
	                ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
	RETURNING r.id, r.status`
	continueSQL = `INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, params, requested_by,
	       fire_time, scheduled_for, schedule_id, state_revision, state_read, exclusive, queued, environment, event,
	       data, project_event, data_handlers, continues_run_id)
	SELECT $2, script_id, script_version_id, version, '` + runwait.TriggerApproval + `', '` + script.RunStatusPending + `', params, requested_by,
	       fire_time, NOW(), schedule_id, state_revision, state_read, exclusive, queued, environment, event, data, project_event, data_handlers, id
	  FROM script_runs WHERE id = $1`
	// The run that goes on reads the versions the one it continues was held to.
	keepFilesSQL = `INSERT INTO script_run_files (run_id, file_kind, file_id, version, gated)
	SELECT $2, file_kind, file_id, version, gated FROM script_run_files WHERE run_id = $1`
	waitedOnSQL  = `SELECT a.subject_kind FROM script_runs r JOIN approval_requests a ON a.id = r.request_id WHERE r.id = $1`
	unsettledSQL = `SELECT r.request_id FROM script_runs r JOIN approval_requests a ON a.id = r.request_id
	 WHERE r.status = 'waiting' AND a.status <> 'pending' LIMIT 100`
	// A plan is over when its request ended without an approval, when the run
	// an approval started has ended, and when no request was ever filed for it.
	sweepSQL = `UPDATE script_plans p SET effects = NULL, ended_at = NOW()
	  FROM script_plans q
	  LEFT JOIN approval_requests a ON a.id = q.request_id
	  LEFT JOIN script_runs s ON s.continues_run_id = q.run_id
	 WHERE p.request_id = q.request_id AND q.ended_at IS NULL
	   AND (a.status IN ('denied', 'withdrawn', 'expired')
	     OR (a.status = 'approved' AND s.finished_at IS NOT NULL)
	     OR (a.id IS NULL AND q.created_at < NOW() - INTERVAL '10 minutes'))
	RETURNING p.request_id, COALESCE(s.id, ''), p.sent, COALESCE((a.plan->>'calls')::int, 0), COALESCE(s.error, '')`
	abandonedSQL = `SELECT a.id FROM approval_requests a
	 WHERE a.status = 'pending' AND a.created_at < NOW() - INTERVAL '2 minutes'
	   AND ((a.subject_kind = 'plan'
	         AND NOT EXISTS (SELECT 1 FROM script_runs r WHERE r.id = a.run_id
	             AND (r.status IN ('pending', 'running') OR (r.status = 'waiting' AND r.request_id = a.id))))
	     OR (a.subject_kind = 'file_version'
	         AND NOT EXISTS (SELECT 1 FROM script_runs r WHERE r.request_id = a.id AND r.status = 'waiting')
	         AND NOT EXISTS (SELECT 1 FROM stored_files f
	             WHERE f.kind = a.file->>'kind' AND f.file_id = a.file->>'id' AND f.version = a.version))) LIMIT 100`
)

// WaitedOn implements Store.
func (s *PostgresStore) WaitedOn(ctx context.Context, runID string) (subject string, err error) {
	err = s.db.QueryRowContext(ctx, waitedOnSQL, runID).Scan(&subject)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("reading what the run waited on: %w", err)
	}
	return subject, nil
}

// Settle implements Store. Each run is moved on by itself, so one that cannot
// be holds back none of the others: the next sweep tries it again.
func (s *PostgresStore) Settle(ctx context.Context, requestID string) (started []string, err error) {
	for {
		run, next, err := s.settleOne(ctx, requestID)
		if err != nil || run == "" {
			return started, err
		}
		if next != "" {
			started = append(started, next)
		}
	}
}

func settling(err error) error { return fmt.Errorf("settling a request: %w", err) }

// settleOne moves one run waiting on a decided request on: its id, "" when none
// waits, and the run started for it.
func (s *PostgresStore) settleOne(ctx context.Context, requestID string) (runID, started string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", settling(err)
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	err = tx.QueryRowContext(ctx, settleSQL, requestID).Scan(&runID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", settling(err)
	}
	if status == approval.StatusApproved {
		started, err = continueRun(ctx, tx, runID)
	} else if _, err = tx.ExecContext(ctx, endSQL, requestID); err != nil {
		err = fmt.Errorf("ending a plan: %w", err)
	}
	if err != nil {
		return "", "", err
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_notify($1, $2)`, scriptstore.NotifyChannel, cmp.Or(started, runID)); err != nil {
		return "", "", settling(err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", settling(err)
	}
	return runID, started, nil
}

// continueRun starts the run an approval lets go on, held to the versions of
// the files the one it continues was.
func continueRun(ctx context.Context, tx *sql.Tx, runID string) (string, error) {
	started, err := pkgsession.GenerateScriptSessionID()
	if err != nil {
		return "", fmt.Errorf("naming the run that goes on: %w", err)
	}
	if _, err := tx.ExecContext(ctx, continueSQL, runID, started); err != nil {
		return "", fmt.Errorf("starting the run that goes on: %w", err)
	}
	if _, err := tx.ExecContext(ctx, keepFilesSQL, runID, started); err != nil {
		return "", fmt.Errorf("holding the files of the run that goes on: %w", err)
	}
	return started, nil
}

// Unsettled implements Store.
func (s *PostgresStore) Unsettled(ctx context.Context) ([]string, error) {
	return s.ids(ctx, unsettledSQL)
}

// Abandoned implements Store.
func (s *PostgresStore) Abandoned(ctx context.Context) ([]string, error) {
	return s.ids(ctx, abandonedSQL)
}

func (s *PostgresStore) ids(ctx context.Context, query string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("reading waiting plans: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading waiting plans: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading waiting plans: %w", err)
	}
	return out, nil
}

// Sweep implements Store.
func (s *PostgresStore) Sweep(ctx context.Context) ([]Swept, error) {
	rows, err := s.db.QueryContext(ctx, sweepSQL)
	if err != nil {
		return nil, fmt.Errorf("ending plans: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Swept
	for rows.Next() {
		var e Swept
		if err := rows.Scan(&e.RequestID, &e.RunID, &e.Sent, &e.Calls, &e.Err); err != nil {
			return nil, fmt.Errorf("ending plans: %w", err)
		}
		if e.RunID != "" {
			out = append(out, e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ending plans: %w", err)
	}
	return out, nil
}
