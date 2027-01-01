package notifyhttp

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/timeline/span"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// MyTimeline is what the caller was told, on the drawing and the list of a
// project's Timeline (#3598), so it answers in that page's shapes. It reads the
// rows the Notifications page reads, by the same conditions: one about something
// the caller opens no more is neither shown nor counted.
type MyTimeline struct {
	DB        *sql.DB
	UserEmail func(*http.Request) string
	// NextDay is the last day after today that work or a date of the caller's is
	// planned for, "" for none.
	NextDay func(ctx context.Context, today string) (string, error)
}

const (
	// whatTold is what every line is, and wholeMine stands for the project of one.
	whatTold  = "told"
	wholeMine = "me"

	usualLines   = 50
	mostLines    = 2000
	mostSearched = 200
	decimal      = 10
	int64Bits    = 64

	// whoTold is who a row tells of, by address, or that nobody is.
	whoTold = "COALESCE(NULLIF(lower(n.payload->>'actor'), ''), '" + timeline.Automations + "')"
)

// Mount serves the page behind wrap, the portal's authentication.
func (a *MyTimeline) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/portal/my-timeline/lines", wrap(mine(a.UserEmail, a.lines)))
	mux.Handle("GET /api/v1/portal/my-timeline/table", wrap(mine(a.UserEmail, a.table)))
	mux.Handle("GET /api/v1/portal/my-timeline/offered", wrap(mine(a.UserEmail, a.offered)))
}

// period is the time a request asks for, with what the caller is shown before
// its end at any time, and what of it the filters keep.
type period struct {
	from, to time.Time
	zone     *time.Location
	shown    sq.And
	kept     sq.And
}

// in is what is shown in the time and kept.
func (p *period) in() sq.And {
	return slices.Concat(p.shown, sq.And{sq.Expr("n.visible_at >= ?", p.from)}, p.kept)
}

func (p *period) says() timeline.Period { return timeline.Period{From: p.from.UTC(), To: p.to.UTC()} }

// asked reads the time and the filters of a request. A time without a start is
// from the day of the first notification, as a project's is from its first
// change.
func (a *MyTimeline) asked(r *http.Request, email string) (*period, error) {
	in := r.URL.Query()
	zone, err := span.Zone(in.Get("tz"))
	if err != nil {
		return nil, fmt.Errorf("reading the time asked for: %w", err)
	}
	p := &period{zone: zone}
	if p.from, p.to, err = span.Range(in.Get("from"), in.Get("to"), zone); err != nil {
		return nil, fmt.Errorf("reading the time asked for: %w", err)
	}
	if p.to.IsZero() {
		p.to = span.EndOf(time.Now().In(zone))
	}
	if !p.from.Before(p.to) {
		return nil, &project.RefusedError{Msg: "The end date is before the start date."}
	}
	if p.kept, err = narrowed(r); err != nil {
		return nil, err
	}
	p.shown = append(shown(r.Context(), email), sq.Expr("n.visible_at < ?", p.to))
	if p.from.IsZero() {
		err = a.begin(r.Context(), p)
	}
	return p, err
}

// narrowed is the filters of a request. None of what a person is told is a
// change of a kind or went wrong, which a project's Timeline narrows by too.
func narrowed(r *http.Request) (sq.And, error) {
	in, out := r.URL.Query(), sq.And{}
	if kinds := httpjson.Values(r, "kind"); len(kinds) > 0 {
		out = append(out, sq.Expr("n.category = ANY(?::text[])", pq.Array(kinds)))
	}
	if who := httpjson.Values(r, "who"); len(who) > 0 {
		for i := range who {
			who[i] = strings.ToLower(who[i])
		}
		out = append(out, sq.Expr(whoTold+" = ANY(?::text[])", pq.Array(who)))
	}
	if len(httpjson.Values(r, "what")) > 0 || in.Get("wrong") == "true" {
		out = append(out, sq.Expr("FALSE"))
	}
	text := in.Get("q")
	if len([]rune(text)) > mostSearched {
		return nil, &listquery.RefusedError{Msg: fmt.Sprintf("a search is at most %d characters", mostSearched)}
	}
	if strings.TrimSpace(text) != "" {
		out = append(out, listquery.Owned(text, did, saidIn...))
	}
	return out, nil
}

