package platformfeedbackapi

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
)

// Sent is what became of a post's sends to one channel or person.
type Sent struct {
	// Channel is a channel's name, and Person the address of a person.
	Channel string `json:"channel,omitempty" example:"Platform team"`
	Person  string `json:"person,omitempty" example:"dana@example.com"`
	// Kind is the kind of the channel, missing for one deleted since.
	Kind string `json:"kind,omitempty" example:"slack"`
	// Status is failed, waiting, sent, or inbox for a person who was told in
	// the portal only.
	Status string `json:"status" example:"failed" enums:"failed,waiting,sent,inbox"`
	Tries  int    `json:"tries" example:"5"`
	Error  string `json:"error,omitempty" example:"Slack answered: channel_not_found"`
	// At is when it was sent, or written for one that was not.
	At time.Time `json:"at"`
	// CanResend is whether POST /admin/platform-feedback/{id}/resend sends it to
	// the channel again: the settings still name it.
	CanResend bool `json:"can_resend,omitempty"`
}

// Page is one post.
type Page struct {
	Post
	// Channels and People are who the first report was sent to.
	Channels []Sent `json:"channels"`
	People   []Sent `json:"people"`
	// HasChannels is whether the settings name a channel now.
	HasChannels bool            `json:"has_channels"`
	Place       listquery.Place `json:"place"`
}

