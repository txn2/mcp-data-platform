package settingfacts

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// Queue is what waits for somebody, the oldest first.
type Queue struct {
	Waiting int        `json:"waiting" example:"7"`
	Oldest  *time.Time `json:"oldest_at,omitempty"`
	// First are the 3 that have waited the longest.
	First []Waiting `json:"first"`
}

// Waiting is one thing that waits.
type Waiting struct {
	ID   string    `json:"id" example:"apr_0f3c9d2e"`
	Name string    `json:"name" example:"Change prices in the web shop"`
	At   time.Time `json:"at"`
	// By is who asked, and From the automation it comes from.
	By   string `json:"by,omitempty" example:"dana@example.com"`
	From string `json:"from,omitempty" example:"Daily price update"`
	// Kind is an approval's purpose, or how a suggestion came to be.
	Kind    string `json:"kind,omitempty" example:"call"`
	Version int    `json:"version,omitempty" example:"4"`
}

const first = 3

// Approvals is the requests for approval that wait.
func (f Facts) Approvals(ctx context.Context) (Queue, error) {
	out := Queue{}
	var oldest sql.NullTime
	if err := f.one(ctx, "the approvals that wait", `
		SELECT COUNT(*), MIN(created_at) FROM approval_requests WHERE status = 'pending'`, nil, &out.Waiting, &oldest); err != nil {
		return Queue{}, err
	}
	out.Oldest = timeOf(oldest)
	var err error
	out.First, err = each(ctx, f.on("the approvals that wait"), `
		SELECT r.id, COALESCE(NULLIF(split_part(r.call_rendering, E'\n', 1), ''), NULLIF(a.name, ''), NULLIF(si.name, ''), NULLIF(r.file->>'name', ''),
		                      NULLIF(s.display_name, ''), s.name, r.call_operation, ''),
		       r.created_at, COALESCE(r.requester_email, ''),
		       CASE WHEN r.run_id <> '' THEN COALESCE(NULLIF(rs.display_name, ''), rs.name, '') ELSE '' END,
		       r.purpose, COALESCE(r.version, 0)
		  FROM approval_requests r
		  LEFT JOIN scripts s ON s.id = r.script_id
		  LEFT JOIN site_releases rel ON rel.id = r.site_release_id
		  LEFT JOIN sites si ON si.id = COALESCE(r.site_id, rel.site_id)
		  LEFT JOIN applications a ON a.id = r.application_id
		  LEFT JOIN script_runs ru ON ru.id = r.run_id
		  LEFT JOIN scripts rs ON rs.id = ru.script_id
		 WHERE r.status = 'pending' ORDER BY r.created_at, r.id LIMIT $1`, func(r *sql.Rows, w *Waiting) error {
		return r.Scan(&w.ID, &w.Name, &w.At, &w.By, &w.From, &w.Kind, &w.Version)
	}, first)
	return out, err
}

// AccessRequests is how many requests for access wait, over every item.
func (f Facts) AccessRequests(ctx context.Context) (int, error) {
	var n int
	err := f.one(ctx, "the requests for access that wait",
		`SELECT COUNT(*) FROM access_requests WHERE status = 'pending' AND expires_at > $1`, []any{f.now()}, &n)
	return n, err
}

// SignedOut is a connection its service signed out and nobody has signed in
// again.
type SignedOut struct {
	Kind string `json:"kind" example:"api"`
	Name string `json:"name" example:"crm"`
	// Description is the connection's own.
	Description string    `json:"description,omitempty"`
	At          time.Time `json:"at"`
	// SignedInBy is who had signed it in, empty for one that signs in with a
	// key of the platform.
	SignedInBy string `json:"signed_in_by,omitempty" example:"dana@example.com"`
	// OthersTold is when the people of this alert were told.
	OthersTold *time.Time `json:"others_told_at,omitempty"`
}

// SignedOut lists the connections that are signed out now, the newest first.
func (f Facts) SignedOut(ctx context.Context) ([]SignedOut, error) {
	return each(ctx, f.on("the connections that are signed out"), `
		SELECT connection_kind, connection_name, COALESCE(description, ''), revoked_at, COALESCE(authorized_by, ''), escalated_at
		  FROM connection_auth_alerts ORDER BY revoked_at DESC, connection_kind, connection_name`,
		func(r *sql.Rows, c *SignedOut) error {
			var told sql.NullTime
			if err := r.Scan(&c.Kind, &c.Name, &c.Description, &c.At, &c.SignedInBy, &told); err != nil {
				return fmt.Errorf("a connection: %w", err)
			}
			c.OthersTold = timeOf(told)
			return nil
		})
}

