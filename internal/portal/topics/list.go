package topics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/mdwords"
	"github.com/txn2/mcp-data-platform/internal/portal/conversations"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// SaidBy is who said or did something, and when.
type SaidBy struct {
	Email string    `json:"email" example:"dana@example.com"`
	At    time.Time `json:"at"`
	// Assistant is set where an assistant wrote it for them.
	Assistant bool `json:"assistant,omitempty"`
}

// Topic is one topic as the list says it.
type Topic struct {
	ID      string `json:"id" example:"thr_5QYV0K3MZ1"`
	Title   string `json:"title" example:"Parking at Old Mill"`
	Started SaidBy `json:"started"`
	// Excerpt is how the first message starts, in one line and without its
	// formatting.
	Excerpt string   `json:"excerpt"`
	Tags    []string `json:"tags" example:"booking"`
	Pinned  bool     `json:"pinned"`
	// Closed is set once it is closed: it can be read then, and not answered.
	Closed *SaidBy `json:"closed,omitempty"`
	// Answered is set where one of the replies was marked as the answer.
	Answered bool `json:"answered"`
	Replies  int  `json:"replies" example:"4"`
	// Files counts each file of its messages once.
	Files int `json:"files" example:"1"`
	// Last is the last reply, left out where there is none.
	Last *SaidBy `json:"last,omitempty"`
	// New says somebody else wrote in it since the caller opened it last.
	New bool `json:"new"`
}

// Page is a page of topics.
type Page struct {
	Items []Topic `json:"items"`
	listquery.Counts
}

// said is the messages of the topic t, as the events e.
const said = `e.thread_id = t.id AND e.deleted_at IS NULL AND e.event_type = '` + threads.EventTypeComment + `'`

// from is a topic with how much was said in it.
const from = `portal_threads t
	JOIN LATERAL (SELECT count(*) AS messages, COALESCE(max(e.created_at), t.created_at) AS last_at
		FROM portal_thread_events e WHERE ` + said + `) s ON TRUE`

const (
	firstOf = ` FROM portal_thread_events e WHERE ` + said + ` ORDER BY e.created_at, e.id LIMIT 1`
	lastOf  = ` FROM portal_thread_events e WHERE ` + said + ` ORDER BY e.created_at DESC, e.id DESC LIMIT 1`
	// saidBy is a SaidBy.
	saidBy = `json_build_object('email', e.author_email, 'at', e.created_at,
		'assistant', COALESCE(e.metadata->>'` + threads.MetaAssistant + `', '') = 'true')`
	// closing is who closed a closed topic.
	closing = `(SELECT ` + saidBy + ` FROM portal_thread_events e
		WHERE e.thread_id = t.id AND e.event_type = '` + threads.EventTypeResolution + `' ORDER BY e.created_at DESC, e.id DESC LIMIT 1)`
	// everything is every message, for a search.
	everything = `(SELECT string_agg(e.body, E'\n') FROM portal_thread_events e WHERE ` + said + `)`

	open   = "t.status <> '" + threads.ThreadStatusResolved + "'"
	closed = "t.status = '" + threads.ThreadStatusResolved + "'"
	// excerptRunes is how long an excerpt is, and excerptRead how much of a
	// message it is made from.
	excerptRunes = 200
	excerptRead  = "4000"
)

// idColumn is a topic's id.
const idColumn = "t.id"

// columns are a topic's, in the order scan reads them. Whether it is new comes
// after them.
var columns = []string{
	idColumn, "t.title", "t.author_email", "t.created_at", "t.tags", "t.pinned",
	"COALESCE((SELECT LEFT(e.body, " + excerptRead + ")" + firstOf + "), '')",
	"COALESCE((SELECT e.metadata->>'" + threads.MetaAssistant + "'" + firstOf + "), '') = 'true'",
	"CASE WHEN " + closed + " THEN COALESCE(" + closing + ", json_build_object('at', t.updated_at)) END",
	"CASE WHEN s.messages > 1 THEN (SELECT " + saidBy + lastOf + ") END",
	"GREATEST(s.messages - 1, 0)",
	`(SELECT count(DISTINCT f.resource_id) FROM portal_thread_events e JOIN portal_thread_files f ON f.event_id = e.id WHERE ` + said + `)`,
	`EXISTS (SELECT 1 FROM portal_thread_events e WHERE e.id = t.answer_event_id AND ` + said + `)`,
}

