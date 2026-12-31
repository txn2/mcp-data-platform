package platformfeedback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/nojit"
)

// Statuses a post moves through.
const (
	StatusOpen     = "open"
	StatusPlanned  = "planned"
	StatusDone     = "done"
	StatusDeclined = "declined"
)

// validStatus reports a status a post may be set to.
func validStatus(s string) bool {
	return s == StatusOpen || s == StatusPlanned || s == StatusDone || s == StatusDeclined
}

// ErrNotFound is a post that does not exist.
var ErrNotFound = errors.New("platform feedback post not found")

// Report is one report of a post: who and in which session, and the calls it
// names.
type Report struct {
	Persona    string    `json:"persona"`
	UserID     string    `json:"-"`
	SessionID  string    `json:"-"`
	Calls      []string  `json:"calls"`
	ReportedAt time.Time `json:"reported_at"`
}

// Item is one post as the list shows it.
type Item struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	TryingTo   string `json:"trying_to"`
	BlockedBy  string `json:"blocked_by"`
	Tool       string `json:"tool"`
	Suggestion string `json:"suggestion"`
	Improvement
	Status string `json:"status"`
	// StatusRelease is the release a post marked done shipped in, and
	// StatusReason why a declined one was declined.
	StatusRelease string `json:"status_release,omitempty"`
	StatusReason  string `json:"status_reason,omitempty"`
	// StatusChangedBy and StatusChangedAt are who last set the status and
	// when (#3109); empty on a post nobody has moved.
	StatusChangedBy string     `json:"status_changed_by,omitempty"`
	StatusChangedAt *time.Time `json:"status_changed_at,omitempty"`
	ReportCount     int        `json:"report_count"`
	// Personas and Sessions are how many distinct personas and sessions
	// reported the post (#2885): how widely it is wanted.
	Personas       int       `json:"personas"`
	Sessions       int       `json:"sessions"`
	CreatedAt      time.Time `json:"created_at"`
	LastReportedAt time.Time `json:"last_reported_at"`
}

// candidate is a post a new one of its kind may repeat: its words, embedding,
// status and what closing it said.
type candidate struct {
	id, text, status, release, reason string
	embedding                         []float32
}

// pgStore is the Postgres store.
type pgStore struct{ db *sql.DB }

// candidatesLimit bounds how many posts a new one is compared against.
const candidatesLimit = 500

// candidates is the posts of a kind a new post may repeat, newest report
// first: open and planned ones it is folded onto, done and declined ones it
// is refused with.
func (s pgStore) candidates(ctx context.Context, kind string) ([]candidate, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id,
		       CASE WHEN kind = 'improvement' THEN observed || E'\n' || proposal || E'\n' || tool
		            ELSE trying_to || E'\n' || blocked_by || E'\n' || tool END,
		       status, status_release, status_reason, embedding
		  FROM platform_feedback WHERE kind = $1
		 ORDER BY last_reported_at DESC LIMIT $2`, kind, candidatesLimit)
	if err != nil {
		return nil, fmt.Errorf("reading platform feedback: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []candidate
	for rows.Next() {
		var (
			c   candidate
			emb pq.Float32Array
		)
		if err := rows.Scan(&c.id, &c.text, &c.status, &c.release, &c.reason, &emb); err != nil {
			return nil, fmt.Errorf("scanning platform feedback: %w", err)
		}
		c.embedding = emb
		out = append(out, c)
	}
	return out, rows.Err() //nolint:wrapcheck // iteration error of the read above
}

func (s pgStore) create(ctx context.Context, id string, p Post, emb []float32, r Report) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning platform feedback write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var embArg any
	if len(emb) > 0 {
		embArg = pq.Float32Array(emb)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO platform_feedback (id, trying_to, blocked_by, tool, suggestion, embedding,
		                               kind, observed, proposal, benefit, benefit_kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, p.TryingTo, p.BlockedBy, p.Tool, p.Suggestion, embArg,
		p.Kind, p.Observed, p.Proposal, p.Benefit, p.BenefitKind); err != nil {
		return fmt.Errorf("storing platform feedback: %w", err)
	}
	if err := insertReport(ctx, tx, id, r); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing platform feedback: %w", err)
	}
	return nil
}

func (s pgStore) addReport(ctx context.Context, id string, r Report) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("beginning platform feedback report: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var count int
	if err := tx.QueryRowContext(ctx, `
		UPDATE platform_feedback SET report_count = report_count + 1, last_reported_at = NOW()
		 WHERE id = $1 RETURNING report_count`, id).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting a platform feedback report: %w", err)
	}
	if err := insertReport(ctx, tx, id, r); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing platform feedback report: %w", err)
	}
	return count, nil
}

func insertReport(ctx context.Context, tx *sql.Tx, id string, r Report) error {
	calls := r.Calls
	if calls == nil {
		calls = []string{}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO platform_feedback_reports (feedback_id, persona, user_id, session_id, calls)
		VALUES ($1, $2, $3, $4, $5)`, id, r.Persona, r.UserID, r.SessionID, pq.StringArray(calls)); err != nil {
		return fmt.Errorf("storing a platform feedback report: %w", err)
	}
	return nil
}