// Failures is the failed runs of the last 7 days that nobody started by hand.
type Failures struct {
	Runs        int                 `json:"runs" example:"9"`
	Automations []FailingAutomation `json:"automations"`
}

// FailingAutomation is one automation whose runs failed.
type FailingAutomation struct {
	ID     string    `json:"id"`
	Name   string    `json:"name" example:"Daily sales report"`
	Runs   int       `json:"runs" example:"6"`
	LastAt time.Time `json:"last_at"`
}

// Failures counts the failed runs the alert is about: those a schedule, an
// event, new data or a project started, or that went on from one of them.
func (f Facts) Failures(ctx context.Context) (Failures, error) {
	list, err := each(ctx, f.on("the failed runs"), `
		SELECT r.script_id::text, COALESCE(NULLIF(s.display_name, ''), s.name, ''), COUNT(*), MAX(COALESCE(r.finished_at, r.created_at))
		  FROM script_runs r LEFT JOIN scripts s ON s.id = r.script_id
		 WHERE r.status = 'failed' AND (r.trigger_kind IN ('schedule', 'event', 'data', 'project') OR COALESCE(r.continues_run_id, '') <> '')
		   AND COALESCE(r.finished_at, r.created_at) >= $1
		 GROUP BY 1, 2 ORDER BY 4 DESC, 1`, func(r *sql.Rows, a *FailingAutomation) error {
		return r.Scan(&a.ID, &a.Name, &a.Runs, &a.LastAt)
	}, f.now().Add(-week))
	out := Failures{Automations: list}
	for _, a := range list {
		out.Runs += a.Runs
	}
	return out, err
}

// Posts is what people wrote to General feedback in the last 30 days.
type Posts struct {
	Posts      int `json:"posts" example:"8"`
	Unanswered int `json:"unanswered" example:"3"`
	// Newest is the newest one without an answer.
	Newest *Post `json:"newest_unanswered,omitempty"`
}

// Post is one of them.
type Post struct {
	ID   string    `json:"id"`
	Text string    `json:"text" example:"The store list is missing two stores"`
	By   string    `json:"by" example:"dana@example.com"`
	At   time.Time `json:"at"`
}

// Posts counts the posts. One is without an answer while its status was never
// changed and nobody but its writer has written in it.
func (f Facts) Posts(ctx context.Context) (Posts, error) {
	type post struct {
		Post
		open bool
	}
	all, err := each(ctx, f.on("the posts of General feedback"), `
		SELECT t.id, COALESCE(NULLIF(t.title, ''), (SELECT LEFT(e.body, 300) FROM portal_thread_events e
		         WHERE e.thread_id = t.id AND e.deleted_at IS NULL AND e.body <> '' ORDER BY e.created_at, e.id LIMIT 1), ''),
		       COALESCE(t.author_email, ''), t.created_at,
		       t.status = 'open' AND NOT EXISTS (SELECT 1 FROM portal_thread_events e
		         WHERE e.thread_id = t.id AND e.deleted_at IS NULL AND LOWER(COALESCE(e.author_email, '')) <> LOWER(COALESCE(t.author_email, '')))
		  FROM portal_threads t
		 WHERE t.target_type = 'standalone' AND t.deleted_at IS NULL AND t.created_at >= $1
		 ORDER BY t.created_at DESC, t.id`, func(r *sql.Rows, p *post) error {
		return r.Scan(&p.ID, &p.Text, &p.By, &p.At, &p.open)
	}, f.now().Add(-month))
	if err != nil {
		return Posts{}, err
	}
	out := Posts{Posts: len(all)}
	for i := range all {
		if !all[i].open {
			continue
		}
		out.Unanswered++
		if out.Newest == nil {
			out.Newest = &all[i].Post
		}
	}
	return out, nil
}

// Reports is what agents reported in the last 7 days.
type Reports struct {
	Reports int `json:"reports" example:"33"`
	Blocked int `json:"blocked" example:"20"`
	Ideas   int `json:"ideas" example:"13"`
	// Refused are those over a limit, or refused for what they held.
	Refused int `json:"refused" example:"4"`
	// Yesterday is each persona's reports of the day before today in UTC, the
	// most first.
	Yesterday []PersonaReports `json:"yesterday"`
}

