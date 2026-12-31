package holding

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/waitson"
)

// What a change is recorded as.
const (
	ChangeTaken   = waitson.Taken
	ChangeHanded  = waitson.Handed
	ChangePutBack = "put_back"
)

// Change is one change of who has a request.
type Change struct {
	// What is taken, handed or put_back.
	What string `json:"what" example:"handed"`
	// Holder is who has it since, absent when it was put back.
	Holder string `json:"holder,omitempty" example:"dana@example.com"`
	// Note is what was written to the person it was handed to.
	Note string    `json:"note,omitempty" example:"You know this site better."`
	By   string    `json:"by" example:"sam@example.com"`
	At   time.Time `json:"at"`
}

// statements are the statements of this package for the requests of one kind.
type statements struct {
	states, held, change, history, remind, remindOnce, forget string
}

// statementsOf is the statements of a kind whose requests column names in the
// tables of this package. waits finds a row while the request $1 waits.
func statementsOf(column, waits string) statements {
	return statements{
		states: statesSQL(column), held: heldSQL(column), change: changeSQL(column, waits), history: historySQL(column),
		remind: remindSQL(column, waits), remindOnce: remindOnceSQL(column, waits), forget: forgetSQL(column),
	}
}

var byKind = map[string]statements{
	KindApproval: statementsOf("approval_id",
		"SELECT 1 FROM approval_requests WHERE id = $1 AND status = 'pending' AND (expires_at IS NULL OR expires_at > NOW())"),
	KindAccessRequest: statementsOf("access_request_id",
		"SELECT 1 FROM access_requests WHERE id = $1 AND status = 'pending' AND expires_at > NOW()"),
}

// errKind is a kind nobody takes.
var errKind = errors.New("no request of this kind is anybody's by hand")

// Store keeps the changes and the reminders.
type Store struct{ db *sql.DB }

// NewStore returns the store over db.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// statesSQL reads the last change of each request and when each person was
// reminded of it.
func statesSQL(column string) string {
	return `SELECT q.id, COALESCE(c.seq, 0), COALESCE(c.holder, ''), COALESCE(c.what, ''), COALESCE(c.changed_by, ''), COALESCE(c.changed_at, 'epoch'),
	  COALESCE((SELECT json_object_agg(m.person, m.reminded_at) FROM waiting_reminders m WHERE m.` + column + ` = q.id AND m.reminded_at IS NOT NULL), '{}')
	  FROM unnest($1::text[]) AS q(id)
	  LEFT JOIN LATERAL (SELECT * FROM waiting_holder_changes h WHERE h.` + column + ` = q.id ORDER BY h.seq DESC LIMIT 1) c ON TRUE`
}

// States is whose each request is, by its id. A request nobody changed and
// nobody was reminded of is not in it.
func (s *Store) States(ctx context.Context, kind string, ids []string) (map[string]State, error) {
	out := map[string]State{}
	q, ok := byKind[kind]
	if !ok || len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, q.states, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading who has a request: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id  string
			raw []byte
			st  State
		)
		if err := rows.Scan(&id, &st.Seq, &st.Holder, &st.Why, &st.By, &st.At, &raw); err != nil {
			return nil, fmt.Errorf("reading who has a request: %w", err)
		}
		if err := json.Unmarshal(raw, &st.Reminded); err != nil {
			return nil, fmt.Errorf("reading who was reminded: %w", err)
		}
		if st.Seq > 0 || len(st.Reminded) > 0 {
			out[id] = st
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who has a request: %w", err)
	}
	return out, nil
}

// heldSQL is the requests of a kind that are somebody's by their last change.
func heldSQL(column string) string {
	return `SELECT h.` + column + ` FROM waiting_holder_changes h
	 WHERE h.holder = $1 AND h.` + column + ` IS NOT NULL
	   AND NOT EXISTS (SELECT 1 FROM waiting_holder_changes n WHERE n.` + column + ` = h.` + column + ` AND n.seq > h.seq)`
}

// Held is the ids of the requests of kind that email took or was handed,
// answered ones among them.
func (s *Store) Held(ctx context.Context, kind, email string) ([]string, error) {
	q, ok := byKind[kind]
	if !ok || email == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, q.held, strings.ToLower(email))
	if err != nil {
		return nil, fmt.Errorf("reading what a person has: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading what a person has: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what a person has: %w", err)
	}
	return out, nil
}