// begin gives a time without a start the day of the first notification.
func (a *MyTimeline) begin(ctx context.Context, p *period) error {
	first := p.to.Add(-time.Nanosecond)
	err := a.read(ctx, sq.Select("min(n.visible_at)").From(told).Where(p.shown), func(rows *sql.Rows) error {
		var at sql.NullTime
		if err := rows.Scan(&at); err != nil {
			return fmt.Errorf("reading the first notification: %w", err)
		}
		if at.Valid {
			first = at.Time
		}
		return nil
	})
	first = first.In(p.zone)
	p.from = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, p.zone)
	return err
}

// read runs a statement and gives each of its rows to one.
func (a *MyTimeline) read(ctx context.Context, q sq.SelectBuilder, one func(rows *sql.Rows) error) error {
	if err := (listquery.SQL{Interpreted: true}).Read(ctx, a.DB, q.PlaceholderFormat(sq.Dollar), one); err != nil {
		return fmt.Errorf("reading notifications: %w", err)
	}
	return nil
}

// lines answers a page of the list.
//
// @Summary      My notifications, as the lines of a timeline
// @Description  What the caller was told in a time, the newest first, each once, at the time it reached them and with where it opens (#3598). kind is the category of the notification. A notification about something the caller cannot open any more is neither listed nor counted. The answer has the shape of a project's .../timeline/lines.
// @Tags         Notifications
// @Produce      json
// @Param        from    query  string    false  "The first day, or the time it starts at; since the first notification when omitted"
// @Param        to      query  string    false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        kind    query  []string  false  "Only these kinds"  Enums(share, comment, mention, chat, assigned, budget, approval, alert, script_run, connection_auth, review_queue, verification, channel, message, account)
// @Param        who     query  []string  false  "Only what these people, by email, did; - is what nobody did"
// @Param        q       query  string    false  "Words in the sentence, the message, or the name of a person, an automation or a channel"
// @Param        limit   query  integer   false  "How many lines, 50 when omitted and at most 2000"
// @Param        cursor  query  string    false  "next_cursor of the page before"
// @Param        tz      query  string    false  "The time zone of the days, by name; UTC when omitted"
// @Success      200  {object}  timeline.Lines
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-timeline/lines [get]
func (a *MyTimeline) lines(w http.ResponseWriter, r *http.Request, email string) {
	out, err := a.page(r, email)
	timelineAnswer(w, r, out, err)
}