// The filters of the list, and what the first of them shows.
const (
	showFilter = "show"
	tagFilter  = "tag"

	showOpen   = "open"
	showNew    = "new"
	showMine   = "mine"
	showClosed = "closed"
)

// shown is the condition of one value of the filter show.
func (c caller) shown(value string) (sq.Sqlizer, bool) {
	switch value {
	case showOpen:
		return sq.Expr(open), true
	case showClosed:
		return sq.Expr(closed), true
	case showNew:
		return conversations.NewTo(c.email), true
	case showMine:
		return sq.Expr("(t.author_id = ? OR LOWER(t.author_email) = ?)", c.user.UserID, c.email), true
	}
	return nil, false
}

func (c caller) shows(values []string) (sq.Sqlizer, error) {
	or := make(sq.Or, 0, len(values))
	for _, v := range values {
		cond, ok := c.shown(v)
		if !ok {
			return nil, &listquery.RefusedError{Msg: "show is open, new, mine or closed"}
		}
		or = append(or, cond)
	}
	return or, nil
}

// ofProject is the topics of the caller's project.
func (c caller) ofProject() sq.And {
	return sq.And{sq.Expr("t.project_id = ?", c.project), sq.Expr("t.deleted_at IS NULL")}
}

// holds is the topics that hold every word of text, in the title, the tags or a
// message.
func holds(text string) sq.Sqlizer {
	return listquery.Contains(text, "t.title", "array_to_string(t.tags, ' ')", everything)
}

// withTag is the topics that have one of tags, however those were typed.
func withTag(tags []string) sq.Sqlizer {
	kept := make([]string, len(tags))
	for i, tag := range tags {
		kept[i] = tagWord(tag)
	}
	return sq.Expr("t.tags && ?::text[]", pq.Array(kept))
}

// topics is the list: those that are pinned, then the one with the newest message
// first.
func (c caller) topics() listquery.SQL {
	return listquery.SQL{
		From: from, Reach: c.ofProject(),
		Search: holds,
		Filters: map[string]listquery.Filter{
			showFilter: {Match: c.shows, Fixed: []string{showOpen, showNew, showMine, showClosed}},
			tagFilter:  {Column: "t.tags", Array: true, Pick: withTag},
		},
		First:   sq.Expr("t.pinned"),
		Default: "s.last_at DESC", Tie: idColumn,
		// Every topic is counted by what was said in it, which is quicker run than
		// compiled.
		Interpreted: true,
	}
}