// changeSQL records the change after the seq that was read. It writes nothing
// when somebody else's change has that number, or the request waits no more.
func changeSQL(column, waits string) string {
	return `INSERT INTO waiting_holder_changes (` + column + `, seq, what, holder, note, changed_by)
	SELECT $1, $2, $3, $4, $5, $6 WHERE EXISTS (` + waits + `)
	ON CONFLICT (` + column + `, seq) DO NOTHING`
}

// Change records c after the change with the number seq, and reports false when
// the request was changed or answered since that was read. Of two people who
// change it at once one gets true, whichever replica each asks.
func (s *Store) Change(ctx context.Context, kind, id string, seq int, c Change) (bool, error) {
	q, ok := byKind[kind]
	if !ok {
		return false, errKind
	}
	res, err := s.db.ExecContext(ctx, q.change, id, seq+1, c.What, strings.ToLower(c.Holder), c.Note, c.By)
	return one(res, err, "recording who has a request")
}

func historySQL(column string) string {
	return `SELECT h.what, h.holder, h.note, h.changed_by, h.changed_at FROM waiting_holder_changes h WHERE h.` + column + ` = $1 ORDER BY h.seq`
}

// History is every change of who has a request, the oldest first.
func (s *Store) History(ctx context.Context, kind, id string) ([]Change, error) {
	out := []Change{}
	q, ok := byKind[kind]
	if !ok {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, q.history, id)
	if err != nil {
		return nil, fmt.Errorf("reading who had a request: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c Change
		if err := rows.Scan(&c.What, &c.Holder, &c.Note, &c.By, &c.At); err != nil {
			return nil, fmt.Errorf("reading who had a request: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading who had a request: %w", err)
	}
	return out, nil
}

// remindSQL claims a reminder by hand: one that is written means nobody
// reminded the person of the request within the time. $4 is that time.
func remindSQL(column, waits string) string {
	return `INSERT INTO waiting_reminders AS m (` + column + `, person, reminded_at, reminded_by)
	SELECT $1, $2, NOW(), $3 WHERE EXISTS (` + waits + `)
	ON CONFLICT (` + column + `, person) DO UPDATE SET reminded_at = NOW(), reminded_by = EXCLUDED.reminded_by
	 WHERE m.reminded_at IS NULL OR m.reminded_at <= NOW() - make_interval(secs => $4)`
}

// Remind claims a reminder of person by hand, and reports false when they were
// reminded of the request within Every, or it waits no more.
func (s *Store) Remind(ctx context.Context, kind, id, person, by string) (bool, error) {
	q, ok := byKind[kind]
	if !ok {
		return false, errKind
	}
	res, err := s.db.ExecContext(ctx, q.remind, id, strings.ToLower(person), by, Every.Seconds())
	return one(res, err, "recording a reminder")
}

// remindOnceSQL claims the platform's own reminder, of which there is one for
// each request and person.
func remindOnceSQL(column, waits string) string {
	return `INSERT INTO waiting_reminders AS m (` + column + `, person, reminded_at, automatic_at)
	SELECT $1, $2, NOW(), NOW() WHERE EXISTS (` + waits + `)
	ON CONFLICT (` + column + `, person) DO UPDATE SET reminded_at = NOW(), reminded_by = '', automatic_at = NOW()
	 WHERE m.automatic_at IS NULL`
}

// RemindOnce claims the platform's reminder of person, and reports false when
// this or another replica claimed it before.
func (s *Store) RemindOnce(ctx context.Context, kind, id, person string) (bool, error) {
	q, ok := byKind[kind]
	if !ok {
		return false, errKind
	}
	res, err := s.db.ExecContext(ctx, q.remindOnce, id, strings.ToLower(person))
	return one(res, err, "recording a reminder")
}

func forgetSQL(column string) string {
	return `UPDATE waiting_reminders m SET reminded_at = NULL, reminded_by = '', automatic_at = CASE WHEN $3 THEN NULL ELSE m.automatic_at END WHERE m.` + column + ` = $1 AND m.person = $2`
}

// Forget gives a claimed reminder back that reached nobody, the platform's own
// when once is set.
func (s *Store) Forget(ctx context.Context, kind, id, person string, once bool) error {
	q, ok := byKind[kind]
	if !ok {
		return errKind
	}
	if _, err := s.db.ExecContext(ctx, q.forget, id, strings.ToLower(person), once); err != nil {
		return fmt.Errorf("forgetting a reminder that was not sent: %w", err)
	}
	return nil
}

// one reports whether a statement wrote its row.
func one(res sql.Result, err error, doing string) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("while %s: %w", doing, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("while %s: %w", doing, err)
	}
	return n > 0, nil
}
