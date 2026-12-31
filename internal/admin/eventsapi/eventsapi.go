// Package eventsapi serves the Events tab of the Dashboard (#3439): the list
// of everything the audit log holds, one event with its place in that list,
// and the file with what the list shows.
//
// Who may see what: every route stands behind the administrators' sign-in,
// and an administrator sees every event. What was sent with a call is what the
// audit log kept of it, with secrets already removed when it was written.
//
// The log grows without end, so counting stops at 10,000 and every filter that
// may match few events has an index to find them by.
package eventsapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/auditapi"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callnumbers"
	"github.com/txn2/mcp-data-platform/internal/toolkind"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Bound is where counting stops, and the most one file holds.
const Bound = 10_000

// The filters whose values have a name of their own.
const (
	toolKey   = "tool"
	reasonKey = "cat"
	sourceKey = "src"
	kindKey   = "kind"
)

const timeColumn = "e.timestamp"

// Config is what the routes need.
type Config struct {
	DB     *sql.DB
	Events interface {
		Query(ctx context.Context, f audit.QueryFilter) ([]audit.Event, error)
	}
	Titles func(context.Context) toollist.Titles
	// Save writes a file with some events and records who saved it.
	Save func(w http.ResponseWriter, r *http.Request, of auditapi.Chosen)
	// KeptDays is how long an event is kept, 0 for always.
	KeptDays int
}

// How an event ended.
const (
	resultWorked = "worked"
	resultFailed = "failed"
	resultWaited = "waited"
)

// Item is one row of the list.
type Item struct {
	ID string    `json:"id" example:"evt_7f3a9c21"`
	At time.Time `json:"at"`
	// Tool is what was called, and Title what a person reads for it. Gone is a
	// tool the platform no longer has.
	Tool   string `json:"tool" example:"trino_query"`
	Title  string `json:"title" example:"Run a query"`
	Gone   bool   `json:"gone"`
	Result string `json:"result" example:"failed" enums:"worked,failed,waited"`
	// Person is an address, or the name of a key or an automation.
	Person string `json:"person" example:"priya@example.com"`
	// Key is the API key the call was made with.
	Key     string `json:"api_key,omitempty" example:"store-tablet"`
	Persona string `json:"persona,omitempty" example:"analyst"`
	Purpose string `json:"purpose,omitempty" example:"Weekly sales report"`
	// Reason is why it failed, in the words of the filter.
	Reason     string `json:"reason,omitempty" example:"system"`
	ReasonName string `json:"reason_name,omitempty" example:"The connected system failed"`
	// Error is the beginning of what a failed call answered, as the log has it.
	// The event's own page has all of it.
	Error      string `json:"error,omitempty" example:"It answered 503."`
	Connection string `json:"connection,omitempty" example:"warehouse"`
	// Took has no meaning for a call that waited: it did not run.
	Took       int64  `json:"took_ms" example:"133"`
	Source     string `json:"source" example:"mcp"`
	SourceName string `json:"source_name" example:"Assistants"`
	Kind       string `json:"kind" example:"trino"`
	KindName   string `json:"kind_name" example:"Databases"`
	// Background is whether the platform added descriptions to the answer.
	Background bool   `json:"background"`
	Session    string `json:"session,omitempty"`
}

// List is a page of events.
type List struct {
	Items []Item `json:"items"`
	listquery.Counts
	// KeptDays is how long an event is kept, 0 for always.
	KeptDays int `json:"kept_days" example:"90"`
}

var resultNames = map[string]string{resultWorked: "Worked", resultFailed: "Failed", resultWaited: "Waited"}

func results(values []string) (sq.Sqlizer, error) {
	or := make(sq.Or, 0, len(values))
	for _, v := range values {
		switch v {
		case resultWorked:
			or = append(or, sq.Expr("e.success"))
		case resultFailed:
			or = append(or, sq.Expr(audit.SQLFailed))
		case resultWaited:
			or = append(or, sq.Expr("(NOT success AND error_category <> '' AND "+audit.SQLRanNothing+")"))
		default:
			return nil, &listquery.RefusedError{Msg: "st is worked, failed or waited"}
		}
	}
	return or, nil
}

