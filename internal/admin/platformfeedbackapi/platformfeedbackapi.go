// Package platformfeedbackapi serves the pages of Platform feedback: what
// blocked agents (#3498), what they propose (#3499), how often they are asked
// (#3500) and one post (#3501).
//
// Who may ask: every route is behind the administrators' sign-in. A post never
// says whose agent wrote it: its reports name a persona only.
package platformfeedbackapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const what = "Platform feedback"

// Config is what the routes read.
type Config struct {
	// DB is nil on a server without a database, where nothing is recorded and
	// only the empty answers are given.
	DB *sql.DB
	// Enabled is whether agents may post, and Channels where posts are sent.
	Settings func(ctx context.Context) platformfeedback.Settings
	// PersonaTitle names a persona for a person.
	PersonaTitle func(name string) string
	Trail        adminchange.Trail
	Admin        func(*http.Request) string
	// Version is the release this server runs.
	Version string
}

// Post is a post as the lists show it.
type Post struct {
	platformfeedback.Item
	// PersonaNames are the personas whose agents reported it.
	PersonaNames []string `json:"persona_names" example:"analyst"`
	// Delivery is what became of its sends to channels and people: failed when
	// one was not made, waiting, sent, or none when it was sent nowhere.
	Delivery string `json:"delivery" example:"sent" enums:"failed,waiting,sent,none"`
	// Task is the id of the task made from it: GET /portal/work/{task}.
	Task string `json:"task,omitempty" example:"kp_01"`
}

// Posts is a page of posts.
type Posts struct {
	Items []Post `json:"items"`
	listquery.Counts
	// Recorded is false on a server without a database: agents cannot report.
	Recorded bool `json:"recorded"`
}

// latestSends, a condition and newestFirst are the last state of each send of a
// post: a send that failed and was made since is made. A message that is only
// in somebody's Inbox was not sent anywhere.
const (
	latestSends = `SELECT DISTINCT ON (split_part(payload -> 'document' ->> 'key', ':', 2), COALESCE(channel, ''), recipient)
	split_part(payload -> 'document' ->> 'key', ':', 2) AS post, COALESCE(channel, '') AS channel, recipient, status, attempts, last_error, sent_at, created_at
	FROM notifications WHERE payload -> 'document' ->> 'key' LIKE 'platform_feedback:%' AND `
	newestFirst = `
	ORDER BY split_part(payload -> 'document' ->> 'key', ':', 2), COALESCE(channel, ''), recipient, id DESC`
)

const from = `platform_feedback f
	LEFT JOIN (SELECT feedback_id, COUNT(DISTINCT NULLIF(session_id, '')) AS sessions, array_agg(DISTINCT p.name) FILTER (WHERE p.name <> '') AS names
	             FROM platform_feedback_reports LEFT JOIN LATERAL unnest(string_to_array(persona, '` + personaname.Separator + `')) AS p(name) ON TRUE GROUP BY feedback_id) r ON r.feedback_id = f.id
	LEFT JOIN (SELECT post, CASE WHEN bool_or(status = 'failed') THEN 'failed' WHEN bool_or(status IN ('pending', 'sending')) THEN 'waiting' ELSE 'sent' END AS state
	             FROM (` + latestSends + "status <> 'inbox'" + newestFirst + `) sends GROUP BY post) d ON d.post = f.id`

const (
	personasSQL = "COALESCE(cardinality(r.names), 0)"
	benefitSQL  = "COALESCE(array_position(ARRAY['possible','fewer_steps','fewer_calls','fewer_tokens'], f.benefit_kind), 9)"
)

// fieldTool is the tool a post is about, to filter and to sort by.
const fieldTool = "tool"

func plain(column string) listquery.Filter { return listquery.Filter{Column: column} }

var posts = listquery.SQL{
	From:  from,
	Reach: sq.Expr("TRUE"),
	Search: func(text string) sq.Sqlizer {
		return listquery.Contains(text, "f.trying_to", "f.blocked_by", "f.suggestion", "f.observed", "f.proposal", "f.benefit", "f.tool", "f.status_release", "f.status_reason")
	},
	Filters: map[string]listquery.Filter{
		"kind": plain("f.kind"), "st": plain("f.status"), fieldTool: plain("f.tool"), "del": plain("COALESCE(d.state, 'none')"), "bk": plain("f.benefit_kind"),
		"persona": {Column: "COALESCE(r.names, '{}')", Array: true},
	},
	Sorts: map[string]string{
		"cnt": "f.report_count", "last": "f.last_reported_at", "first": "f.created_at", fieldTool: "NULLIF(f.tool, '')", "personas": personasSQL,
		"st": "array_position(ARRAY['open','planned','done','declined'], f.status)", "bk": benefitSQL,
	},
	Default: "f.report_count DESC, " + personasSQL + " DESC, COALESCE(r.sessions, 0) DESC, " + benefitSQL + ", f.last_reported_at DESC",
	Tie:     "f.id", Interpreted: true,
}