func (a *MyTimeline) page(r *http.Request, email string) (*timeline.Lines, error) {
	in := r.URL.Query()
	limit, _ := strconv.Atoi(in.Get("limit")) // anything else is the usual page
	limit = min(cmp.Or(max(limit, 0), usualLines), mostLines)
	after, err := following(in.Get("cursor"))
	if err != nil {
		return nil, err
	}
	p, err := a.asked(r, email)
	if err != nil {
		return nil, err
	}
	out := &timeline.Lines{Lines: []timeline.Line{}, Period: p.says()}
	err = a.read(r.Context(), sq.Select("count(*)").From(told).Where(p.in()), func(rows *sql.Rows) error {
		if err := rows.Scan(&out.Total); err != nil {
			return fmt.Errorf("counting them: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Sum.Changes = out.Total
	q := sq.Select(shownColumns...).From(told).Where(append(p.in(), after...)).OrderBy("n.visible_at DESC", "n.id DESC").Suffix("LIMIT ?", limit+1)
	err = a.read(r.Context(), q, func(rows *sql.Rows) error {
		s, err := shownOf(rows)
		if err != nil {
			return err
		}
		it := itemOf(s)
		out.Lines = append(out.Lines, lineOf(&it))
		return nil
	})
	if len(out.Lines) > limit {
		out.Lines = out.Lines[:limit]
		last := &out.Lines[limit-1]
		out.NextCursor = strconv.FormatInt(last.At.UnixMicro(), decimal) + "." + last.ID
	}
	return out, err
}

// following is the condition of the page after the row a cursor names, which is
// none for the first page.
func following(cursor string) (sq.And, error) {
	if cursor == "" {
		return sq.And{}, nil
	}
	at, id, _ := strings.Cut(cursor, ".")
	micros, wrongTime := strconv.ParseInt(at, decimal, int64Bits)
	number, wrongID := strconv.ParseInt(id, decimal, int64Bits)
	if wrongTime != nil || wrongID != nil {
		return nil, &listquery.RefusedError{Msg: "cursor is the next_cursor of the page before"}
	}
	return sq.And{sq.Expr("(n.visible_at, n.id) < (?::timestamptz, ?::bigint)", time.UnixMicro(micros).UTC(), number)}, nil
}

// lineOf is a notification as a line: its sentence with the person in it named by
// their address, which the page shows as a name, and the rest leading to what it
// is about.
func lineOf(it *ListItem) timeline.Line {
	said, rest := []timeline.Part{}, it.Subject
	if it.Actor != "" && strings.HasPrefix(rest, it.Actor+" ") {
		said = append(said, timeline.Part{Person: it.Actor}, timeline.Part{Text: " "})
		rest = strings.TrimSpace(rest[len(it.Actor):])
	}
	return timeline.Line{
		ID: strconv.FormatInt(it.ID, decimal), At: it.ReceivedAt, Kind: it.Category, What: whatTold, Whole: true, Actor: it.Actor,
		Said: append(said, timeline.Part{Name: rest, Path: opensAt(it)}), Note: it.Excerpt, Project: wholeMine,
	}
}

// opensAt is where a notification leads its reader, who is signed in: what was
// shared, by its id, for the address in the email is of a page for anybody; else
// its own address, or the conversation it is about.
func opensAt(it *ListItem) string {
	switch {
	case it.ItemID != "" && it.Kind == notification.KindAsset:
		return "/portal/assets/" + url.PathEscape(it.ItemID)
	case it.ItemID != "" && it.Kind == notification.KindCollection:
		return "/portal/collections/" + url.PathEscape(it.ItemID)
	case it.Link == "" && it.ThreadID != "":
		return "/portal/feedback?thread=" + url.QueryEscape(it.ThreadID)
	}
	return it.Link
}

// table answers the drawing.
//
// @Summary      My notifications, by kind and piece of time
// @Description  How many notifications of each kind reached the caller in each piece of a time (#3598). It counts what .../lines lists. The answer has the shape of a project's .../timeline/table.
// @Tags         Notifications
// @Produce      json
// @Param        from     query  string    false  "The first day, or the time it starts at; since the first notification when omitted"
// @Param        to       query  string    false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        kind     query  []string  false  "Only these kinds"
// @Param        who      query  []string  false  "Only what these people, by email, did; - is what nobody did"
// @Param        q        query  string    false  "Words in the sentence, the message, or the name of a person, an automation or a channel"
// @Param        columns  query  integer   false  "How many columns there is room for, 30 when omitted and at most 200"
// @Param        tz       query  string    false  "The time zone days are cut in, by name; UTC when omitted"
// @Success      200  {object}  timeline.Table
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-timeline/table [get]
func (a *MyTimeline) table(w http.ResponseWriter, r *http.Request, email string) {
	out, err := a.drawing(r, email)
	timelineAnswer(w, r, out, err)
}

func (a *MyTimeline) drawing(r *http.Request, email string) (*timeline.Table, error) {
	p, err := a.asked(r, email)
	if err != nil {
		return nil, err
	}
	columns, _ := strconv.Atoi(r.URL.Query().Get("columns")) // anything else is the usual number
	out := &timeline.Table{Period: p.says(), Rows: []timeline.TableRow{}}
	out.Step, out.Cuts = span.Cuts(p.from.In(p.zone), p.to.In(p.zone), columns)
	starts := make([]string, 0, len(out.Cuts))
	for _, c := range out.Cuts[:len(out.Cuts)-1] {
		starts = append(starts, c.UTC().Format(time.RFC3339Nano))
	}
	q := sq.Select("n.category").Column("GREATEST(width_bucket(n.visible_at, ?::timestamptz[]) - 1, 0) AS piece", pq.Array(starts)).Column("count(*)").
		From(told).Where(p.in()).GroupBy("n.category", "piece").OrderBy("n.category", "piece")
	err = a.read(r.Context(), q, func(rows *sql.Rows) error {
		var kind string
		var c timeline.Cell
		if err := rows.Scan(&kind, &c.Column, &c.Changes); err != nil {
			return fmt.Errorf("reading a piece of time: %w", err)
		}
		if n := len(out.Rows); n == 0 || out.Rows[n-1].Kind != kind {
			out.Rows = append(out.Rows, timeline.TableRow{Kind: kind})
		}
		row := &out.Rows[len(out.Rows)-1]
		row.Cells = append(row.Cells, c)
		out.Sum.Changes += c.Changes
		return nil
	})
	slices.SortStableFunc(out.Rows, func(x, y timeline.TableRow) int { return cmp.Compare(placeOf(x.Kind), placeOf(y.Kind)) })
	return out, err
}

// placeOf is where a kind stands: as the settings of email list them, and the
// account, which has no setting, last.
func placeOf(kind string) int {
	if n := slices.Index(notification.EmailCategories, kind); n >= 0 {
		return n
	}
	return len(notification.EmailCategories)
}

// offered answers what the filters offer.
//
// @Summary      What the filters of my timeline offer
// @Description  The kinds and the people of every notification the caller is shown, each with how many are in the time asked for, when the first one was and the newest one before that time (#3598). planned_to is the last day ahead on which an epic they own, a work item assigned to them or a date of one of their projects is.
// @Tags         Notifications
// @Produce      json
// @Param        from  query  string  false  "The first day, or the time it starts at; since the first notification when omitted"
// @Param        to    query  string  false  "The last day, or the time it ends before; the end of today when omitted"
// @Param        tz    query  string  false  "The time zone of the days, by name; UTC when omitted"
// @Success      200  {object}  timeline.Offered
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/my-timeline/offered [get]
func (a *MyTimeline) offered(w http.ResponseWriter, r *http.Request, email string) {
	out, err := a.choices(r, email)
	timelineAnswer(w, r, out, err)
}

func (a *MyTimeline) choices(r *http.Request, email string) (*timeline.Offered, error) {
	p, err := a.asked(r, email)
	if err != nil {
		return nil, err
	}
	out := &timeline.Offered{Period: p.says(), What: []timeline.Count{}}
	kinds, people := map[string]int{}, map[string]int{}
	q := sq.Select("n.category", whoTold+" AS who", "count(*)").
		Column("count(*) FILTER (WHERE n.visible_at >= ?)", p.from).Column("min(n.visible_at)").
		Column("max(n.visible_at) FILTER (WHERE n.visible_at < ?)", p.from).
		From(told).Where(p.shown).GroupBy("n.category", "who")
	err = a.read(r.Context(), q, func(rows *sql.Rows) error {
		var kind, who string
		var all, now int
		var first, before sql.NullTime
		if err := rows.Scan(&kind, &who, &all, &now, &first, &before); err != nil {
			return fmt.Errorf("reading a choice: %w", err)
		}
		kinds[kind] += now
		people[who] += now
		out.All += all
		out.First = keep(out.First, first, time.Time.Before)
		out.Before = keep(out.Before, before, time.Time.After)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Kinds = counted(kinds, func(x, y timeline.Count) int { return cmp.Compare(placeOf(x.Value), placeOf(y.Value)) })
	out.People = counted(people, func(x, y timeline.Count) int { return strings.Compare(x.Value, y.Value) })
	if out.PlannedTo, err = a.NextDay(r.Context(), time.Now().In(p.zone).Format(time.DateOnly)); err != nil {
		return nil, fmt.Errorf("reading how far is planned: %w", err)
	}
	return out, nil
}

// keep is the time to keep of one kept and one read: the one that is better.
func keep(kept *time.Time, read sql.NullTime, better func(a, b time.Time) bool) *time.Time {
	if read.Valid && (kept == nil || better(read.Time, *kept)) {
		return &read.Time
	}
	return kept
}

func counted(all map[string]int, order func(x, y timeline.Count) int) []timeline.Count {
	out := make([]timeline.Count, 0, len(all))
	for value, n := range all {
		out = append(out, timeline.Count{Value: value, Count: n})
	}
	slices.SortFunc(out, order)
	return out
}

// timelineAnswer writes what was read, or why it was not.
func timelineAnswer(w http.ResponseWriter, r *http.Request, out any, err error) {
	if refused, ok := errors.AsType[*project.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	if err != nil {
		listFailed(w, r, "your timeline could not be loaded", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