// reportsSince counts reports by a session or a persona since a moment.
func (s pgStore) reportsSince(ctx context.Context, session, persona string, since time.Time) (bySession, byPersona int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE session_id = $1 AND $1 <> ''),
		       COUNT(*) FILTER (WHERE persona = $2 AND reported_at >= $3)
		  FROM platform_feedback_reports
		 WHERE (session_id = $1 AND $1 <> '') OR (persona = $2 AND reported_at >= $3)`,
		session, persona, since).Scan(&bySession, &byPersona)
	if err != nil {
		return 0, 0, fmt.Errorf("counting platform feedback reports: %w", err)
	}
	return bySession, byPersona, nil
}

func (s pgStore) refusal(ctx context.Context, reason, persona string) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO platform_feedback_refusals (reason, persona) VALUES ($1, $2)`, reason, persona); err != nil {
		return fmt.Errorf("recording a platform feedback refusal: %w", err)
	}
	return nil
}

// The list's page size: the default, and the most a page may ask for.
const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// ListFilter narrows the list.
type ListFilter struct {
	// Kind is blocked or improvement; empty is both.
	Kind   string
	Status string
	Tool   string
	Query  string
	// DeliveryFailed is the posts with a delivery that has not been made.
	DeliveryFailed bool
	// Rank orders by how wanted a post is (reports, then distinct personas,
	// then sessions, then the benefit it claims) instead of by its newest
	// report (#2885).
	Rank   bool
	Limit  int
	Offset int
}

// itemColumns is what a list row and a single read select, over
// platform_feedback f with its per-post report counts r.
const itemColumns = `f.id, f.kind, f.trying_to, f.blocked_by, f.tool, f.suggestion, f.observed, f.proposal, f.benefit,
		       f.benefit_kind, f.status, f.status_release, f.status_reason, f.report_count,
		       COALESCE(r.personas, 0), COALESCE(r.sessions, 0), f.created_at, f.last_reported_at,
		       f.status_changed_by, f.status_changed_at`

// reportCounts joins each post's distinct personas and sessions.
const reportCounts = `LEFT JOIN (SELECT feedback_id, COUNT(DISTINCT persona) AS personas,
		                         COUNT(DISTINCT NULLIF(session_id, '')) AS sessions
		                    FROM platform_feedback_reports GROUP BY feedback_id) r ON r.feedback_id = f.id`

// rowScanner is a *sql.Row or *sql.Rows.
type rowScanner interface{ Scan(dest ...any) error }

// scanItem reads itemColumns, then any extra destinations.
func scanItem(row rowScanner, it *Item, extra ...any) error {
	dest := append([]any{
		&it.ID, &it.Kind, &it.TryingTo, &it.BlockedBy, &it.Tool, &it.Suggestion, &it.Observed,
		&it.Proposal, &it.Benefit, &it.BenefitKind, &it.Status, &it.StatusRelease, &it.StatusReason, &it.ReportCount,
		&it.Personas, &it.Sessions, &it.CreatedAt, &it.LastReportedAt, &it.StatusChangedBy, &it.StatusChangedAt,
	}, extra...)
	return row.Scan(dest...)
}

// listOrder is the list's order: the newest report first, or by how wanted a
// post is, the benefit kind ranked as benefitKinds lists them.
func listOrder(rank bool) string {
	if !rank {
		return "f.last_reported_at DESC"
	}
	return `f.report_count DESC, COALESCE(r.personas, 0) DESC, COALESCE(r.sessions, 0) DESC,
		 CASE f.benefit_kind WHEN 'possible' THEN 0 WHEN 'fewer_steps' THEN 1 WHEN 'fewer_calls' THEN 2
		      WHEN 'fewer_tokens' THEN 3 ELSE 4 END, f.last_reported_at DESC`
}