// page handles GET /api/v1/admin/platform-feedback/{id}/page.
//
// @Summary      Read one post of Platform feedback
// @Description  The post with who it was sent to and what became of that. place is where it stands in the list that q, f.* and sort ask for.
// @Tags         Platform feedback
// @Produce      json
// @Param        id    path   string  true   "Post id"
// @Param        q     query  string  false  "The list's words"
// @Param        sort  query  string  false  "The list's order"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/{id}/page [get]
func (c *Config) page(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, posts.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	id := r.PathValue("id")
	out := Page{Channels: []Sent{}, People: []Sent{}}
	var found []Post
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		found, err = c.byID(ctx, id)
		return err
	})
	g.Go(func() error { return c.sends(ctx, id, &out) })
	g.Go(func() (err error) {
		if out.Place, err = posts.Place(ctx, c.DB, req, "f.id", id); err != nil {
			return fmt.Errorf("finding the post in its list: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, "the post", err)
		return
	}
	if len(found) == 0 {
		notThere(w)
		return
	}
	out.Post = found[0]
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func notThere(w http.ResponseWriter) {
	httpjson.WriteError(w, http.StatusNotFound, "There is no such post.")
}

var order = map[string]int{"failed": 0, "waiting": 1, "sent": 2, "inbox": 3}

// sendsSQL is the last state of each send of one post.
const sendsSQL = `SELECT s.channel, s.recipient, COALESCE(n.kind, ''),
		CASE s.status WHEN 'pending' THEN 'waiting' WHEN 'sending' THEN 'waiting' ELSE s.status END, s.attempts,
		CASE WHEN s.status = 'failed' THEN s.last_error ELSE '' END, COALESCE(s.sent_at, s.created_at)
		FROM (` + latestSends + "split_part(payload -> 'document' ->> 'key', ':', 2) = $1" + newestFirst + `) s LEFT JOIN notification_channels n ON n.name = s.channel ORDER BY s.channel, s.recipient`

// sends reads who a post went to. A channel of email addresses is one line,
// with what is worst among them.
func (c *Config) sends(ctx context.Context, id string, to *Page) error {
	channels := c.Settings(ctx).Recipients.Channels
	to.HasChannels = len(channels) > 0
	rows, err := c.DB.QueryContext(ctx, sendsSQL, id)
	if err != nil {
		return fmt.Errorf("reading who a post was sent to: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var one Sent
		var recipient string
		if err := rows.Scan(&one.Channel, &recipient, &one.Kind, &one.Status, &one.Tries, &one.Error, &one.At); err != nil {
			return fmt.Errorf("reading who a post was sent to: %w", err)
		}
		if one.Channel == "" {
			one.Person = recipient
			to.People = append(to.People, one)
			continue
		}
		one.CanResend = slices.Contains(channels, one.Channel)
		last := len(to.Channels) - 1
		switch {
		case last < 0 || to.Channels[last].Channel != one.Channel:
			to.Channels = append(to.Channels, one)
		case order[one.Status] < order[to.Channels[last].Status]:
			to.Channels[last] = one
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading who a post was sent to: %w", err)
	}
	return nil
}

// Report is one report of a post.
type Report struct {
	platformfeedback.Report
	// PersonaTitle is what a person reads for the persona, Unknown where none
	// was recorded.
	PersonaTitle string `json:"persona_title" example:"Store manager"`
}

// Reports are the reports of a post, the newest first.
type Reports struct {
	Items   []Report `json:"items"`
	Total   int      `json:"total" example:"14"`
	Page    int      `json:"page" example:"1"`
	PerPage int      `json:"per_page" example:"20"`
}

// reports handles GET /api/v1/admin/platform-feedback/{id}/reports.
//
// @Summary      List the reports of a post
// @Description  Every report of a post, the newest first: when, the persona, and the calls it names. What a later report said is not kept.
// @Tags         Platform feedback
// @Produce      json
// @Param        id        path   string  true   "Post id"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "At most 200, default 50"
// @Success      200  {object}  Reports
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/{id}/reports [get]
func (c *Config) reports(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, listquery.Fields{})
	if err != nil {
		listanswer.Failed(w, r, "the reports", err)
		return
	}
	out, err := c.readReports(r.Context(), r.PathValue("id"), req)
	if err != nil {
		listanswer.Failed(w, r, "the reports", err)
		return
	}
	if out.Total == 0 {
		notThere(w)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// countingReports is the error of a count of reports.
const countingReports = "counting the reports: %w"

func (c *Config) readReports(ctx context.Context, id string, req listquery.Request) (Reports, error) {
	out := Reports{Items: []Report{}, Page: req.Page, PerPage: req.PerPage}
	// Every post has a report, so none means that there is no post.
	if err := c.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM platform_feedback_reports WHERE feedback_id = $1`, id).Scan(&out.Total); err != nil {
		return out, fmt.Errorf(countingReports, err)
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT persona, calls, reported_at FROM platform_feedback_reports
		WHERE feedback_id = $1 ORDER BY reported_at DESC, id DESC LIMIT $2 OFFSET $3`, id, req.PerPage, (req.Page-1)*req.PerPage)
	if err != nil {
		return out, fmt.Errorf("reading the reports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		one := Report{Calls: []string{}}
		if err := rows.Scan(&one.Persona, (*pq.StringArray)(&one.Calls), &one.ReportedAt); err != nil {
			return out, fmt.Errorf("reading the reports: %w", err)
		}
		one.PersonaTitle = c.titleOr(one.Persona)
		out.Items = append(out.Items, one)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("reading the reports: %w", err)
	}
	return out, nil
}

// Asked is how often agents of one persona were asked to report, and how much
// they did.
type Asked struct {
	// Persona is empty where it was not recorded. Several held at once are
	// joined by a plus sign, the first one first.
	Persona string `json:"persona" example:"analyst"`
	Title   string `json:"title" example:"Analyst"`
	// The four reasons: a refusal, something missing, an automation that was
	// not saved, and roundabout work.
	Refusal int `json:"refusal" example:"14"`
	Missing int `json:"missing" example:"6"`
	Gate    int `json:"gate" example:"0"`
	Pattern int `json:"pattern" example:"11"`
	All     int `json:"all" example:"31"`
	Reports int `json:"reports" example:"9"`
	// Per100 is the reports for 100 times asked, missing for a persona that was
	// not asked.
	Per100 *int `json:"per_100,omitempty" example:"29"`
}

// Sums are the two numbers of a time.
type Sums struct {
	Asked   int `json:"asked" example:"49"`
	Reports int `json:"reports" example:"21"`
}

// AskedList is who was asked.
type AskedList struct {
	Items []Asked `json:"items"`
	listquery.Counts
	// Recorded is false on a server without a database.
	Recorded bool `json:"recorded"`
	Days     int  `json:"days" example:"7"`
	Sums     Sums `json:"sums"`
	// Before are the sums of as many days before, missing when the audit log
	// does not reach back that far.
	Before *Sums `json:"before,omitempty"`
}

var askedList = listquery.Memory[Asked]{
	Text: func(a Asked) []string { return []string{a.Persona, a.Title} },
	Sorts: map[string]func(a, b Asked) int{
		"name":    func(a, b Asked) int { return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)) },
		"refusal": by(func(a Asked) int { return a.Refusal }), "missing": by(func(a Asked) int { return a.Missing }),
		"gate": by(func(a Asked) int { return a.Gate }), "pattern": by(func(a Asked) int { return a.Pattern }),
		"all": by(func(a Asked) int { return a.All }), "reports": by(func(a Asked) int { return a.Reports }),
		"per_100": by(func(a Asked) int {
			if a.Per100 == nil {
				return -1
			}
			return *a.Per100
		}),
	},
	Default: func(a, b Asked) int {
		return cmp.Or(cmp.Compare(b.All, a.All), cmp.Compare(b.Reports, a.Reports), strings.Compare(a.Persona, b.Persona))
	},
}

func by(number func(Asked) int) func(a, b Asked) int {
	return func(a, b Asked) int { return cmp.Compare(number(a), number(b)) }
}

type prompt struct {
	persona, kind string
	n             int
}

// prompts counts how often agents were asked in a time.
func (c *Config) prompts(ctx context.Context, from, to time.Time) ([]prompt, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT COALESCE(persona, ''), feedback_prompt, COUNT(*) FROM audit_logs
		WHERE timestamp >= $1 AND timestamp < $2 AND feedback_prompt IS NOT NULL GROUP BY 1, 2`, from, to)
	if err != nil {
		return nil, fmt.Errorf("counting how often agents were asked: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []prompt
	for rows.Next() {
		var one prompt
		if err := rows.Scan(&one.persona, &one.kind, &one.n); err != nil {
			return nil, fmt.Errorf("counting how often agents were asked: %w", err)
		}
		if one.kind = platformfeedback.KindOf(one.kind); one.kind != "" {
			out = append(out, one)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("counting how often agents were asked: %w", err)
	}
	return out, nil
}

// asked handles GET /api/v1/admin/platform-feedback/asked/list.
//
// @Summary      List how often agents were asked to report
// @Description  For each persona, how often its agents were asked in the last 7, 30 or 90 days, for which of four reasons, and how many reports they made. sums is over all personas, and before the same for as many days before.
// @Tags         Platform feedback
// @Produce      json
// @Param        days      query  int     false  "7, 30 or 90, default 7"
// @Param        q         query  string  false  "Words of the persona's name"
// @Param        sort      query  string  false  "name, refusal, missing, gate, pattern, all, reports or per_100, with a leading minus for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "At most 200, default 50"
// @Success      200  {object}  AskedList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/asked/list [get]
func (c *Config) asked(w http.ResponseWriter, r *http.Request) {
	days, req, ok := readAsked(w, r)
	if !ok {
		return
	}
	rows, out, err := c.countAsked(r.Context(), days)
	if err != nil {
		listanswer.Failed(w, r, "how often agents were asked", err)
		return
	}
	out.Items, out.Counts = askedList.Of(rows, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func readAsked(w http.ResponseWriter, r *http.Request) (days int, req listquery.Request, ok bool) {
	days, ok = map[string]int{"": weekDays, "7": weekDays, "30": monthDays, "90": quarterDays}[r.URL.Query().Get("days")]
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, "days is 7, 30 or 90")
		return 0, req, false
	}
	req, err := listquery.Read(r, askedList.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return 0, req, false
	}
	return days, req, true
}

func (c *Config) countAsked(ctx context.Context, days int) ([]Asked, AskedList, error) {
	out := AskedList{Days: days, Recorded: true}
	now := time.Now().UTC()
	since := now.AddDate(0, 0, -days)
	earlier := since.AddDate(0, 0, -days)
	var prompts, before []prompt
	var made map[string]Sums
	var oldest sql.NullTime
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { prompts, err = c.prompts(ctx, since, now); return err })
	g.Go(func() (err error) { before, err = c.prompts(ctx, earlier, since); return err })
	g.Go(func() (err error) { made, err = c.made(ctx, earlier, since); return err })
	g.Go(func() (err error) { oldest, err = c.oldestAudit(ctx); return err })
	if err := g.Wait(); err != nil {
		return nil, out, fmt.Errorf("reading how often agents were asked: %w", err)
	}
	past := Sums{}
	for _, p := range before {
		past.Asked += p.n
	}
	personas := map[string]*Asked{}
	for persona, n := range made {
		past.Reports += n.Asked
		if n.Reports > 0 {
			c.row(personas, persona).Reports = n.Reports
		}
		out.Sums.Reports += n.Reports
	}
	for _, p := range prompts {
		c.row(personas, p.persona).add(p)
		out.Sums.Asked += p.n
	}
	// A log that is cut each day begins within a day of the time it is kept.
	if oldest.Valid && !oldest.Time.After(earlier.AddDate(0, 0, 1)) {
		out.Before = &past
	}
	rows := make([]Asked, 0, len(personas))
	for _, one := range personas {
		if one.All > 0 {
			one.Per100 = new((one.Reports*100 + one.All/2) / one.All)
		}
		rows = append(rows, *one)
	}
	return rows, out, nil
}

// oldestAudit is how far back the audit log reaches.
func (c *Config) oldestAudit(ctx context.Context) (sql.NullTime, error) {
	var at sql.NullTime
	if err := c.DB.QueryRowContext(ctx, `SELECT MIN(timestamp) FROM audit_logs`).Scan(&at); err != nil {
		return at, fmt.Errorf("reading how far back the audit log reaches: %w", err)
	}
	return at, nil
}

func (c *Config) titleOr(persona string) string { return cmp.Or(c.title(persona), "Unknown") }

func (c *Config) row(in map[string]*Asked, persona string) *Asked {
	if in[persona] == nil {
		in[persona] = &Asked{Persona: persona, Title: c.titleOr(persona)}
	}
	return in[persona]
}

func (a *Asked) add(p prompt) {
	a.All += p.n
	switch p.kind {
	case "refusal":
		a.Refusal += p.n
	case "missing":
		a.Missing += p.n
	case "gate":
		a.Gate += p.n
	case "pattern":
		a.Pattern += p.n
	}
}

// made counts each persona's reports since a time, in Reports, and those of
// the time before it, in Asked.
func (c *Config) made(ctx context.Context, earlier, since time.Time) (map[string]Sums, error) {
	rows, err := c.DB.QueryContext(ctx, `SELECT persona, COUNT(*) FILTER (WHERE reported_at < $2), COUNT(*) FILTER (WHERE reported_at >= $2)
		FROM platform_feedback_reports WHERE reported_at >= $1 GROUP BY persona`, earlier, since)
	if err != nil {
		return nil, fmt.Errorf(countingReports, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Sums{}
	for rows.Next() {
		var persona string
		var n Sums
		if err := rows.Scan(&persona, &n.Asked, &n.Reports); err != nil {
			return nil, fmt.Errorf(countingReports, err)
		}
		out[persona] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(countingReports, err)
	}
	return out, nil
}