var columns = []string{
	"f.id", "f.kind", "f.trying_to", "f.blocked_by", "f.tool", "f.suggestion", "f.observed", "f.proposal", "f.benefit", "f.benefit_kind",
	"f.status", "f.status_release", "f.status_reason", "f.report_count", personasSQL, "COALESCE(r.sessions, 0)", "f.created_at", "f.last_reported_at",
	"f.status_changed_by", "f.status_changed_at", "COALESCE(r.names, '{}')", "COALESCE(d.state, 'none')", "f.task_id",
}

func scan(rows *sql.Rows) (Post, error) {
	var p Post
	err := rows.Scan(&p.ID, &p.Kind, &p.TryingTo, &p.BlockedBy, &p.Tool, &p.Suggestion, &p.Observed, &p.Proposal, &p.Benefit, &p.BenefitKind,
		&p.Status, &p.StatusRelease, &p.StatusReason, &p.ReportCount, &p.Personas, &p.Sessions, &p.CreatedAt, &p.LastReportedAt,
		&p.StatusChangedBy, &p.StatusChangedAt, (*pq.StringArray)(&p.PersonaNames), &p.Delivery, &p.Task)
	if err != nil {
		return p, fmt.Errorf("reading a post: %w", err)
	}
	return p, nil
}

func (c *Config) read(ctx context.Context, list listquery.SQL, req listquery.Request) ([]Post, error) {
	q, err := list.Rows(req, columns...)
	if err != nil {
		return nil, fmt.Errorf("asking for the posts: %w", err)
	}
	out := []Post{}
	if err := list.Read(ctx, c.DB, q, func(rows *sql.Rows) error {
		p, err := scan(rows)
		out = append(out, p)
		return err
	}); err != nil {
		return nil, fmt.Errorf("reading the posts: %w", err)
	}
	return out, nil
}

// byID reads posts by id.
func (c *Config) byID(ctx context.Context, ids ...string) ([]Post, error) {
	list := posts
	list.Reach = sq.Expr("f.id = ANY(?)", pq.Array(ids))
	return c.read(ctx, list, listquery.Request{Page: 1, PerPage: len(ids)})
}

// Register adds the routes to mux behind auth, the administrators' sign-in.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	if c.DB == nil {
		registerEmpty(mux, auth)
		return
	}
	c.Trail.Steps.Register(undoStatus, undo.Behind(auth), undo.TheirOwn, c.restore)
	mux.Handle("GET /api/v1/admin/platform-feedback/posts/list", auth(http.HandlerFunc(c.list)))
	mux.Handle("POST /api/v1/admin/platform-feedback/posts/bulk", auth(http.HandlerFunc(c.bulk)))
	mux.Handle("GET /api/v1/admin/platform-feedback/week", auth(http.HandlerFunc(c.week)))
	mux.Handle("GET /api/v1/admin/platform-feedback/releases", auth(http.HandlerFunc(c.releases)))
	mux.Handle("GET /api/v1/admin/platform-feedback/asked/list", auth(http.HandlerFunc(c.asked)))
	mux.Handle("GET /api/v1/admin/platform-feedback/{id}/page", auth(http.HandlerFunc(c.page)))
	mux.Handle("GET /api/v1/admin/platform-feedback/{id}/reports", auth(http.HandlerFunc(c.reports)))
	mux.Handle("PUT /api/v1/admin/platform-feedback/{id}/task", auth(http.HandlerFunc(c.task)))
}