// failedDeliveries is the post of each delivery that failed and has not been
// made since, one row a delivery.
const failedDeliveries = `SELECT split_part(n.payload -> 'document' ->> 'key', ':', 2)
		  FROM notifications n
		 WHERE n.status = 'failed' AND n.payload -> 'document' ->> 'key' LIKE 'platform_feedback:%'
		   AND NOT EXISTS (SELECT 1 FROM notifications s
		                    WHERE s.status = 'sent' AND s.channel IS NOT DISTINCT FROM n.channel
		                      AND s.recipient = n.recipient AND s.id > n.id
		                      AND s.payload -> 'document' ->> 'key' LIKE 'platform_feedback:%'
		                      AND split_part(s.payload -> 'document' ->> 'key', ':', 2) =
		                          split_part(n.payload -> 'document' ->> 'key', ':', 2))`

// listQuery is the list statement in one of its two orders.
func listQuery(rank bool) string {
	return `
		SELECT ` + itemColumns + `, COUNT(*) OVER ()
		  FROM platform_feedback f ` + reportCounts + `
		 WHERE ($1 = '' OR f.status = $1) AND ($2 = '' OR f.tool = $2) AND ($6 = '' OR f.kind = $6)
		   AND (NOT $7::boolean OR f.id IN (` + failedDeliveries + `))
		   AND ($3 = '' OR f.trying_to ILIKE $3 OR f.blocked_by ILIKE $3 OR f.suggestion ILIKE $3
		        OR f.observed ILIKE $3 OR f.proposal ILIKE $3 OR f.benefit ILIKE $3)
		 ORDER BY ` + listOrder(rank) + `
		 LIMIT $4 OFFSET $5`
}