// scan reads a topic.
func scan(rows *sql.Rows) (Topic, error) {
	var t Topic
	var closing, last []byte
	if err := rows.Scan(&t.ID, &t.Title, &t.Started.Email, &t.Started.At, (*pq.StringArray)(&t.Tags), &t.Pinned,
		&t.Excerpt, &t.Started.Assistant, &closing, &last, &t.Replies, &t.Files, &t.Answered, &t.New); err != nil {
		return t, fmt.Errorf("reading a topic: %w", err)
	}
	t.Excerpt = mdwords.Start(t.Excerpt, excerptRunes)
	for _, of := range []struct {
		raw []byte
		to  **SaidBy
	}{{closing, &t.Closed}, {last, &t.Last}} {
		if len(of.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(of.raw, of.to); err != nil {
			return t, fmt.Errorf("reading who wrote in a topic: %w", err)
		}
	}
	return t, nil
}

// each reads the topics of q.
func (c caller) each(ctx context.Context, db *sql.DB, l listquery.SQL, q sq.SelectBuilder) ([]Topic, error) {
	out := []Topic{}
	err := l.Read(ctx, db, q.Columns(columns...).Column(conversations.NewTo(c.email)), func(rows *sql.Rows) error {
		t, err := scan(rows)
		out = append(out, t)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading topics: %w", err)
	}
	return out, nil
}

// read is the page of the list that req asks for. Its counts and its topics are
// asked for at once: a search goes over every message for each of them.
func (c caller) read(ctx context.Context, db *sql.DB, req listquery.Request) (*Page, error) {
	l, out := c.topics(), &Page{}
	q, err := l.Rows(req)
	if err != nil {
		return nil, fmt.Errorf("asking for topics: %w", err)
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		if out.Counts, err = l.Count(ctx, db, req); err != nil {
			return fmt.Errorf("counting topics: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		out.Items, err = c.page(ctx, db, l, q)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading a page of topics: %w", err)
	}
	return out, nil
}

// page is the topics of q: which they are, and then what each says. The columns of
// those before the page are not worked out.
func (c caller) page(ctx context.Context, db *sql.DB, l listquery.SQL, q sq.SelectBuilder) ([]Topic, error) {
	ids := []string{}
	err := l.Read(ctx, db, q.Columns(idColumn), func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("reading which topics: %w", err)
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading which topics: %w", err)
	}
	return c.rows(ctx, db, ids...)
}

// rows is these topics of the caller's project, in the order of ids.
func (c caller) rows(ctx context.Context, db *sql.DB, ids ...string) ([]Topic, error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select().From(from).Where(c.ofProject()).
		Where("t.id = ANY(?)", pq.Array(ids)).OrderByClause("array_position(?::text[], t.id)", pq.Array(ids))
	return c.each(ctx, db, c.topics(), q)
}

// row is one topic of the caller's project.
func (c caller) row(ctx context.Context, db *sql.DB, id string) (*Topic, error) {
	out, err := c.rows(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, refused(http.StatusNotFound, noTopic)
	}
	return &out[0], nil
}

// list answers a page of the topics of a project.
//
// @Summary      List the topics of a project
// @Description  The topics of the project's Discussions, for whoever can open the project, a Viewer included: those that are pinned first, then the one with the newest message. q searches the title, the tags and every message. f.show keeps the open topics (open), those somebody else wrote in since the caller opened them (new), those the caller started (mine) or the closed ones (closed), and f.tag those with a tag; filters has the number of each. all is how many topics the project has. A project the caller cannot open answers as one that is not there.
// @Tags         Projects
// @Produce      json
// @Param        id        path   string   true   "Project ID"
// @Param        q         query  string   false  "Words"
// @Param        f.show    query  string   false  "open, new, mine or closed"
// @Param        f.tag     query  string   false  "A tag"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "Topics on a page (default 50, at most 200)"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/list [get]
func (s *Service) list(w http.ResponseWriter, r *http.Request, c caller) {
	req, err := listquery.Read(r, c.topics().Fields())
	var out *Page
	if err == nil {
		out, err = c.read(r.Context(), s.cfg.DB, req)
	}
	if err != nil {
		failed(w, r, "the topics could not be read"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// Tags are the tags of a project's topics.
type Tags struct {
	Tags []listquery.Value `json:"tags"`
}

const tagsSQL = `SELECT tag, count(*) FROM portal_threads t, unnest(t.tags) tag
	WHERE t.project_id = $1 AND t.deleted_at IS NULL GROUP BY tag ORDER BY count(*) DESC, tag LIMIT 500`

// tags answers the tags of a project's topics.
//
// @Summary      List the tags of a project's topics
// @Description  Every tag the topics of the project have, with the number of topics that have it: the most used first, then by name. They are suggested while a topic is written.
// @Tags         Projects
// @Produce      json
// @Param        id  path  string  true  "Project ID"
// @Success      200  {object}  Tags
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/tags [get]
func (s *Service) tags(w http.ResponseWriter, r *http.Request, c caller) {
	out, err := tagsOf(r.Context(), s.cfg.DB, c.project)
	if err != nil {
		failed(w, r, "the tags could not be read"+tryAgain, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func tagsOf(ctx context.Context, db *sql.DB, projectID string) (*Tags, error) {
	rows, err := db.QueryContext(ctx, tagsSQL, projectID)
	if err != nil {
		return nil, fmt.Errorf("reading the tags of topics: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := &Tags{Tags: []listquery.Value{}}
	for rows.Next() {
		var v listquery.Value
		if err := rows.Scan(&v.Value, &v.Count); err != nil {
			return nil, fmt.Errorf("reading a tag: %w", err)
		}
		out.Tags = append(out.Tags, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the tags of topics: %w", err)
	}
	return out, nil
}

// Counted is how many topics of a project are open, and how many of those are new
// to the reader at an address in lower case. Whoever calls it has decided that
// they open the project.
func Counted(ctx context.Context, db *sql.DB, projectID, email string) (isOpen, isNew int, err error) {
	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("count(*)").
		Column(sq.Expr("count(*) FILTER (WHERE ?)", conversations.NewTo(email))).
		From("portal_threads t").Where("t.project_id = ?", projectID).Where("t.deleted_at IS NULL").Where(open).ToSql()
	if err != nil {
		return 0, 0, fmt.Errorf("asking for the number of topics: %w", err)
	}
	if err := db.QueryRowContext(ctx, query, args...).Scan(&isOpen, &isNew); err != nil {
		return 0, 0, fmt.Errorf("counting the topics of a project: %w", err)
	}
	return isOpen, isNew, nil
}
