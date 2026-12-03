package feedbackprompt

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Postgres is the store every replica shares: a session's calls in
// feedback_prompt_calls, and the prompts it was given in feedback_prompt_given.
// A row holds a call's tool, the hashes of its shape and subject, its call
// reference and whether it was refused or cut short; never an argument value.
type Postgres struct {
	db *sql.DB
}

// NewPostgres builds the store over the platform database.
func NewPostgres(db *sql.DB) *Postgres { return &Postgres{db: db} }

// recordSQL adds one call and reads the session's record as it stood before
// it, in one statement: the insert's row is not visible to the reads beside
// it, which see the record before the call.
const recordSQL = `WITH added AS (
	INSERT INTO feedback_prompt_calls (session_id, at, tool, shape, subject, ref, refused, truncated, in_history, counted)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
)
SELECT
	COALESCE((SELECT json_agg(h ORDER BY h.seq) FROM (
		SELECT seq, at, tool, shape, subject, ref, refused, truncated FROM feedback_prompt_calls
		WHERE session_id = $1 AND in_history ORDER BY seq DESC LIMIT $11) h), '[]'),
	(SELECT count(*) FROM feedback_prompt_calls WHERE session_id = $1 AND counted),
	COALESCE((SELECT json_agg(prompt) FROM feedback_prompt_given WHERE session_id = $1), '[]')`

// storedCall is a call as recordSQL returns it.
type storedCall struct {
	At        time.Time `json:"at"`
	Tool      string    `json:"tool"`
	Shape     string    `json:"shape"`
	Subject   string    `json:"subject"`
	Ref       string    `json:"ref"`
	Refused   bool      `json:"refused"`
	Truncated bool      `json:"truncated"`
}

// record adds e to the session's record and returns the record before it.
func (p *Postgres) record(ctx context.Context, id string, e entry) (session, error) {
	c := e.call
	var calls, given []byte
	var refusals int
	if err := p.db.QueryRowContext(ctx, recordSQL, id, c.at, c.tool, c.shape, c.subject, c.ref, c.refused, c.truncated,
		e.history, e.counted, historyLen-1).Scan(&calls, &refusals, &given); err != nil {
		return session{}, fmt.Errorf("recording a call for feedback prompts: %w", err)
	}
	var rows []storedCall
	var prompts []string
	if err := json.Unmarshal(calls, &rows); err != nil {
		return session{}, fmt.Errorf("reading a session's calls: %w", err)
	}
	if err := json.Unmarshal(given, &prompts); err != nil {
		return session{}, fmt.Errorf("reading a session's prompts: %w", err)
	}
	st := session{refusals: refusals, calls: make([]call, 0, len(rows)), fired: make(map[string]bool, len(prompts))}
	for _, r := range rows {
		st.calls = append(st.calls, call{at: r.At, tool: r.Tool, shape: r.Shape, subject: r.Subject, ref: r.Ref, refused: r.Refused, truncated: r.Truncated})
	}
	for _, k := range prompts {
		st.fired[k] = true
	}
	return st, nil
}

// giveSQL records a prompt given once per session; a second replica giving
// the same prompt inserts nothing.
const giveSQL = `INSERT INTO feedback_prompt_given (session_id, prompt, given_at) VALUES ($1, $2, NOW())
	ON CONFLICT (session_id, prompt) DO NOTHING`

// give records the prompt key for the session, false when it already was.
func (p *Postgres) give(ctx context.Context, id, key string) (bool, error) {
	res, err := p.db.ExecContext(ctx, giveSQL, id, key)
	if err != nil {
		return false, fmt.Errorf("recording a feedback prompt: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("recording a feedback prompt: %w", err)
	}
	return n == 1, nil
}

// RecordRetention is how long a session's record is kept. Patterns read the
// last ten minutes; a session idle longer than a day starts again.
const RecordRetention = 24 * time.Hour

// The sweep's deletes, of calls and of prompts older than the cutoff.
const (
	sweepCallsSQL = `DELETE FROM feedback_prompt_calls WHERE at < $1`
	sweepGivenSQL = `DELETE FROM feedback_prompt_given WHERE given_at < $1`
)

// Sweep deletes the calls and prompts recorded before the cutoff, reporting
// how many rows it removed.
func (p *Postgres) Sweep(ctx context.Context, before time.Time) (int64, error) {
	calls, err := p.db.ExecContext(ctx, sweepCallsSQL, before)
	if err != nil {
		return 0, fmt.Errorf("sweeping feedback prompt calls: %w", err)
	}
	given, err := p.db.ExecContext(ctx, sweepGivenSQL, before)
	if err != nil {
		return 0, fmt.Errorf("sweeping feedback prompts given: %w", err)
	}
	c, _ := calls.RowsAffected()
	g, _ := given.RowsAffected()
	return c + g, nil
}
