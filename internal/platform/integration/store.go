package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/runstate"
)

// ErrNotBound is an operation with no script chosen.
var ErrNotBound = errors.New("no script is chosen for this operation")

// Store keeps bindings and items in PostgreSQL.
type Store struct{ DB *sql.DB }

const bindingColumns = `id::text, operation, script_id::text, interval_seconds, COALESCE(current_run_id, ''), retry_requested,
	last_started_at, last_run_id, last_status, last_reason, last_error, last_finished_at, created_by, updated_by, created_at, updated_at`

func scanBinding(row interface{ Scan(...any) error }) (*Binding, error) {
	b := &Binding{}
	if err := row.Scan(&b.ID, &b.Operation, &b.ScriptID, &b.IntervalSeconds, &b.CurrentRunID, &b.RetryRequested,
		&b.LastStartedAt, &b.LastRunID, &b.LastStatus, &b.LastReason, &b.LastError, &b.LastFinishedAt,
		&b.CreatedBy, &b.UpdatedBy, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return nil, err
	}
	return b, nil
}

// Binding is the operation's binding, nil when no script is chosen.
func (s *Store) Binding(ctx context.Context, op string) (*Binding, error) {
	b, err := scanBinding(s.DB.QueryRowContext(ctx, `SELECT `+bindingColumns+` FROM integration_bindings WHERE operation = $1`, op))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no script chosen is no binding, not an error
	}
	if err != nil {
		return nil, fmt.Errorf("reading the %s binding: %w", op, err)
	}
	return b, nil
}

// asLogged is what the Change Log compares of a binding (#3563): what was
// chosen, not how its runs went.
const asLogged = `jsonb_build_object('script_id', script_id, 'interval_seconds', interval_seconds) AS row`

var bind = configlog.Change{
	Kind: configlog.KindSetting, Key: "'integration/' || $1::text", By: "$4",
	Prior: `SELECT ` + asLogged + ` FROM integration_bindings WHERE operation = $1`,
	Write: `
		INSERT INTO integration_bindings (operation, script_id, interval_seconds, retry_requested, created_by, updated_by)
		VALUES ($1, $2, $3, TRUE, $4, $4)
		ON CONFLICT (operation) DO UPDATE SET script_id = $2, interval_seconds = $3, retry_requested = TRUE,
			updated_by = $4, updated_at = NOW()
		RETURNING *, ` + asLogged,
}.SavedReturning(bindingColumns)

var unbind = configlog.Change{
	Kind: configlog.KindSetting, Key: "'integration/' || $1::text", By: "$2",
	Write: `DELETE FROM integration_bindings WHERE operation = $1 RETURNING ` + asLogged,
}.Deleted()