// reasons compares the categories themselves, which the index is on.
func reasons(values []string) sq.Sqlizer {
	or := make(sq.Or, 0, len(values))
	for _, v := range values {
		cond := sq.And{sq.Expr(audit.SQLFailed), sq.Expr("("+callnumbers.ReasonSQL()+") = ?", v)}
		if categories := callnumbers.CategoriesOf(v); len(categories) > 0 {
			cond = append(cond, sq.Expr("error_category = ANY(?::text[])", pq.Array(categories)))
		}
		or = append(or, cond)
	}
	return or
}

// people finds an address by its index, and a key or an automation by its id.
func people(values []string) sq.Sqlizer {
	return sq.And{
		sq.Expr("(e.user_email = ANY(?::text[]) OR e.user_id = ANY(?::text[]) OR (?::text[] @> '{\"\"}' AND COALESCE(e.user_id, '') = ''))",
			pq.Array(values), pq.Array(values), pq.Array(values)),
		sq.Expr("("+callnumbers.PersonSQL+") = ANY(?::text[])", pq.Array(values)),
	}
}

func (*Config) list(titles toollist.Titles) listquery.SQL {
	plain := func(column string) listquery.Filter {
		return listquery.Filter{Column: "e." + column, Pick: func(values []string) sq.Sqlizer {
			return sq.Expr("(e."+column+" = ANY(?::text[]) OR (?::text[] @> '{\"\"}' AND e."+column+" IS NULL))", pq.Array(values), pq.Array(values))
		}}
	}
	return listquery.SQL{
		From: "audit_logs e", Reach: sq.Expr("TRUE"), Bound: Bound, Interpreted: true,
		Search: func(text string) sq.Sqlizer { return search(text, titles) },
		Filters: map[string]listquery.Filter{
			"at":      {Time: timeColumn, Fixed: []string{"1h", "24h", "7d", "30d"}},
			"st":      {Match: results, Fixed: []string{resultWorked, resultFailed, resultWaited}},
			"by":      {Column: callnumbers.PersonSQL, Pick: people},
			toolKey:   plain("tool_name"),
			"con":     plain("connection"),
			reasonKey: {Column: callnumbers.ReasonSQL(), Pick: reasons},
			sourceKey: {Column: callnumbers.SourceSQL},
			"persona": plain("persona"),
			kindKey:   {Column: toolkind.SQL},
			"event":   plain("event_kind"),
			"sess":    {Column: "e.session_id", Match: sessions},
			"key":     {Column: "e.api_key"},
			"secret":  {Column: "e.secrets", Array: true},
			"handler": {Column: "e.handlers", Match: handlers},
		},
		Sorts: map[string]string{
			"at": timeColumn, "by": listquery.ByName(callnumbers.PersonSQL), toolKey: "e.tool_name", "persona": "NULLIF(e.persona, '')",
			"con": "NULLIF(e.connection, '')", "ms": "e.duration_ms", sourceKey: callnumbers.SourceSQL, kindKey: toolkind.SQL,
		},
		Default: timeColumn + " DESC", Tie: "e.id",
	}
}

// sessions compares only: every session has a value of its own, so none is
// counted.
func sessions(values []string) (sq.Sqlizer, error) { return sq.Eq{"e.session_id": values}, nil }

// handlers are the calls that a policy, a transform or a watch worked on, by
// its id (#3409). None is counted, as for a session.
func handlers(values []string) (sq.Sqlizer, error) {
	or := make(sq.Or, 0, len(values))
	for _, id := range values {
		if uuid.Validate(id) != nil {
			return nil, &listquery.RefusedError{Msg: "handler is the id of a handler"}
		}
		or = append(or, sq.Expr("e.handlers @> jsonb_build_array(jsonb_build_object('id', ?::text))", id))
	}
	return or, nil
}