// PersonaReports is one persona's reports of a day.
type PersonaReports struct {
	Persona string `json:"persona" example:"analyst"`
	Reports int    `json:"reports" example:"4"`
}

// Reports counts them.
func (f Facts) Reports(ctx context.Context) (Reports, error) {
	out := Reports{}
	since := f.now().Add(-week)
	err := f.one(ctx, "the reports of agents", `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE p.kind = 'blocked'), COUNT(*) FILTER (WHERE p.kind <> 'blocked'),
		       (SELECT COUNT(*) FROM platform_feedback_refusals WHERE refused_at >= $1)
		  FROM platform_feedback_reports r JOIN platform_feedback p ON p.id = r.feedback_id WHERE r.reported_at >= $1`,
		[]any{since}, &out.Reports, &out.Blocked, &out.Ideas, &out.Refused)
	if err != nil {
		return Reports{}, err
	}
	today := f.now().Truncate(24 * time.Hour)
	out.Yesterday, err = each(ctx, f.on("the reports of yesterday"), `
		SELECT persona, COUNT(*) FROM platform_feedback_reports WHERE reported_at >= $1 AND reported_at < $2
		 GROUP BY persona ORDER BY 2 DESC, 1`, func(r *sql.Rows, p *PersonaReports) error { return r.Scan(&p.Persona, &p.Reports) },
		today.AddDate(0, 0, -1), today)
	return out, err
}

// Catalogs is which API catalogs are checked for changes.
type Catalogs struct {
	Total   int              `json:"total" example:"6"`
	Checked []CheckedCatalog `json:"checked"`
}

// CheckedCatalog is one that is checked by itself.
type CheckedCatalog struct {
	ID   string `json:"id"`
	Name string `json:"name" example:"Shop API"`
	// EverySeconds is how often; the shortest when its documents differ.
	EverySeconds int        `json:"every_seconds" example:"86400"`
	LastChecked  *time.Time `json:"last_checked_at,omitempty"`
	LastChanged  *time.Time `json:"last_changed_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
}

// Catalogs reads them.
func (f Facts) Catalogs(ctx context.Context) (Catalogs, error) {
	out := Catalogs{}
	if err := f.one(ctx, "the API catalogs", `SELECT COUNT(*) FROM api_catalogs`, nil, &out.Total); err != nil {
		return Catalogs{}, err
	}
	var err error
	out.Checked, err = each(ctx, f.on("the API catalogs that are checked"), `
		SELECT c.id, COALESCE(NULLIF(c.display_name, ''), c.name), MIN(w.refresh_interval_seconds), MAX(w.last_checked_at),
		       (SELECT MAX(h.created_at) FROM api_catalog_spec_changes h WHERE h.catalog_id = c.id), COALESCE(MAX(w.last_error), '')
		  FROM api_catalogs c JOIN api_catalog_spec_watch w ON w.catalog_id = c.id AND w.refresh_interval_seconds > 0
		 GROUP BY c.id, c.display_name, c.name ORDER BY 2, 1`, func(r *sql.Rows, c *CheckedCatalog) error {
		var checked, changed sql.NullTime
		if err := r.Scan(&c.ID, &c.Name, &c.EverySeconds, &checked, &changed, &c.LastError); err != nil {
			return fmt.Errorf("a catalog: %w", err)
		}
		c.LastChecked, c.LastChanged = timeOf(checked), timeOf(changed)
		return nil
	})
	return out, err
}

// Insights lists what agents and people suggested as knowledge.
type Insights interface {
	List(ctx context.Context, filter knowledge.InsightFilter) ([]knowledge.Insight, int, error)
}

// Knowledge is the suggestions that wait for a review, as the review queue
// lists them.
func (Facts) Knowledge(ctx context.Context, store Insights) (Queue, error) {
	found, total, err := store.List(ctx, knowledge.InsightFilter{Status: knowledge.StatusPending, OrderCreatedAsc: true, Limit: first})
	if err != nil {
		return Queue{}, fmt.Errorf("reading the suggestions that wait: %w", err)
	}
	out := Queue{Waiting: total, First: []Waiting{}}
	for _, i := range found {
		out.First = append(out.First, Waiting{ID: i.ID, Name: i.InsightText, At: i.CreatedAt.UTC(), By: i.CapturedBy, Kind: i.Source})
	}
	if len(out.First) > 0 {
		out.Oldest = &out.First[0].At
	}
	return out, nil
}