// Bind chooses the script for an operation, or changes it or its interval.
// The next pass calls the script with every item.
func (s *Store) Bind(ctx context.Context, op, scriptID string, intervalSeconds int, by string) (*Binding, error) {
	var b *Binding
	err := configlog.Based(ctx, s.DB, configlog.KindSetting, "integration/"+op, func(on configlog.DB) (err error) {
		b, err = scanBinding(on.QueryRowContext(ctx, bind, op, scriptID, intervalSeconds, by))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("choosing the %s script: %w", op, err)
	}
	s.wake(ctx)
	return b, nil
}

// Clear removes the operation's binding and every status it kept, and records
// it by the author configlog.WithAuthor named.
func (s *Store) Clear(ctx context.Context, op string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("clearing the %s script: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, unbind, op, configlog.Author(ctx))
	if err != nil {
		return false, fmt.Errorf("clearing the %s script: %w", op, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM integration_items WHERE operation = $1`, op); err != nil {
		return false, fmt.Errorf("clearing the %s statuses: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("clearing the %s script: %w", op, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RequestRetry asks the next pass to call the operation's script with every
// item, and wakes the passes.
func (s *Store) RequestRetry(ctx context.Context, op string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE integration_bindings SET retry_requested = TRUE WHERE operation = $1`, op)
	if err != nil {
		return fmt.Errorf("asking for a %s retry: %w", op, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotBound
	}
	s.wake(ctx)
	return nil
}

// Channel is where a change to an operation's items is announced.
const Channel = "integration_changed"

// wake announces a change every replica's loop hears.
func (s *Store) wake(ctx context.Context) {
	_, _ = s.DB.ExecContext(ctx, `SELECT pg_notify($1, 'binding')`, Channel)
}

// Items is every item the operation's script was last handed.
func (s *Store) Items(ctx context.Context, op string) ([]StoredItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_key, attrs, status, message, removing, failed_run, checked_at, pending_since
		FROM integration_items WHERE operation = $1 ORDER BY item_key`, op)
	if err != nil {
		return nil, fmt.Errorf("reading the %s items: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	out := []StoredItem{}
	for rows.Next() {
		var it StoredItem
		var attrs []byte
		if err := rows.Scan(&it.Key, &attrs, &it.Status, &it.Message, &it.Removing, &it.FailedRun, &it.CheckedAt, &it.PendingSince); err != nil {
			return nil, fmt.Errorf("reading the %s items: %w", op, err)
		}
		if err := json.Unmarshal(attrs, &it.Entry); err != nil {
			return nil, fmt.Errorf("reading the %s item %s: %w", op, it.Key, err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the %s items: %w", op, err)
	}
	return out, nil
}

// ItemsByKey is the stored items among keys, by key.
func (s *Store) ItemsByKey(ctx context.Context, op string, keys []string) (map[string]StoredItem, error) {
	out := map[string]StoredItem{}
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT item_key, status, message, failed_run, checked_at, pending_since
		FROM integration_items WHERE operation = $1 AND item_key = ANY($2::text[]) AND NOT removing`, op, pq.Array(keys))
	if err != nil {
		return nil, fmt.Errorf("reading the %s statuses: %w", op, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var it StoredItem
		if err := rows.Scan(&it.Key, &it.Status, &it.Message, &it.FailedRun, &it.CheckedAt, &it.PendingSince); err != nil {
			return nil, fmt.Errorf("reading the %s statuses: %w", op, err)
		}
		out[it.Key] = it
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the %s statuses: %w", op, err)
	}
	return out, nil
}

// insertRunSQL writes an integration's run, queued as an event's or a watch's
// run is: when its script runs one at a time it waits its turn rather than
// being refused.
const insertRunSQL = `
	INSERT INTO script_runs (id, script_id, script_version_id, version, trigger_kind, status, params,
	                         requested_by, fire_time, scheduled_for, state_revision, state_read, exclusive, queued,
	                         call, run_as)
	VALUES ($1, $2, $3, $4, 'integration', 'pending', '{}'::jsonb, $5, NOW(), NOW(),
	        ` + scriptstore.StateAtCreation + `, FALSE,
	        COALESCE((SELECT exclusive_mode <> 'off' FROM scripts WHERE id = $2), FALSE),
	        $6, $7)`

// StartRun records the items a run adds (pending), the entries that changed,
// and the items it removes (removing), queues the run and marks it the operation's run in flight, in one
// transaction, then tells the run workers.
func (s *Store) StartRun(ctx context.Context, op string, r NewRun) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting the %s run: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The binding first, the order Apply and Clear take their locks in: marking
	// the items first deadlocked with a Clear that held the binding and waited
	// on the items. A binding cleared meanwhile starts no run.
	var bound int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM integration_bindings WHERE operation = $1 FOR UPDATE`, op).Scan(&bound)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("starting the %s run: %w", op, ErrNotBound)
	}
	if err != nil {
		return fmt.Errorf("starting the %s run: %w", op, err)
	}
	if err := markItems(ctx, tx, op, r); err != nil {
		return err
	}
	callJSON, err := json.Marshal(r.Call)
	if err != nil {
		return fmt.Errorf("encoding the %s request: %w", op, err)
	}
	roles := r.Roles
	if roles == nil {
		roles = []string{}
	}
	runAs, _ := json.Marshal(runstate.RunAs{Email: r.Approver, Roles: roles})
	if _, err := tx.ExecContext(ctx, insertRunSQL, r.ID, r.ScriptID, r.VersionID, r.Version, r.Approver, callJSON, runAs); err != nil {
		return fmt.Errorf("queuing the %s run: %w", op, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE integration_bindings SET current_run_id = $2, retry_requested = FALSE,
		last_started_at = NOW(), last_reason = $3 WHERE operation = $1`, op, r.ID, r.Reason); err != nil {
		return fmt.Errorf("marking the %s run: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("starting the %s run: %w", op, err)
	}
	_, _ = s.DB.ExecContext(ctx, `SELECT pg_notify($1, $2)`, scriptstore.NotifyChannel, r.ScriptID)
	return nil
}

// Lock takes the advisory lock one replica's pass holds.
func (s *Store) Lock(ctx context.Context) (release func(), ok bool, err error) {
	return advisorylock.Try(ctx, s.DB, advisorylock.ID(LockKey))
}

// markItems records the items a run adds as pending, the entry now of each one
// that changed, whose status stays until the run answers, and the ones it
// removes as removing, in the run's transaction.
func markItems(ctx context.Context, tx *sql.Tx, op string, r NewRun) error {
	for _, it := range r.Added {
		attrs, _ := json.Marshal(it.Entry)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO integration_items (operation, item_key, attrs, status) VALUES ($1, $2, $3, 'pending')
			ON CONFLICT (operation, item_key) DO UPDATE SET attrs = $3, status = 'pending', message = '',
				removing = FALSE, failed_run = '', checked_at = NULL, pending_since = NULL`, op, it.Key, attrs); err != nil {
			return fmt.Errorf("recording the %s item %s: %w", op, it.Key, err)
		}
	}
	for _, it := range r.Changed {
		attrs, _ := json.Marshal(it.Entry)
		if _, err := tx.ExecContext(ctx, `UPDATE integration_items SET attrs = $3
			WHERE operation = $1 AND item_key = $2`, op, it.Key, attrs); err != nil {
			return fmt.Errorf("recording the %s item %s: %w", op, it.Key, err)
		}
	}
	if len(r.Removed) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE integration_items SET removing = TRUE
			WHERE operation = $1 AND item_key = ANY($2::text[])`, op, pq.Array(r.Removed)); err != nil {
			return fmt.Errorf("recording the %s removals: %w", op, err)
		}
	}
	return nil
}

// RecordRefusal records why a pass could not call the script, and holds the
// next try to the operation's interval.
func (s *Store) RecordRefusal(ctx context.Context, op, reason string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE integration_bindings SET retry_requested = FALSE, last_started_at = NOW(),
		last_finished_at = NOW(), last_status = 'failed', last_error = $2, last_run_id = '' WHERE operation = $1`, op, reason); err != nil {
		return fmt.Errorf("recording why %s did not run: %w", op, err)
	}
	return nil
}

// RunOutcome reads a run; Finished is false while it is pending or running.
func (s *Store) RunOutcome(ctx context.Context, runID string) (RunOutcome, error) {
	var out RunOutcome
	var finished *time.Time
	var callJSON []byte
	err := s.DB.QueryRowContext(ctx, `SELECT status, COALESCE(error, ''), result, call, finished_at FROM script_runs WHERE id = $1`, runID).
		Scan(&out.Status, &out.Error, &out.Result, &callJSON, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		// A run that is gone (its script was deleted) ended.
		return RunOutcome{Finished: true, Status: "failed", Error: "the run no longer exists"}, nil
	}
	if err != nil {
		return out, fmt.Errorf("reading run %s: %w", runID, err)
	}
	out.Finished = finished != nil
	if len(callJSON) > 0 {
		_ = json.Unmarshal(callJSON, &out.Call)
	}
	return out, nil
}

// Apply writes a finished run's statuses, deletes the items it removed, and
// clears the run in flight, in one transaction. It locks the binding row
// first, the order StartRun and Clear take their locks in (binding, then
// items): writing the items first deadlocked with a Clear that held the
// binding and waited on the items (#2691). ready is the items the script
// answered ready for that were not ready before.
func (s *Store) Apply(ctx context.Context, op string, a Applied) (ready []string, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("applying the %s run: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM integration_bindings WHERE operation = $1 FOR UPDATE`, op); err != nil {
		return nil, fmt.Errorf("applying the %s run: %w", op, err)
	}
	if ready, err = applyResults(ctx, tx, op, a.Results); err != nil {
		return nil, err
	}
	if err := closeRun(ctx, tx, op, a); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("applying the %s run: %w", op, err)
	}
	return ready, nil
}