// search is that every word is in what a row shows. A tool is found by its
// title too.
func search(text string, titles toollist.Titles) sq.Sqlizer {
	words := strings.Fields(text)
	and := make(sq.And, 0, len(words))
	for _, word := range words {
		and = append(and, sq.Or{
			listquery.Owned(word, []listquery.Owner{{Address: "e.user_email", Name: "e.user_id"}}, "e.api_key", "e.tool_name", "e.connection", "e.persona", "e.purpose", "e.error_message"),
			sq.Expr("e.tool_name = ANY(?::text[])", pq.Array(titles.Holding(word))),
		})
	}
	return and
}

var columns = []string{
	"e.id", timeColumn, "COALESCE(e.tool_name, '')", "e.success", audit.SQLRanNothing, callnumbers.PersonSQL, "e.api_key",
	"COALESCE(e.persona, '')", "COALESCE(e.purpose, '')", "COALESCE((" + callnumbers.ReasonSQL() + "), '')", "COALESCE(e.connection, '')",
	"COALESCE(e.duration_ms, 0)", callnumbers.SourceSQL, toolkind.SQL, "COALESCE(e.enrichment_applied, false)", "COALESCE(e.session_id, '')",
	"COALESCE(e.event_kind, '')", "CASE WHEN " + audit.SQLFailed + " THEN LEFT(COALESCE(e.error_message, ''), 500) ELSE '' END",
}

func scan(rows *sql.Rows, titles toollist.Titles) (Item, error) {
	var (
		it         Item
		ok, waited bool
		event      string
	)
	err := rows.Scan(&it.ID, &it.At, &it.Tool, &ok, &waited, &it.Person, &it.Key, &it.Persona, &it.Purpose, &it.Reason, &it.Connection,
		&it.Took, &it.Source, &it.Kind, &it.Background, &it.Session, &event, &it.Error)
	if err != nil {
		return it, fmt.Errorf("reading an event: %w", err)
	}
	switch {
	case ok:
		it.Result = resultWorked
	case waited:
		it.Result = resultWaited
	default:
		it.Result = resultFailed
	}
	it.Title, it.SourceName, it.KindName = titles.Of(it.Tool), callnumbers.SourceName(it.Source), toolkind.Name(it.Kind)
	if it.Reason != "" {
		it.ReasonName = callnumbers.ReasonName(it.Reason)
	}
	it.Gone = len(titles) > 0 && titles[it.Tool] == "" && isCall(event)
	return it, nil
}

// isCall is an event of a tool, not of a change or a page.
func isCall(event string) bool {
	return event == string(audit.EventTypeMCPToolCall) || event == string(audit.EventTypeAPIGatewayInvoke)
}

func label(counts *listquery.Counts, titles toollist.Titles) {
	named := map[string]func(string) string{
		"st": func(v string) string { return resultNames[v] }, toolKey: titles.Of, reasonKey: callnumbers.ReasonName,
		sourceKey: callnumbers.SourceName, kindKey: toolkind.Name,
	}
	for name, of := range named {
		for i, v := range counts.Filters[name] {
			counts.Filters[name][i].Label = of(v.Value)
		}
	}
	// An event that did not fail has no kind of failure to choose.
	kept := []listquery.Value{}
	for _, v := range counts.Filters[reasonKey] {
		if v.Value != "" {
			kept = append(kept, v)
		}
	}
	counts.Filters[reasonKey] = kept
}