// list handles GET /api/v1/admin/platform-feedback/posts/list.
//
// @Summary      List what agents reported
// @Description  The posts of Platform feedback, the most reported first. The filters are kind (blocked, improvement), st (open, planned, done, declined), tool (empty for none), persona, del (failed, waiting, sent, none) and bk (possible, fewer_steps, fewer_calls, fewer_tokens, empty for not said).
// @Tags         Platform feedback
// @Produce      json
// @Param        q          query  string    false  "Words of any text, the tool, the release or the reason"
// @Param        f.kind     query  []string  false  "Kind"      collectionFormat(multi)
// @Param        f.st       query  []string  false  "Status"    collectionFormat(multi)
// @Param        f.tool     query  []string  false  "Tool"      collectionFormat(multi)
// @Param        f.persona  query  []string  false  "Persona"   collectionFormat(multi)
// @Param        f.del      query  []string  false  "Delivery"  collectionFormat(multi)
// @Param        f.bk       query  []string  false  "Benefit"   collectionFormat(multi)
// @Param        sort       query  string    false  "cnt, last, first, tool, personas, st or bk, with a leading minus for the other direction"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "At most 200, default 50"
// @Success      200  {object}  Posts
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/posts/list [get]
func (c *Config) list(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, posts.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := Posts{Recorded: true}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		out.Items, err = c.read(ctx, posts, req)
		return err
	})
	g.Go(func() error {
		counts, err := posts.Count(ctx, c.DB, req)
		if err != nil {
			return fmt.Errorf("counting the posts: %w", err)
		}
		c.labels(&counts)
		out.Counts = counts
		return nil
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

var words = map[string]map[string]string{
	"kind": {platformfeedback.KindBlocked: "Blocked", platformfeedback.KindImprovement: "Improvements"},
	"st": {
		platformfeedback.StatusOpen: "Open", platformfeedback.StatusPlanned: "Planned",
		platformfeedback.StatusDone: "Shipped", platformfeedback.StatusDeclined: "Declined",
	},
	"del": {"failed": "Not delivered", "waiting": "Waiting", "sent": "Sent", "none": "To no channel"},
	"bk": {
		platformfeedback.BenefitPossible: "Something new becomes possible", platformfeedback.BenefitFewerSteps: "Fewer steps",
		platformfeedback.BenefitFewerCalls: "Fewer calls", platformfeedback.BenefitFewerTokens: "Fewer tokens", "": "Not said",
	},
	fieldTool: {"": "None"},
}

func (c *Config) labels(counts *listquery.Counts) {
	for name, of := range words {
		for i, v := range counts.Filters[name] {
			counts.Filters[name][i].Label = of[v.Value]
		}
	}
	for i, v := range counts.Filters["persona"] {
		counts.Filters["persona"][i].Label = c.title(v.Value)
	}
}

// title names the personas of a resolved name.
func (c *Config) title(name string) string {
	out := personaname.Names(name)
	for i, one := range out {
		if t := c.PersonaTitle(one); t != "" {
			out[i] = t
		}
	}
	return strings.Join(out, ", ")
}

// Reason is why reports were not accepted.
type Reason struct {
	Reason string `json:"reason" example:"closed" enums:"closed,secret,limit,invalid,persona"`
	Name   string `json:"name" example:"The same thing is already shipped or declined"`
	Count  int    `json:"count" example:"2"`
}

// reasonHeld is a report that held a secret.
const reasonHeld = "secret"

var reasonNames = map[string]string{
	"closed": "The same thing is already shipped or declined", reasonHeld: "It held a password or a key, or could not be checked",
	"limit": "The limit of reports was reached", "invalid": "Something was missing or too long", "persona": "The persona may not report",
}

// Week is what stands above the lists.
type Week struct {
	// Enabled is whether agents may report at all, and Recorded is false on a
	// server without a database.
	Enabled  bool `json:"enabled"`
	Recorded bool `json:"recorded"`
	// Open are the open posts of each part, and Undelivered the posts of each
	// with a send that was not made.
	Open        ByKind `json:"open"`
	Undelivered ByKind `json:"undelivered"`
	// Reports are those of the last 7 days, and Asked how often agents were
	// asked in that time, for both parts together.
	Reports ByKind `json:"reports"`
	Asked   int    `json:"asked" example:"49"`
	// NotAccepted are the reports refused in the last 7 days. What they said is
	// not kept, so it is not known for which part.
	NotAccepted int      `json:"not_accepted" example:"4"`
	Reasons     []Reason `json:"reasons"`
}

// ByKind is a number for each part.
type ByKind struct {
	Blocked     int `json:"blocked" example:"5"`
	Improvement int `json:"improvement" example:"4"`
}

const (
	weekDays    = 7
	monthDays   = 30
	quarterDays = 90
)

// week handles GET /api/v1/admin/platform-feedback/week.
//
// @Summary      Read what stands above the lists of Platform feedback
// @Description  Whether it is turned on, the open posts and the undelivered ones of each part, and of the last 7 days the reports of each part, how often agents were asked, and why reports were not accepted.
// @Tags         Platform feedback
// @Produce      json
// @Success      200  {object}  Week
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/week [get]
func (c *Config) week(w http.ResponseWriter, r *http.Request) {
	out := Week{Enabled: c.Settings(r.Context()).Enabled, Recorded: true, Reasons: []Reason{}}
	since := time.Now().UTC().AddDate(0, 0, -weekDays)
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() error { return c.parts(ctx, since, &out) })
	g.Go(func() error { return c.notAccepted(ctx, since, &out) })
	g.Go(func() error {
		counts, err := c.prompts(ctx, since, time.Now())
		for _, n := range counts {
			out.Asked += n.n
		}
		return err
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// partsSQL counts the open posts, those not delivered and their reports since a
// time.
var partsSQL = `SELECT
		COUNT(*) FILTER (WHERE f.kind = 'blocked' AND f.status = 'open'), COUNT(*) FILTER (WHERE f.kind = 'improvement' AND f.status = 'open'),
		COUNT(*) FILTER (WHERE f.kind = 'blocked' AND d.state = 'failed'), COUNT(*) FILTER (WHERE f.kind = 'improvement' AND d.state = 'failed'),
		COALESCE(SUM(w.n) FILTER (WHERE f.kind = 'blocked'), 0), COALESCE(SUM(w.n) FILTER (WHERE f.kind = 'improvement'), 0)
		FROM ` + from + ` LEFT JOIN (SELECT feedback_id, COUNT(*) AS n FROM platform_feedback_reports WHERE reported_at >= $1 GROUP BY feedback_id) w ON w.feedback_id = f.id`

func (c *Config) parts(ctx context.Context, since time.Time, to *Week) error {
	err := c.DB.QueryRowContext(ctx, partsSQL,
		since).Scan(&to.Open.Blocked, &to.Open.Improvement, &to.Undelivered.Blocked, &to.Undelivered.Improvement, &to.Reports.Blocked, &to.Reports.Improvement)
	if err != nil {
		return fmt.Errorf("counting the posts: %w", err)
	}
	return nil
}

func (c *Config) notAccepted(ctx context.Context, since time.Time, to *Week) error {
	rows, err := c.DB.QueryContext(ctx, `SELECT reason, COUNT(*) FROM platform_feedback_refusals WHERE refused_at >= $1 GROUP BY reason ORDER BY 2 DESC, 1`, since)
	if err != nil {
		return fmt.Errorf("counting refused reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var one Reason
		if err := rows.Scan(&one.Reason, &one.Count); err != nil {
			return fmt.Errorf("counting refused reports: %w", err)
		}
		one.Name = reasonNames[one.Reason]
		to.Reasons = append(to.Reasons, one)
		to.NotAccepted += one.Count
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("counting refused reports: %w", err)
	}
	return nil
}

// Release is a release a post may have shipped in.
type Release struct {
	Version string `json:"version" example:"v1.200.0"`
	// Current is the one this portal runs.
	Current bool `json:"current,omitempty"`
	// Since is when it first ran here, missing for one that only a post names.
	Since *time.Time `json:"since,omitempty"`
}

const maxReleases = 100

// releases handles GET /api/v1/admin/platform-feedback/releases.
//
// @Summary      List the releases a post can have shipped in
// @Description  The releases that ran here, from this version on, and those that posts name, newest first. The portal asks nobody outside, so a release that never ran here is typed.
// @Tags         Platform feedback
// @Produce      json
// @Success      200  {array}   Release
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/releases [get]
func (c *Config) releases(w http.ResponseWriter, r *http.Request) {
	rows, err := c.DB.QueryContext(r.Context(), `SELECT version, MAX(first_at) FROM (
		SELECT version, first_at FROM releases_run
		UNION ALL SELECT DISTINCT status_release, NULL::timestamptz FROM platform_feedback WHERE status_release <> '') known
		GROUP BY version`)
	if err != nil {
		listanswer.Failed(w, r, "the releases", err)
		return
	}
	defer func() { _ = rows.Close() }()
	out := []Release{}
	for rows.Next() {
		var one Release
		if err := rows.Scan(&one.Version, &one.Since); err != nil {
			listanswer.Failed(w, r, "the releases", err)
			return
		}
		one.Current = one.Version == c.Version
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		listanswer.Failed(w, r, "the releases", err)
		return
	}
	slices.SortFunc(out, newest)
	httpjson.WriteJSON(w, http.StatusOK, out[:min(len(out), maxReleases)])
}
