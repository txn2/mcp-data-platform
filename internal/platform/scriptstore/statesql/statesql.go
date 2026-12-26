// Package statesql is the memory an automation carries from run to run as it is
// stored (#1537): one JSON object with a revision, written by a run that
// succeeds or by a person, and the object the last change by hand replaced.
package statesql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Columns is the column list every script_state SELECT reads, mirrored by
// scanState so the scan order cannot drift from the query.
const Columns = `script_id, state, revision, run_id, updated_by, updated_at`

// decimal is the base a revision is written in.
const decimal = 10

// scanState reads one row in Columns order.
func scanState(sc interface{ Scan(...any) error }) (*script.State, error) {
	st := &script.State{}
	var value []byte
	if err := sc.Scan(&st.ScriptID, &value, &st.Revision, &st.RunID, &st.UpdatedBy, &st.UpdatedAt); err != nil {
		return nil, fmt.Errorf("scanning script state row: %w", err)
	}
	if err := json.Unmarshal(value, &st.Value); err != nil {
		return nil, fmt.Errorf("unmarshal script state: %w", err)
	}
	if st.Value == nil {
		st.Value = map[string]any{}
	}
	return st, nil
}

// Get returns the script's state, or the empty state at revision 0 for a
// script that has never saved any and never had it reset. The absent row IS
// revision 0: a run's compare-and-set against it is an insert.
func Get(ctx context.Context, db *sql.DB, scriptID string) (*script.State, error) {
	st, err := scanState(db.QueryRowContext(ctx,
		`SELECT `+Columns+` FROM script_state WHERE script_id = $1`, scriptID))
	if errors.Is(err, sql.ErrNoRows) {
		return script.EmptyState(scriptID), nil
	}
	if err != nil {
		return nil, fmt.Errorf("get script state: %w", err)
	}
	return st, nil
}

// Set replaces the state and moves the revision forward, recording the
// person who did it and the object it replaced, which Replaced reads. It
// is the owner's and the administrator's reset; a run never comes through
// here, because a run's write is predicated on the revision it read and belongs
// to the transaction that finishes the run. One that names the revision it
// began from is refused when a run or a person wrote another since (#3420).
func Set(ctx context.Context, db *sql.DB, scriptID string, value map[string]any, by string) (*script.State, error) {
	if err := script.ValidateState(value); err != nil {
		return nil, fmt.Errorf("set script state: %w", err)
	}
	encoded, err := json.Marshal(orEmpty(value))
	if err != nil {
		return nil, fmt.Errorf("marshal script state: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin set script state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := checkBase(ctx, tx, scriptID); err != nil {
		return nil, err
	}
	st, err := scanState(tx.QueryRowContext(ctx, `
		INSERT INTO script_state (script_id, state, revision, run_id, updated_by)
		VALUES ($1, $2, 1, '', $3)
		ON CONFLICT (script_id) DO UPDATE
		   SET replaced = script_state.state, replaced_revision = script_state.revision,
		       replaced_by = EXCLUDED.updated_by, replaced_at = NOW(),
		       state = EXCLUDED.state, revision = script_state.revision + 1,
		       run_id = '', updated_by = EXCLUDED.updated_by, updated_at = NOW()
		RETURNING `+Columns, scriptID, encoded, by))
	if err != nil {
		return nil, fmt.Errorf("set script state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit set script state: %w", err)
	}
	return st, nil
}

// checkBase refuses a change that began from another revision than the
// one stored, which it locks for the write that follows.
func checkBase(ctx context.Context, tx *sql.Tx, scriptID string) error {
	if _, based := basedon.Version(ctx); !based {
		return nil
	}
	// The script's row stands in for a state row that is not there yet.
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM scripts WHERE id = $1 FOR UPDATE`, scriptID); err != nil {
		return fmt.Errorf("lock script: %w", err)
	}
	st, err := scanState(tx.QueryRowContext(ctx, `SELECT `+Columns+` FROM script_state WHERE script_id = $1 FOR UPDATE`, scriptID))
	if errors.Is(err, sql.ErrNoRows) {
		st, err = script.EmptyState(scriptID), nil
	}
	if err != nil {
		return err
	}
	if err := basedon.Check(ctx, strconv.FormatInt(st.Revision, decimal), st.UpdatedBy, st.UpdatedAt); err != nil {
		return fmt.Errorf("the memory of the automation: %w", err)
	}
	return nil
}

// Replaced is the object the last change by hand replaced, with the
// revision it had, who replaced it and when; not found when nobody changed the
// state by hand.
func Replaced(ctx context.Context, db *sql.DB, scriptID string) (st *script.State, found bool, err error) {
	st = &script.State{ScriptID: scriptID}
	var value []byte
	err = db.QueryRowContext(ctx, `SELECT replaced, replaced_revision, replaced_by, replaced_at
		FROM script_state WHERE script_id = $1 AND replaced IS NOT NULL AND replaced_at IS NOT NULL`, scriptID).
		Scan(&value, &st.Revision, &st.UpdatedBy, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get replaced script state: %w", err)
	}
	if err := json.Unmarshal(value, &st.Value); err != nil {
		return nil, false, fmt.Errorf("unmarshal replaced script state: %w", err)
	}
	return st, true, nil
}

// RunWrite is what Finish needs to apply a run's staged state: which
// script, what the run read, and what it staged.
type RunWrite struct {
	ScriptID string
	RunID    string
	Read     int64
	Value    map[string]any
}

// WriteRun applies one run's state write inside the transaction that
// finishes the run, predicated on the revision the run read.
//
// It is one statement: an insert for a script whose state row does not exist
// yet (revision 0, the only case an insert can land), and otherwise an update
// guarded by the revision. A guard that fails updates nothing and returns no
// row, which is the conflict; the current row is then read to name the writer,
// so the run's failure says who moved the state rather than only that it
// moved.
func WriteRun(ctx context.Context, tx *sql.Tx, w RunWrite) (int64, error) {
	encoded, err := json.Marshal(orEmpty(w.Value))
	if err != nil {
		return 0, fmt.Errorf("marshal run state: %w", err)
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO script_state (script_id, state, revision, run_id, updated_by)
		VALUES ($1, $2, 1, $3, '')
		ON CONFLICT (script_id) DO UPDATE
		   SET state = EXCLUDED.state, revision = script_state.revision + 1,
		       run_id = EXCLUDED.run_id, updated_by = '', updated_at = NOW()
		 WHERE script_state.revision = $4
		RETURNING revision`,
		w.ScriptID, encoded, w.RunID, w.Read).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, stateConflict(ctx, tx, w)
	}
	if err != nil {
		return 0, fmt.Errorf("write run state: %w", err)
	}
	return revision, nil
}

// stateConflict reads the row that refused the write and renders the conflict
// naming its writer.
func stateConflict(ctx context.Context, tx *sql.Tx, w RunWrite) error {
	current, err := scanState(tx.QueryRowContext(ctx,
		`SELECT `+Columns+` FROM script_state WHERE script_id = $1`, w.ScriptID))
	if err != nil {
		return fmt.Errorf("reading the state that refused a run's write: %w", err)
	}
	return &script.StateConflictError{Read: w.Read, Current: current.Revision, WrittenBy: current.WrittenBy()}
}

// orEmpty stores nothing as {}, never null.
func orEmpty(v map[string]any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	return v
}