// events handles GET /api/v1/admin/audit/events/list.
//
// @Summary      List the events
// @Description  Every call of a tool and every change the audit log holds, newest first. The filters are at (1h, 24h, 7d, 30d, days such as 2026-12-01..2026-12-05, or exact times such as 2026-12-24T14:00:00Z..2026-12-24T15:00:00Z), st (worked, failed, waited), by (an address, or the name of a key or an automation), tool, con (connection), cat (kind of failure), src (who asked), persona, kind (kind of tool), event (kind of event), sess (session), key (API key), secret (a stored secret the call sent) and handler (the policy, transform or watch that worked on the call, by its id). Counting stops at 10,000: capped says that more match, and the number beside each value of a filter counts the newest 10,000.
// @Tags         Audit
// @Produce      json
// @Param        q          query  string    false  "Words of the person, tool, purpose, connection, persona or error"
// @Param        f.at       query  []string  false  "When"  collectionFormat(multi)
// @Param        f.st       query  []string  false  "Result"  collectionFormat(multi)
// @Param        f.by       query  []string  false  "Person"  collectionFormat(multi)
// @Param        f.tool     query  []string  false  "Tool"  collectionFormat(multi)
// @Param        f.con      query  []string  false  "Connection"  collectionFormat(multi)
// @Param        f.cat      query  []string  false  "Kind of failure"  collectionFormat(multi)
// @Param        f.src      query  []string  false  "Asked by"  collectionFormat(multi)
// @Param        f.persona  query  []string  false  "Persona"  collectionFormat(multi)
// @Param        f.kind     query  []string  false  "Kind of tool"  collectionFormat(multi)
// @Param        f.event    query  []string  false  "Kind of event"  collectionFormat(multi)
// @Param        f.sess     query  []string  false  "Session"  collectionFormat(multi)
// @Param        f.key      query  []string  false  "API key"  collectionFormat(multi)
// @Param        f.secret   query  []string  false  "Stored secret"  collectionFormat(multi)
// @Param        f.handler  query  []string  false  "Handler of an automation"  collectionFormat(multi)
// @Param        sort       query  string    false  "at, by, tool, persona, con, ms, src or kind, with a leading minus for the other direction"
// @Param        tz         query  string    false  "Time zone the days are in"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "Rows on a page (default 50, max 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/list [get]
func (c *Config) events(w http.ResponseWriter, r *http.Request) {
	titles := c.Titles(r.Context())
	l := c.list(titles)
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := List{Items: []Item{}, KeptDays: c.KeptDays}
	limited, done := context.WithTimeout(r.Context(), patience)
	defer done()
	g, ctx := errgroup.WithContext(limited)
	g.Go(func() error {
		q, err := l.Rows(req, columns...)
		if err != nil {
			return fmt.Errorf("listing the events: %w", err)
		}
		return l.Read(ctx, c.DB, q, func(rows *sql.Rows) error {
			it, err := scan(rows, titles)
			out.Items = append(out.Items, it)
			return err
		})
	})
	g.Go(func() (err error) {
		out.Counts, err = l.Count(ctx, c.DB, req)
		return err
	})
	if err := g.Wait(); err != nil {
		failed(limited, w, r, err)
		return
	}
	label(&out.Counts, titles)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

const what = "the events"

// patience is how long the list may read before it asks for less.
const patience = 20 * time.Second

// failed answers err, which the end of limited may have caused.
func failed(limited context.Context, w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		err = &listquery.RefusedError{Code: listquery.TooMuch, Msg: "Loading this many events takes too long. Choose a shorter period under “Time”."}
	}
	listanswer.Failed(w, r, what, err)
}

// Register mounts the routes behind auth.
func Register(mux *http.ServeMux, auth func(http.Handler) http.Handler, c *Config) {
	mux.Handle("GET /api/v1/admin/audit/events/list", auth(http.HandlerFunc(c.events)))
	mux.Handle("GET /api/v1/admin/audit/events/list/export", auth(http.HandlerFunc(c.export)))
	mux.Handle("GET /api/v1/admin/audit/events/{id}/page", auth(http.HandlerFunc(c.page)))
}