func (s pgStore) list(ctx context.Context, f ListFilter) ([]Item, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > maxListLimit {
		limit = defaultListLimit
	}
	like := ""
	if f.Query != "" {
		like = "%" + f.Query + "%"
	}
	rows, err := s.db.QueryContext(ctx, listQuery(f.Rank), f.Status, f.Tool, like, limit, max(f.Offset, 0), f.Kind, f.DeliveryFailed)
	if err != nil {
		return nil, 0, fmt.Errorf("listing platform feedback: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, total := []Item{}, 0
	for rows.Next() {
		var it Item
		if err := scanItem(rows, &it, &total); err != nil {
			return nil, 0, fmt.Errorf("scanning platform feedback: %w", err)
		}
		out = append(out, it)
	}
	return out, total, rows.Err() //nolint:wrapcheck // iteration error of the read above
}

func (s pgStore) get(ctx context.Context, id string) (Item, error) {
	var it Item
	err := scanItem(s.db.QueryRowContext(ctx, `
		SELECT `+itemColumns+` FROM platform_feedback f `+reportCounts+` WHERE f.id = $1`, id), &it)
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	if err != nil {
		return it, fmt.Errorf("reading platform feedback: %w", err)
	}
	return it, nil
}

// reportsLimit bounds the reports a post's page lists.
const reportsLimit = 100

func (s pgStore) reports(ctx context.Context, id string) ([]Report, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT persona, calls, reported_at FROM platform_feedback_reports
		 WHERE feedback_id = $1 ORDER BY reported_at DESC LIMIT $2`, id, reportsLimit)
	if err != nil {
		return nil, fmt.Errorf("reading platform feedback reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Report{}
	for rows.Next() {
		var (
			r     Report
			calls pq.StringArray
		)
		if err := rows.Scan(&r.Persona, &calls, &r.ReportedAt); err != nil {
			return nil, fmt.Errorf("scanning a platform feedback report: %w", err)
		}
		r.Calls = []string(calls)
		if r.Calls == nil {
			r.Calls = []string{}
		}
		out = append(out, r)
	}
	return out, rows.Err() //nolint:wrapcheck // iteration error of the read above
}

func (s pgStore) setStatus(ctx context.Context, id string, ch StatusChange, by string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE platform_feedback SET status = $2, status_changed_by = $3, status_changed_at = NOW(),
		       status_release = $4, status_reason = $5
		 WHERE id = $1`, id, ch.Status, by, ch.Release, ch.Reason)
	if err != nil {
		return fmt.Errorf("setting a platform feedback status: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delivery is a post's send to one channel, as the notification queue holds
// it.
type Delivery struct {
	Channel   string     `json:"channel"`
	Status    string     `json:"status"`
	Attempts  int        `json:"attempts"`
	LastError string     `json:"last_error,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
}

func (s pgStore) deliveries(ctx context.Context, key string) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(channel, ''), status, attempts, last_error, sent_at
		  FROM notifications
		 WHERE payload -> 'document' ->> 'key' = $1 OR payload -> 'document' ->> 'key' LIKE $1 || ':resend:%'
		 ORDER BY created_at`, key)
	if err != nil {
		return nil, fmt.Errorf("reading platform feedback deliveries: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.Channel, &d.Status, &d.Attempts, &d.LastError, &d.SentAt); err != nil {
			return nil, fmt.Errorf("scanning a platform feedback delivery: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err() //nolint:wrapcheck // iteration error of the read above
}

// Stats are the list page's counts.
type Stats struct {
	Open             int `json:"open"`
	ImprovementsOpen int `json:"improvements_open"`
	ReportsThisWeek  int `json:"reports_this_week"`
	RefusedThisWeek  int `json:"refused_this_week"`
	// DeliveryFailures is the deliveries that failed and have not been made
	// since; BlockedFailed and ImprovementsFailed are the posts they are of.
	DeliveryFailures   int `json:"delivery_failures"`
	BlockedFailed      int `json:"blocked_failed"`
	ImprovementsFailed int `json:"improvements_failed"`
	// PromptsThisWeek is how many tool results told an agent to post platform
	// feedback this week (#2885).
	PromptsThisWeek int `json:"prompts_this_week"`
}

func (s pgStore) stats(ctx context.Context, since time.Time) (Stats, error) {
	var st Stats
	err := nojit.Row(ctx, s.db, []any{
		&st.Open, &st.ImprovementsOpen, &st.ReportsThisWeek, &st.RefusedThisWeek,
		&st.DeliveryFailures, &st.BlockedFailed, &st.ImprovementsFailed, &st.PromptsThisWeek,
	}, `WITH failed(id) AS (`+failedDeliveries+`)
		SELECT (SELECT COUNT(*) FROM platform_feedback WHERE status = 'open' AND kind = 'blocked'),
		       (SELECT COUNT(*) FROM platform_feedback WHERE status = 'open' AND kind = 'improvement'),
		       (SELECT COUNT(*) FROM platform_feedback_reports WHERE reported_at >= $1),
		       (SELECT COUNT(*) FROM platform_feedback_refusals WHERE refused_at >= $1),
		       (SELECT COUNT(*) FROM failed WHERE id IN (SELECT id FROM platform_feedback)),
		       (SELECT COUNT(*) FROM platform_feedback WHERE kind = 'blocked' AND id IN (SELECT id FROM failed)),
		       (SELECT COUNT(*) FROM platform_feedback WHERE kind = 'improvement' AND id IN (SELECT id FROM failed)),
		       (SELECT COUNT(*) FROM audit_logs
		         WHERE timestamp >= $1 AND feedback_prompt IS NOT NULL AND feedback_prompt <> $2)`,
		since, promptQueryCorrected)
	if err != nil {
		return st, fmt.Errorf("counting platform feedback: %w", err)
	}
	return st, nil
}

// Facets is what a kind's list is narrowed by: how many posts have each
// status, and every tool a post names (#2923).
type Facets struct {
	Open     int      `json:"open"`
	Planned  int      `json:"planned"`
	Done     int      `json:"done"`
	Declined int      `json:"declined"`
	Tools    []string `json:"tools"`
}

func (s pgStore) facets(ctx context.Context, kind string) (Facets, error) {
	f := Facets{Tools: []string{}}
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE status = 'open'), COUNT(*) FILTER (WHERE status = 'planned'),
		       COUNT(*) FILTER (WHERE status = 'done'), COUNT(*) FILTER (WHERE status = 'declined'),
		       COALESCE(array_agg(DISTINCT tool) FILTER (WHERE tool <> ''), '{}')
		  FROM platform_feedback WHERE $1 = '' OR kind = $1`, kind).
		Scan(&f.Open, &f.Planned, &f.Done, &f.Declined, (*pq.StringArray)(&f.Tools))
	if err != nil {
		return f, fmt.Errorf("counting platform feedback by status: %w", err)
	}
	return f, nil
}