// applyResultSQL records one item's answer, and returns whether it was not
// ready before; one marked failed with every other when the script itself
// failed says nothing of that. pending_since outlives such a run, which is no
// answer of the script's: what the item waits for did not begin again.
const applyResultSQL = `
	WITH was AS (SELECT status, failed_run, pending_since FROM integration_items WHERE operation = $1 AND item_key = $2)
	UPDATE integration_items SET status = $3, message = $4, failed_run = '', checked_at = NOW(),
		pending_since = CASE WHEN $3 = 'pending' THEN COALESCE(pending_since, NOW()) END
	WHERE operation = $1 AND item_key = $2 AND NOT removing
	RETURNING (SELECT pending_since IS NOT NULL OR (status <> 'ready' AND failed_run = '') FROM was)`

// applyResults records what the script answered for each item; ready is the
// ones that are ready now and were not before.
func applyResults(ctx context.Context, tx *sql.Tx, op string, results map[string]ItemResult) (ready []string, err error) {
	for key, r := range results {
		var unready bool
		err := tx.QueryRowContext(ctx, applyResultSQL, op, key, r.Status, r.Message).Scan(&unready)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("recording the %s status of %s: %w", op, key, err)
		}
		if unready && r.Status == StatusReady {
			ready = append(ready, key)
		}
	}
	return ready, nil
}

// closeRun marks what a run that failed was asked about, drops what it
// removed, and clears the run in flight.
func closeRun(ctx context.Context, tx *sql.Tx, op string, a Applied) error {
	if len(a.Failed) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE integration_items SET status = 'failed', message = $3, failed_run = $4, checked_at = NOW()
			WHERE operation = $1 AND item_key = ANY($2::text[]) AND NOT removing`, op, pq.Array(a.Failed), a.FailWith, a.RunID); err != nil {
			return fmt.Errorf("recording the %s failure: %w", op, err)
		}
	}
	if len(a.Removed) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM integration_items WHERE operation = $1 AND item_key = ANY($2::text[]) AND removing`,
			op, pq.Array(a.Removed)); err != nil {
			return fmt.Errorf("removing the %s items: %w", op, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE integration_bindings SET current_run_id = NULL, last_run_id = $2, last_status = $3,
		last_error = $4, last_finished_at = NOW() WHERE operation = $1 AND current_run_id = $2`, op, a.RunID, a.Status, a.Error); err != nil {
		return fmt.Errorf("closing the %s run: %w", op, err)
	}
	return nil
}
