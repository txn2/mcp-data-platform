// Package firestore keeps each schedule's stretches of refused fires (#2936).
package firestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Store keeps each schedule's stretches of refused fires in PostgreSQL.
type Store struct{ db *sql.DB }

// NewStore is the store over db, nil without one.
func NewStore(db *sql.DB) *Store {
	if db == nil {
		return nil
	}
	return &Store{db: db}
}

// Record counts run's fire as refused. The first of a stretch records run
// itself, failed with cause refused, and reports true; the rest are counted on
// the stretch, whose reason becomes the newest. A fire already counted changes
// nothing.
func (s *Store) Record(ctx context.Context, run *script.Run, reason string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("recording a refused fire: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The schedule's row serializes the replicas that walked this fire.
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM script_schedules WHERE id = $1 FOR UPDATE`, run.ScheduleID).Scan(&id); err != nil {
		return false, fmt.Errorf("reading the refused schedule: %w", err)
	}
	held, err := count(ctx, tx, run, reason)
	if err != nil {
		return false, err
	}
	first := false
	if !held {
		if first, err = insert(ctx, tx, run, reason); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("recording a refused fire: %w", err)
	}
	return first, nil
}

// count adds run's fire to the schedule's open stretch, saying so on the run
// recorded for it, and reports whether there is one.
func count(ctx context.Context, tx *sql.Tx, run *script.Run, reason string) (bool, error) {
	var runID string
	var fires int
	var last time.Time
	err := tx.QueryRowContext(ctx, `
		UPDATE script_schedule_refusals
		   SET fires = fires + CASE WHEN last_fire < $2 THEN 1 ELSE 0 END,
		       reason = $3, last_fire = GREATEST(last_fire, $2)
		 WHERE schedule_id = $1 AND ended_at IS NULL
		RETURNING run_id, fires, last_fire`, run.ScheduleID, run.FireTime, reason).Scan(&runID, &fires, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("counting a refused fire: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE script_runs SET error = $2, updated_at = NOW() WHERE id = $1`,
		runID, counted(reason, fires, last)); err != nil {
		return false, fmt.Errorf("saying a refused fire on its run: %w", err)
	}
	return true, nil
}

// counted is the error of a run standing for several refused fires.
func counted(reason string, fires int, last time.Time) string {
	if fires <= 1 {
		return reason
	}
	return fmt.Sprintf("%s. Refused %d times, until %s.", reason, fires, last.UTC().Format("2006-01-02 15:04 MST"))
}

// insert records run as the one the stretch it begins is shown as. The run
// names the version the fire would have executed, or the script's newest when
// it resolved none.
func insert(ctx context.Context, tx *sql.Tx, run *script.Run, reason string) (bool, error) {
	err := tx.QueryRowContext(ctx, `
		INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, requested_by,
		                         fire_time, scheduled_for, schedule_id, error, failure_cause, finished_at, environment)
		SELECT $1, v.script_id, v.id, v.version, $3, $4, $5, $6, $6, $7, $8, $9, NOW(), $10
		  FROM script_versions v
		 WHERE v.script_id = $2
		 ORDER BY (v.version = $11) DESC, v.version DESC
		 LIMIT 1
		ON CONFLICT DO NOTHING
		RETURNING script_version_id, version, created_at, updated_at`,
		run.ID, run.ScriptID, script.TriggerSchedule, script.RunStatusFailed, run.RequestedBy, run.FireTime,
		run.ScheduleID, reason, runstate.CauseRefused, run.Environment, run.Version).
		Scan(&run.VersionID, &run.Version, &run.CreatedAt, &run.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("recording a refused run: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO script_schedule_refusals (run_id, schedule_id, reason, first_fire, last_fire)
		VALUES ($1, $2, $3, $4, $4)`, run.ID, run.ScheduleID, reason, run.FireTime); err != nil {
		return false, fmt.Errorf("recording a refused stretch: %w", err)
	}
	run.Status, run.Error = script.RunStatusFailed, reason
	return true, nil
}

// End closes the schedule's open stretch: a fire of it produced a run. A
// failure is logged; the next fire that runs closes it.
func (s *Store) End(ctx context.Context, scheduleID string) {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE script_schedule_refusals SET ended_at = NOW()
		 WHERE schedule_id = $1 AND ended_at IS NULL`, scheduleID); err != nil {
		slog.WarnContext(ctx, "scripts: closing a schedule's refused fires failed",
			"schedule_id", logsan.SanitizeForLog(scheduleID), "error", logsan.SanitizeForLog(err.Error()))
	}
}
